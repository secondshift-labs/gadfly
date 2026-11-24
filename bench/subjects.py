"""Read bench/subjects.json and resolve its baseline pointer.

    python3 bench/subjects.py    print the baseline, and the bench pass it comes from

The pointer is a subject ID or `latest-benched-release`. `latest-benched-release` is the commit
of the oldest PASS line that covers the newest benchmarked release. The newest benchmarked release is
the newest release tag, up to the version in the checkout's `.release-please-manifest.json`, that
a PASS line in `bench/passes.txt` covers, matched as the release gate in `scripts/release_gate.py`
matches them. Of the lines that cover it, the oldest wins. The pointer resolves to the subject
`gadfly-baseline-<sha12>` of that line's commit, a copy of the template entry
`latest-benched-release` at that commit.

The IDs `gadfly-baseline-<sha12>` belong to the resolver, so an entry written out under one is
refused: a pin names its own ID.

So the baseline moves only to a method that a recorded bench pass benchmarked and a release
shipped. A release that leaves the method alone, or a later pass of the same method, keeps the
baseline and its runs. A release that no pass covers leaves the baseline on the last release that
one does.

The tags and the pass commits are read with git, so the clone needs the release tags and its
whole history: a shallow clone could hide the oldest line's commit, so it is refused.
run.sh, login.sh, export.py and pass_rule.py all read the pointer here.
"""
import importlib.util
import json
import re
import subprocess
import sys
from pathlib import Path

BENCH = Path(__file__).resolve().parent
SUBJECTS_FILE = BENCH / "subjects.json"
GADFLY_DIR = BENCH.parent
MANIFEST = ".release-please-manifest.json"
PASSES = "bench/passes.txt"
LATEST = "latest-benched-release"
PREFIX = "gadfly-baseline-"
BENCHED_ID = re.compile(r"gadfly-baseline-[0-9a-f]{12}")
VERSION = re.compile(r"[0-9]+\.[0-9]+\.[0-9]+")
RELEASE_TAG = re.compile(r"v[0-9]+\.[0-9]+\.[0-9]+")


class Refused(Exception):
    pass


def load(path: Path = SUBJECTS_FILE) -> dict:
    return json.loads(Path(path).read_text())


def git(gadfly_dir, *args):
    return subprocess.run(["git", "-C", str(gadfly_dir), *args], capture_output=True, text=True)


def release_gate():
    """The release gate beside this file, so an older checkout's gate never stands in for it."""
    path = GADFLY_DIR / "scripts" / "release_gate.py"
    spec = importlib.util.spec_from_file_location("release_gate", path)
    module = importlib.util.module_from_spec(spec)
    try:
        spec.loader.exec_module(module)
    except OSError as e:
        raise Refused(f"the baseline is {LATEST}, and {path} cannot be read: {e}") from None
    return module


def release_version(gadfly_dir=GADFLY_DIR) -> str:
    """The version in the checkout's release-please manifest: the last release on its branch."""
    path = Path(gadfly_dir) / MANIFEST
    try:
        version = json.loads(path.read_text()).get(".")
    except (OSError, ValueError, AttributeError) as e:
        raise Refused(f"the baseline is {LATEST}, and {path} cannot be read: {e}") from None
    if not isinstance(version, str) or not VERSION.fullmatch(version):
        raise Refused(f"the baseline is {LATEST}, and {path} holds no X.Y.Z version under \".\"")
    return version


