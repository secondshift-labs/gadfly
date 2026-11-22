#!/usr/bin/env python3
"""Refuse a release whose review method has no recorded regression pass.

REF is the release commit: the head of the release pull request's branch, which
`mise run release` fast-forwards main to and release-please then tags. A release is pending
when the version in .release-please-manifest.json at REF has no v<version> tag. The gate
passes when bench/passes.txt at REF records a PASS for a commit S such that S is an ancestor
of REF and the method files differ between S and REF only in their version lines.

Exit codes: 0 when no release is pending or the gate passes, 1 when it refuses, 2 on a
usage or git error.
"""

import argparse
import json
import re
import subprocess
import sys

MANIFEST = ".release-please-manifest.json"
PASSES = "bench/passes.txt"
METHOD_PATHS = [
    "skills",
    # A skill's text is its guide. Its SKILL.md under skills/ is a stub that is written from the guide.
    "skill-guides",
    "core",
    "agents",
    "harnesses",
    "package.json",
    ".claude-plugin/plugin.json",
    ".codex-plugin/plugin.json",
    # The bench and its manual checks never run the batch skill, so a pass says nothing about it.
    ":(exclude)skills/gadfly-review-batch",
    ":(exclude)skill-guides/gadfly-review-batch.md",
    # No skill, agent or harness reads an EGM.md contract file, so a pass says nothing about one.
    ":(exclude,glob)**/EGM.md",
]
# Only the lines that release-please bumps are exempt, and only in the files it bumps them in.
SKILL_VERSION_LINE = re.compile(r"^[+-]version: \S+( # x-release-please-version)?$")
JSON_VERSION_LINE = re.compile(r'^[+-]\s*"version": "[^"]*",?$')
VERSIONED_JSON = {"package.json", ".claude-plugin/plugin.json", ".codex-plugin/plugin.json"}
SKILL_MD = re.compile(r"^skills/[^/]+/SKILL\.md$")


def is_version_line(path, line):
    if SKILL_MD.match(path or ""):
        return bool(SKILL_VERSION_LINE.match(line))
    if path in VERSIONED_JSON:
        return bool(JSON_VERSION_LINE.match(line))
    return False
RECORD = re.compile(r"^([0-9a-f]{40})\s+(\d{4}-\d{2}-\d{2})\s+(\S+)\s+PASS(\s.*)?$")


class GitError(Exception):
    pass


def git(repo, *args, check=True):
    result = subprocess.run(["git", "-C", repo, *args], capture_output=True, text=True)
    if check and result.returncode != 0:
        raise GitError(f"git {' '.join(args)} failed: {result.stderr.strip()}")
    return result


def parse_records(text):
    """Return (records, errors). A record is (sha, date, label)."""
    records, errors = [], []
    for n, line in enumerate(text.splitlines(), 1):
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            continue
        m = RECORD.match(stripped)
        if not m:
            errors.append(f"{PASSES}:{n}: not '<40-char sha> <YYYY-MM-DD> <run label> PASS [notes]': {stripped}")
            continue
        records.append((m.group(1), m.group(2), m.group(3)))
    return records, errors


def non_version_changes(repo, base, release):
    """Return the changed method lines between base and release that are not version lines."""
    diff = git(repo, "diff", "--no-color", "--no-ext-diff", "-U0", base, release, "--", *METHOD_PATHS).stdout
    bad = []
    current = None
    in_header = False
    for line in diff.splitlines():
        if line.startswith("diff --git "):
            current = line.split(" b/", 1)[-1]
            in_header = True
        elif line.startswith("@@"):
            in_header = False
        elif in_header:
            # Only the index line and the ---/+++ file names are harmless. A new, deleted, renamed,
            # mode-changed, or binary file is a change to the method.
            if not line.startswith(("index ", "--- ", "+++ ")):
                bad.append(f"{current}: {line}")
        elif line.startswith(("+", "-")) and not is_version_line(current, line):
            bad.append(f"{current}: {line}")
    return bad


def covering_pass(repo, release, records):
    """Return (record, reasons): the newest record whose commit covers the release commit, or None,
    and why each newer record does not. The bench's baseline reads the same match."""
    reasons = []
    for sha, date, label in reversed(records):
        if git(repo, "cat-file", "-e", f"{sha}^{{commit}}", check=False).returncode != 0:
            reasons.append(f"{sha[:12]} ({label}): not a commit in this clone")
            continue
        if git(repo, "merge-base", "--is-ancestor", sha, release, check=False).returncode != 0:
            reasons.append(f"{sha[:12]} ({label}): not an ancestor of the release commit {release[:12]}")
            continue
        bad = non_version_changes(repo, sha, release)
        if bad:
            shown = "\n    ".join(bad[:10])
            more = f"\n    ... and {len(bad) - 10} more" if len(bad) > 10 else ""
            reasons.append(f"{sha[:12]} ({label}): the method changed since that run:\n    {shown}{more}")
            continue
        return (sha, date, label), reasons
    return None, reasons


def gate(repo, ref):
    """Return (code, message)."""
    try:
        manifest = git(repo, "show", f"{ref}:{MANIFEST}").stdout
        version = json.loads(manifest).get(".")
    except (GitError, json.JSONDecodeError) as e:
        return 2, f"cannot read the version in {MANIFEST} at {ref}: {e}"
    if not version:
        return 2, f"{MANIFEST} at {ref} has no '.' version"
    tag = f"v{version}"
    if git(repo, "rev-parse", "-q", "--verify", f"refs/tags/{tag}", check=False).returncode == 0:
        return 0, f"no release pending: {tag} is already tagged"

    release = git(repo, "rev-parse", f"{ref}^{{commit}}").stdout.strip()

    passes = git(repo, "show", f"{ref}:{PASSES}", check=False)
    if passes.returncode != 0:
        return 1, f"{tag} is pending at {release[:12]}, and {ref} has no {PASSES}. Record a regression pass first."
    records, errors = parse_records(passes.stdout)
    if errors:
        return 1, "\n".join(errors)

    found, reasons = covering_pass(repo, release, records)
    if found:
        sha, date, label = found
        return 0, f"{tag} at {release[:12]} is covered by the regression pass on {sha[:12]} ({label}, {date})"

    detail = "\n  ".join(reasons) if reasons else "no PASS records"
    return 1, (f"{tag} is pending at {release[:12]}, and no recorded regression pass covers its method.\n  "
               f"{detail}\nRun the bench on a commit with this method, then add its PASS line to {PASSES}.")


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--repo", default=".", help="the repository (default: the current folder)")
    ap.add_argument("--ref", default="HEAD", help="the release commit to judge (default: HEAD)")
    args = ap.parse_args(argv)
    try:
        code, message = gate(args.repo, args.ref)
    except GitError as e:
        code, message = 2, str(e)
    print(f"release-gate: {message}", file=sys.stderr if code else sys.stdout)
    return code


if __name__ == "__main__":
    sys.exit(main())
