#!/usr/bin/env python3
"""The bench lock: bench work holds it shared, and bench/clean.py holds it exclusive.

    lock.py shared [--state-dir D] -- COMMAND...
        Run COMMAND while it holds the lock shared, and exit with its code.
    lock.py shared --fd N
        Lock the inherited descriptor N shared, for bench/run.sh. Exits 3 while bench:clean holds it.

The lock is an flock on bench.lock in the state folder, so the kernel drops it when its last
holder exits. Shared holders do not block each other, so two gates can run together.
"""
import argparse
import fcntl
import os
import sys
from pathlib import Path


def state_dir() -> Path:
    return Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local" / "state") / "gadfly-bench"


def open_lock(state: Path | None = None):
    state = state or state_dir()
    state.mkdir(parents=True, exist_ok=True)
    return open(state / "bench.lock", "a")


def take(fd, mode: int) -> bool:
    try:
        fcntl.flock(fd, mode | fcntl.LOCK_NB)
    except BlockingIOError:
        return False
    return True


def exclusive(state: Path | None = None):
    """The lock file, held exclusive, or None while bench work holds it."""
    lock = open_lock(state)
    if not take(lock, fcntl.LOCK_EX):
        lock.close()
        return None
    return lock


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="lock.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    s = sub.add_parser("shared")
    s.add_argument("--state-dir", type=Path, default=None)
    s.add_argument("--fd", type=int, default=None)
    s.add_argument("command", nargs=argparse.REMAINDER)
    args = ap.parse_args(argv)
    command = args.command[1:] if args.command[:1] == ["--"] else args.command

    if args.fd is not None:
        if command:
            ap.error("--fd takes no command")
        return 0 if take(args.fd, fcntl.LOCK_SH) else 3
    if not command:
        ap.error("shared needs --fd N or -- COMMAND")
    lock = open_lock(args.state_dir)
    if not take(lock, fcntl.LOCK_SH):
        print("lock.py: mise run bench:clean is removing sandboxes and images. Run this again when it ends.",
              file=sys.stderr)
        return 2
    # The command inherits the locked descriptor across exec, so it holds the lock until it and
    # every process it starts have exited.
    os.set_inheritable(lock.fileno(), True)
    os.execvp(command[0], command)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
