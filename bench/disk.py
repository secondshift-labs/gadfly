#!/usr/bin/env python3
"""The free-space check that bench/run.sh makes before a gate.

    disk.py check --bench-dir D --cases-file F --arm SUBJECT=RUNS... [--dry-arm SUBJECT...]
                  [--min-free-gb N]

Each review clones its case checkout into a sandbox under the variance workspace, and a sandbox
stays on disk after its run. The need is one sandbox per run the gate will clone, plus a margin.
--min-free-gb replaces that estimate, and 0 skips the check. Exits 1 when the volume has too
little free space, with the reason on stdout.
"""
import argparse
import os
import shutil
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import quota  # noqa: E402

GB = 10**9
# The run store, the transcripts, the judge's output and Docker's disk image also grow during a
# gate, and no sandbox count covers them.
MARGIN_BYTES = 2 * GB


def variance_root(bench_dir: Path) -> Path:
    return Path(bench_dir) / "evals" / ".workspace" / "variance"


def existing(path: Path) -> Path:
    path = Path(path)
    while not path.exists():
        path = path.parent
    return path


def free_bytes(path: Path) -> int:
    return shutil.disk_usage(existing(path)).free


def sandbox_bytes(checkout: Path, same_volume: bool) -> int:
    """The disk one sandbox cloned from checkout takes.

    `git clone --local` hardlinks .git/objects when the sandbox is on the checkout's volume, so
    there a sandbox costs its worktree and git metadata only. On another volume git copies them.
    """
    objects = Path(checkout) / ".git" / "objects"
    seen = set()
    total = 0
    for root, dirs, files in os.walk(checkout):
        root = Path(root)
        shared = same_volume and (root == objects or objects in root.parents)
        for name in [*dirs, *files]:
            st = os.lstat(root / name)
            if (st.st_dev, st.st_ino) in seen:
                continue
            seen.add((st.st_dev, st.st_ino))
            if shared and name in files:
                continue
            total += st.st_blocks * 512
    return total + os.lstat(checkout).st_blocks * 512


def read_cases(cases_file: Path) -> list[str]:
    return [line.strip() for line in Path(cases_file).read_text().splitlines() if line.strip()]


def slots(bench_dir: Path, cases: list[str], arms: dict[str, int], dry_arms: list[str]) -> set[tuple]:
    """The (subject, case, run) sandboxes the gate will clone that are not on disk yet.

    A dry run clones run 1 of the first case without --skip-complete. A full arm clones only
    the runs that --skip-complete reruns. An existing sandbox is removed before its clone.
    """
    out = {(s, cases[0], 1) for s in dry_arms}
    for subject, case, nos in quota.missing(bench_dir, list(arms), cases, max(arms.values(), default=0)):
        out.update((subject, case, n) for n in nos if n <= arms[subject])
    root = variance_root(bench_dir)
    return {(s, c, n) for s, c, n in out if not (root / s / c / "delegated" / f"sandbox-{n}").exists()}


def need_bytes(bench_dir: Path, cases: list[str], arms: dict[str, int], dry_arms: list[str]) -> int:
    root = variance_root(bench_dir)
    checkouts = Path(bench_dir) / "evals" / "corpus" / "checkouts"
    dev = os.stat(existing(root)).st_dev
    per_case = {}
    total = 0
    for _, case, _ in slots(bench_dir, cases, arms, dry_arms):
        if case not in per_case:
            co = checkouts / case
            per_case[case] = sandbox_bytes(co, same_volume=os.stat(co).st_dev == dev)
        total += per_case[case]
    return total + MARGIN_BYTES


def check(bench_dir: Path, cases: list[str], arms: dict[str, int], dry_arms: list[str],
          min_free_gb: float | None) -> tuple[bool, str]:
    root = variance_root(bench_dir)
    if min_free_gb == 0:
        return True, "Disk: free-space check skipped, because BENCH_MIN_FREE_GB is 0."
    free = free_bytes(root)
    if min_free_gb is None:
        count = len(slots(bench_dir, cases, arms, dry_arms))
        need = need_bytes(bench_dir, cases, arms, dry_arms)
        basis = f"{count} sandboxes plus a {MARGIN_BYTES / GB:.1f} GB margin"
    else:
        need = int(min_free_gb * GB)
        basis = "BENCH_MIN_FREE_GB"
    if free >= need:
        return True, f"Disk: {basis} need {need / GB:.1f} GB, {free / GB:.1f} GB free on {root}"
    return False, (f"the volume that holds {root} has {free / GB:.1f} GB free, and this run needs "
                   f"{need / GB:.1f} GB ({basis}). Free space with mise run bench:clean, which lists "
                   f"what it would remove, then mise run bench:clean --apply. To change the threshold, "
                   f"set BENCH_MIN_FREE_GB to a number of GB, or to 0 to skip this check.")


def arm(value: str) -> tuple[str, int]:
    subject, sep, runs = value.rpartition("=")
    if not sep or not subject or not runs.isdigit():
        raise argparse.ArgumentTypeError(f"--arm must be SUBJECT=RUNS, got '{value}'")
    return subject, int(runs)


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="disk.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    c = sub.add_parser("check")
    c.add_argument("--bench-dir", type=Path, required=True)
    c.add_argument("--cases-file", type=Path, required=True)
    c.add_argument("--arm", type=arm, action="append", default=[])
    c.add_argument("--dry-arm", action="append", default=[])
    c.add_argument("--min-free-gb", type=float, default=None)
    args = ap.parse_args(argv)
    ok, message = check(args.bench_dir, read_cases(args.cases_file), dict(args.arm), args.dry_arm,
                        args.min_free_gb)
    print(message)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
