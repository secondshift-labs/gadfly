#!/usr/bin/env python3
"""Free the disk that finished gates leave behind: review sandboxes and old bench images.

    clean.py [--apply] [--baseline] [--bench-dir D] [--gadfly-dir G]

Without --apply it prints what it would remove and the bytes that frees. It removes:

- sandbox-N folders of a subject that a row in bench/results.jsonl names as its candidate, and of
  a recorded baseline's -dryrun scratch subject. --baseline adds the recorded baselines.
- gadfly-bench:* images other than the one for this checkout's HEAD, and gadfly-bench-test:* images.

A sandbox goes only when its run-N.json is beside it. The run records, the run store and the
crb-run results stay. It refuses to run while a gate runs: each gate holds the state folder's
bench.lock shared, through bench/lock.py, and this script holds it exclusive until it exits.
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import lock as bench_lock  # noqa: E402

GB = 10**9
DOCKER_TIMEOUT = 20
SANDBOX = re.compile(r"sandbox-([0-9]+)")
# The judge and the harness can also run without run.sh, and they write into the same workspace.
GATE_SCRIPTS = ("bench/run.sh", "run_variance.py", "crb_judge.py")
# ps joins the arguments with spaces, so no parse can tell where a path ends. A false refusal costs
# one more cleanup run, and a false pass can delete a live sandbox. So any process that names a
# gate script counts as a gate, unless its program only reads files.
VIEWERS = {"ack", "ag", "awk", "bat", "cat", "egrep", "emacs", "fgrep", "grep", "head", "less", "more",
           "nano", "nvim", "rg", "sed", "tail", "vi", "view", "vim", "wc"}


class Refused(Exception):
    pass


def processes() -> list[tuple[int, str]]:
    ps = subprocess.Popen(["ps", "-axo", "pid=,command="], stdout=subprocess.PIPE, text=True)
    out, _ = ps.communicate()
    if ps.returncode != 0:
        raise Refused(f"ps exited {ps.returncode}, so no running gate could be ruled out")
    rows = []
    for line in out.splitlines():
        pid, _, command = line.strip().partition(" ")
        if pid.isdigit() and int(pid) != ps.pid:
            rows.append((int(pid), command.strip()))
    return rows


def is_gate(command: str) -> bool:
    if not any(script in command for script in GATE_SCRIPTS):
        return False
    words = command.split()
    return not words or os.path.basename(words[0]) not in VIEWERS


def running_gates() -> list[tuple[int, str]]:
    return [(pid, cmd) for pid, cmd in processes() if pid != os.getpid() and is_gate(cmd)]


def recorded_subjects(results: Path) -> tuple[set[str], set[str]]:
    candidates, baselines = set(), set()
    for line in results.read_text().splitlines():
        if line.strip():
            arms = json.loads(line)["arms"]
            candidates.add(arms["candidate"]["subject"])
            baselines.add(arms["baseline"]["subject"])
    return candidates, baselines


def sandboxes(subject_dir: Path) -> list[Path]:
    """The subject's sandbox-N folders, as variance/<subject>/<case>/<arm>/sandbox-N."""
    found = []
    for path in sorted(subject_dir.glob("*/*/sandbox-*")):
        if SANDBOX.fullmatch(path.name) and path.is_dir() and not path.is_symlink():
            found.append(path)
    return found


def has_record(sandbox: Path) -> bool:
    n = SANDBOX.fullmatch(sandbox.name).group(1)
    return (sandbox.parent / f"run-{n}.json").is_file()


def freed_bytes(paths: list[Path]) -> int:
    """The bytes that removing paths frees.

    A sandbox's object store hardlinks the case checkout's, so a file frees its blocks only when
    every link to it is inside paths.
    """
    folders, links = {}, {}
    for top in paths:
        for root, dirs, files in os.walk(top):
            st = os.lstat(root)
            folders[(st.st_dev, st.st_ino)] = st.st_blocks * 512
            # os.walk lists a link to a folder under dirs without entering it.
            for name in [*files, *(d for d in dirs if os.path.islink(os.path.join(root, d)))]:
                st = os.lstat(os.path.join(root, name))
                seen, _ = links.get((st.st_dev, st.st_ino), (0, 0))
                links[(st.st_dev, st.st_ino)] = (seen + 1, st)
    return sum(folders.values()) + sum(st.st_blocks * 512 for seen, st in links.values() if seen >= st.st_nlink)


def gb(n: int) -> str:
    return f"{n / GB:.1f} GB"


def plural(n: int, word: str) -> str:
    return f"{n} {word}" if n == 1 else f"{n} {word}es"


def plan_sandboxes(variance: Path, results: Path, baseline: bool) -> tuple[list[Path], list[str]]:
    candidates, baselines = recorded_subjects(results)
    remove, notes = [], []
    if not variance.is_dir():
        return remove, [f"No workspace at {variance}, so no sandbox to remove."]
    for subject_dir in sorted(p for p in variance.iterdir() if p.is_dir() and not p.is_symlink()):
        subject = subject_dir.name
        found = sandboxes(subject_dir)
        if not found:
            continue
        stored = [s for s in found if has_record(s)]
        for s in found:
            if s not in stored:
                notes.append(f"Keeps {s}: it has no run-{SANDBOX.fullmatch(s.name).group(1)}.json beside it.")
        dry_scratch = subject.endswith("-dryrun") and subject[:-len("-dryrun")] in baselines
        if subject in candidates or dry_scratch or (baseline and subject in baselines):
            remove.extend(stored)
            continue
        size = gb(freed_bytes(stored))
        if subject in baselines:
            notes.append(f"Keeps {plural(len(stored), 'sandbox')} of {subject}: it is a baseline that later "
                         f"gates share. Pass --baseline to remove them ({size}).")
        else:
            notes.append(f"Keeps {plural(len(found), 'sandbox')} of {subject}: no row in {results} "
                         f"names it, so its gate may not be recorded yet ({gb(freed_bytes(found))}).")
    return remove, notes


