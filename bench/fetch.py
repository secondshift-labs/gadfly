#!/usr/bin/env python3
"""Clone the bench data repository at the commit that bench/source.json pins.

    fetch.py [--source bench/source.json] [--root DIR]

The copy goes to <root>/<sha12>, and the script prints that folder. A copy that is already at the
pinned commit with a clean tree is reused. Any other copy there is refused, so a fetch never
overwrites local work.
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


def fetch(repo: str, commit: str, root: Path) -> Path:
    out = root / commit[:12]
    if out.exists():
        head = git("rev-parse", "HEAD", cwd=out)
        dirty = git("status", "--porcelain", "--untracked-files=all", cwd=out)
        if head != commit or dirty:
            raise Refused(f"{out} holds another commit or local changes; move it away to fetch {commit[:12]}")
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
    return out


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--source", type=Path, default=SOURCE)
    ap.add_argument("--root", type=Path, default=Path(os.environ.get("XDG_DATA_HOME")
                                                     or Path.home() / ".local/share") / "gadfly-bench-src")
    args = ap.parse_args(argv)
    try:
        print(fetch(*load_source(args.source), args.root))
    except Refused as e:
        print(f"fetch.py: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