def benched(gadfly_dir=GADFLY_DIR) -> dict:
    """The newest release that a PASS line covers: {release, commit, date, label}."""
    latest = f"v{release_version(gadfly_dir)}"
    if git(gadfly_dir, "rev-parse", "--is-shallow-repository").stdout.strip() == "true":
        raise Refused(f"the baseline is {LATEST}, and {gadfly_dir} is a shallow clone, which can hide the "
                      "oldest PASS line's commit and pick a later one. Fetch the whole history with "
                      "git fetch --unshallow --tags.")
    if git(gadfly_dir, "rev-parse", "-q", "--verify", f"refs/tags/{latest}").returncode != 0:
        raise Refused(f"the baseline is {LATEST}, and {gadfly_dir} has no tag {latest}, the release that "
                      f"{MANIFEST} names. Fetch the release tags with git fetch --tags. On the release "
                      "branch, the tag exists only once the release is out.")
    listed = git(gadfly_dir, "tag", "--merged", latest, "--list", "v*", "--sort=-v:refname").stdout.split()
    tags = [t for t in listed if RELEASE_TAG.fullmatch(t)]
    gate = release_gate()
    try:
        records, errors = gate.parse_records((Path(gadfly_dir) / PASSES).read_text())
    except OSError as e:
        raise Refused(f"the baseline is {LATEST}, and {PASSES} cannot be read: {e}") from None
    if errors:
        raise Refused("\n".join(errors))
    for tag in tags:
        commit = git(gadfly_dir, "rev-parse", f"{tag}^{{commit}}").stdout.strip()
        # The oldest line first: the gate takes the newest, but a later pass of the same method must
        # not move the baseline off the runs it already has.
        for record in records:
            try:
                found, _ = gate.covering_pass(str(gadfly_dir), commit, [record])
            except gate.GitError as e:
                raise Refused(str(e)) from None
            if found:
                sha, date, label = found
                return {"release": tag, "commit": sha, "date": date, "label": label}
    raise Refused(f"the baseline is {LATEST}, and no release up to {latest} has a PASS line in {PASSES} "
                  "that covers its method")


def describe(found: dict) -> str:
    return (f"the PASS line for {found['commit'][:12]} ({found['label']}, {found['date']}), "
            f"which covers {found['release']}")


def may_name(data: dict, want: str) -> bool:
    """Whether `want` could name an entry, checked without git: a written entry, the alias, or an ID
    shaped like a resolved one. `entry` decides the last two."""
    return want == LATEST or bool(BENCHED_ID.fullmatch(want)) or any(
        s.get("id") == want for s in data.get("subjects", []))


def check_reserved(data: dict) -> None:
    """Refuse an entry written out under an ID that the resolver gives, whose rev could differ from the
    commit its ID names."""
    taken = sorted(s["id"] for s in data.get("subjects", []) if BENCHED_ID.fullmatch(str(s.get("id", ""))))
    if taken:
        raise Refused(f"names {', '.join(taken)}, an ID that only {LATEST} gives; give a pinned entry another ID")


def pointer(data: dict, gadfly_dir=GADFLY_DIR) -> str:
    """The baseline's subject ID, with `latest-benched-release` resolved."""
    check_reserved(data)
    want = data.get("baseline")
    if not isinstance(want, str) or not want:
        raise Refused("has no baseline pointer")
    return PREFIX + benched(gadfly_dir)["commit"][:12] if want == LATEST else want


def entry(data: dict, want: str, gadfly_dir=GADFLY_DIR) -> dict | None:
    """The entry for subject ID `want`, or None. `latest-benched-release` and the subject it
    resolves to come from the template, with the pass under `benched`."""
    check_reserved(data)
    subjects = data.get("subjects", [])
    if want != LATEST:
        found = next((s for s in subjects if s.get("id") == want), None)
        # Only an ID shaped like a resolved one reads git, so another unknown ID is just unknown.
        if found is not None or not BENCHED_ID.fullmatch(want):
            return found
    found = benched(gadfly_dir)
    sha12 = found["commit"][:12]
    if want not in (LATEST, PREFIX + sha12):
        return None
    template = next((s for s in subjects if s.get("id") == LATEST), None)
    if template is None:
        raise Refused(f"has no template entry {LATEST!r} for the benched baseline")
    return {**template, "id": PREFIX + sha12, "rev": sha12, "benched": found}


def main() -> int:
    data = load()
    try:
        want = pointer(data)
        resolved = entry(data, want)
    except Refused as e:
        print(f"subjects.py: subjects.json: {e}", file=sys.stderr)
        return 2
    if resolved is None:
        print(f"subjects.py: subjects.json: baseline {want!r} names no entry", file=sys.stderr)
        return 2
    how = describe(resolved["benched"]) if "benched" in resolved else "named in bench/subjects.json"
    print(f"{want}: {how}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