def docker(*args: str) -> subprocess.CompletedProcess:
    cmd = [os.environ.get("GADFLY_BENCH_DOCKER", "docker"), *args]
    try:
        return subprocess.run(cmd, capture_output=True, text=True, timeout=DOCKER_TIMEOUT, check=False)
    except subprocess.TimeoutExpired:
        raise Refused(f"docker did not answer in {DOCKER_TIMEOUT} s on `{' '.join(args)}`, so no image "
                      f"was removed. Check Docker, then run mise run bench:clean again.") from None


def plan_images(gadfly_dir: Path) -> list[tuple[str, str]]:
    head = subprocess.run(["git", "-C", str(gadfly_dir), "rev-parse", "--short=12", "HEAD"],
                          capture_output=True, text=True, check=True).stdout.strip()
    keep = f"gadfly-bench:{head}"
    p = docker("image", "ls", "--format", "{{json .}}")
    if p.returncode != 0:
        raise Refused(f"docker image ls failed: {p.stderr.strip() or p.returncode}")
    out = []
    for line in p.stdout.splitlines():
        image = json.loads(line)
        ref = f"{image['Repository']}:{image['Tag']}"
        if image["Repository"] in ("gadfly-bench", "gadfly-bench-test") and image["Tag"] != "<none>" and ref != keep:
            out.append((ref, image.get("Size", "?")))
    return sorted(out)


def main(argv: list[str]) -> int:
    here = Path(__file__).resolve().parent
    ap = argparse.ArgumentParser(prog="clean.py", description=__doc__.split("\n\n")[0])
    ap.add_argument("--apply", action="store_true", help="remove them; without it, only print what would go")
    ap.add_argument("--baseline", action="store_true", help="also remove the recorded baselines' sandboxes")
    ap.add_argument("--bench-dir", type=Path, default=None, help="the fetched bench copy (default: bench:fetch's)")
    ap.add_argument("--gadfly-dir", type=Path, default=here.parent)
    args = ap.parse_args(argv)

    lock = bench_lock.exclusive()
    if lock is None:
        print("clean.py: a gate holds the bench lock, so nothing was removed. Run it again after the gate ends.",
              file=sys.stderr)
        return 2
    # A harness or a judge started by hand, or a gate from a checkout without the lock, holds no lock.
    gates = running_gates()
    if gates:
        listed = "; ".join(f"PID {pid}: {cmd}" for pid, cmd in gates)
        print(f"clean.py: a process that names a gate script is running, so nothing was removed. If it is no "
              f"gate, such as a shell command that names one, let it end, then run this again. {listed}",
              file=sys.stderr)
        return 2

    if args.bench_dir is None:
        fetched = subprocess.run([sys.executable, str(here / "fetch.py"), "--print-dir"], capture_output=True,
                                 text=True, check=True).stdout.strip()
        args.bench_dir = Path(fetched) / "bench"
    variance = (args.bench_dir / "evals" / ".workspace" / "variance").resolve()
    results = args.gadfly_dir / "bench" / "results.jsonl"
    remove, notes = plan_sandboxes(variance, results, args.baseline)
    verb = "Removed" if args.apply else "Would remove"
    code = 0

    total = 0
    by_subject = {}
    for s in remove:
        by_subject.setdefault(s.relative_to(variance).parts[0], []).append(s)
    for subject, paths in by_subject.items():
        size = freed_bytes(paths)
        total += size
        if args.apply:
            for s in paths:
                # A linked case or arm folder would lead rmtree outside the workspace.
                if variance not in s.resolve().parents:
                    raise SystemExit(f"clean.py: {s} is outside {variance}; nothing more was removed")
                shutil.rmtree(s)
        print(f"{verb} {plural(len(paths), 'sandbox')} of {subject} ({gb(size)})")
    for note in notes:
        print(note)

    try:
        images = plan_images(args.gadfly_dir)
    except FileNotFoundError:
        images = []
        print("Found no docker on this machine, so no image to remove.")
    except Refused as why:
        images = []
        # Piped, stdout is block-buffered, and the error would print above the sandboxes it follows.
        sys.stdout.flush()
        print(f"clean.py: {why}", file=sys.stderr)
        code = 1
    for ref, size in images:
        if args.apply:
            p = docker("image", "rm", ref)
            if p.returncode != 0:
                print(f"clean.py: docker image rm {ref} failed: {p.stderr.strip()}", file=sys.stderr)
                code = 1
                continue
        print(f"{verb} image {ref} ({size})")

    if args.apply:
        print(f"Freed {gb(total)} of sandboxes.")
    else:
        print(f"Would free {gb(total)} of sandboxes. To remove them, run: mise run bench:clean --apply")
    return code


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except Refused as why:
        sys.exit(f"clean.py: {why}")
