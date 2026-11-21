#!/usr/bin/env python3
"""Clone the bench data repository at the commit that bench/source.json pins.

    fetch.py [--source bench/source.json] [--root DIR] [--state DIR] [--print-dir]

The copy goes to <root>/<sha12>, and the script prints that folder. A copy that is already at the
pinned commit with a clean tree is reused. Any other copy there is refused, so a fetch never
overwrites local work. --print-dir prints the folder and fetches nothing.

The copy's bench/evals/.workspace links to the state folder, so the runs and the CRB clone stay
when a new pin makes a new copy. The case checkouts and that link are the bench's own state,
not local work.
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

SOURCE = Path(__file__).resolve().parent / "source.json"


class Refused(Exception):
    pass


def git(*args, cwd=None):
    out = subprocess.run(["git", *(["-C", str(cwd)] if cwd else []), *args], capture_output=True, text=True)
    if out.returncode != 0:
        raise Refused(f"git {' '.join(args)} failed: {out.stderr.strip()}")
    return out.stdout.strip()


def load_source(path: Path) -> tuple[str, str]:
    try:
        data = json.loads(path.read_text())
    except (OSError, json.JSONDecodeError) as e:
        raise Refused(f"cannot read {path}: {e}") from e
    repo, commit = data.get("repo"), data.get("commit")
    if not isinstance(repo, str) or not repo:
        raise Refused(f"{path}: repo is missing")
    if not isinstance(commit, str) or not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise Refused(f"{path}: commit must be a full 40-character sha, got {commit!r}")
    return repo, commit


WORKSPACE = Path("bench/evals/.workspace")
BUILT = (str(WORKSPACE), "bench/evals/corpus/checkouts")


def link_workspace(out: Path, state: Path) -> None:
    link = out / WORKSPACE
    if link.is_symlink() or link.exists():
        return
    # A relative target would resolve from the link's folder, not from where fetch.py ran.
    state = state.resolve()
    state.mkdir(parents=True, exist_ok=True)
    link.parent.mkdir(parents=True, exist_ok=True)
    link.symlink_to(state, target_is_directory=True)


def fetch(repo: str, commit: str, root: Path, state: Path) -> Path:
    out = root / commit[:12]
    if out.exists():
        head = git("rev-parse", "HEAD", cwd=out)
        dirty = git("status", "--porcelain", "--untracked-files=all", "--", ".",
                    *(f":(exclude){path}" for path in BUILT), cwd=out)
        if head != commit or dirty:
            raise Refused(f"{out} holds another commit or local changes; move it away to fetch {commit[:12]}")
        link_workspace(out, state)
        return out
    root.mkdir(parents=True, exist_ok=True)
    # Clone beside the target and rename, so an interrupted fetch never looks complete.
    tmp = Path(tempfile.mkdtemp(prefix=f".{commit[:12]}.", dir=root))
    try:
        git("clone", "--quiet", "--no-checkout", repo, str(tmp / "repo"))
        git("checkout", "--quiet", "--detach", commit, cwd=tmp / "repo")
        (tmp / "repo").rename(out)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    link_workspace(out, state)
    return out


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--source", type=Path, default=SOURCE)
    ap.add_argument("--root", type=Path, default=Path(os.environ.get("XDG_DATA_HOME")
                                                     or Path.home() / ".local/share") / "gadfly-bench-src")
    ap.add_argument("--state", type=Path, default=Path(os.environ.get("XDG_STATE_HOME")
                                                      or Path.home() / ".local/state") / "gadfly-bench" / "workspace")
    ap.add_argument("--print-dir", action="store_true")
    args = ap.parse_args(argv)
    try:
        repo, commit = load_source(args.source)
        print(args.root / commit[:12] if args.print_dir else fetch(repo, commit, args.root, args.state))
    except Refused as e:
        print(f"fetch.py: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
