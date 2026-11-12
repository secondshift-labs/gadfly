#!/usr/bin/env python3
"""The weekly-quota reading behind bench/run.sh's BENCH_QUOTA_STOP.

  quota.py check --runs-dir DIR --limit L
      Exit 0 when a fresh seven-day utilization has reached L, and 1 otherwise.
  quota.py missing --bench-dir DIR --runs N --subject S... --case C...
      List the runs that a resumed run.sh would still run.

Claude Code reports the seven-day utilization in `rate_limit_event` lines, and bench/launch.py
writes each run's events to the run store as they arrive. The utilization only rises until its
window resets, so the reading is the highest one in a file changed within the last 10 minutes,
from a window that has not reset.
"""
import argparse
import importlib.util
import json
import sys
import time
from pathlib import Path

MAX_AGE = 600


def reading(runs_dir: Path, now: float | None = None, max_age: int = MAX_AGE) -> float | None:
    now = time.time() if now is None else now
    best = None
    for path in Path(runs_dir).glob("*.events.jsonl"):
        try:
            if now - path.stat().st_mtime > max_age:
                continue
            lines = path.read_text().splitlines()
        except OSError:
            continue
        for line in lines:
            if '"rate_limit_event"' not in line:
                continue
            try:
                window = json.loads(line)["rate_limit_info"]["unifiedWindows"]["seven_day"]
                value, resets_at = float(window["utilization"]), float(window["resetsAt"])
            except (json.JSONDecodeError, KeyError, TypeError, ValueError):
                continue
            if resets_at > now and (best is None or value > best):
                best = value
    return best


def missing(bench_dir: Path, subjects: list[str], cases: list[str], runs: int) -> list[tuple]:
    # The harness decides what counts as a finished run, and --skip-complete reruns the rest.
    harness = Path(bench_dir) / "evals" / "harness" / "run_variance.py"
    spec = importlib.util.spec_from_file_location("run_variance", harness)
    rv = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(rv)
    root = Path(bench_dir) / "evals" / ".workspace" / "variance"
    out = []
    for subject in subjects:
        for case in cases:
            nos = [n for n in range(1, runs + 1)
                   if not rv.completed_run(subject, case, "delegated", n, root=root)]
            if nos:
                out.append((subject, case, nos))
    return out


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="quota.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    c = sub.add_parser("check")
    c.add_argument("--runs-dir", type=Path, required=True)
    c.add_argument("--limit", type=float, required=True)
    c.add_argument("--now", type=float, default=None)
    m = sub.add_parser("missing")
    m.add_argument("--bench-dir", type=Path, required=True)
    m.add_argument("--runs", type=int, required=True)
    m.add_argument("--subject", action="append", required=True)
    m.add_argument("--case", action="append", required=True)
    args = ap.parse_args(argv)

    if args.cmd == "check":
        value = reading(args.runs_dir, now=args.now)
        if value is None:
            print("weekly: unknown")
            return 1
        print(f"weekly: {value:.2f}, limit {args.limit:.2f}")
        return 0 if value >= args.limit else 1

    rows = missing(args.bench_dir, args.subject, args.case, args.runs)
    print(f"{sum(len(nos) for *_, nos in rows)} runs missing:")
    for subject, case, nos in rows:
        label = "run" if len(nos) == 1 else "runs"
        print(f"  {subject} {case}: {label} {', '.join(map(str, nos))}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
