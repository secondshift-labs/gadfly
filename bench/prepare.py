#!/usr/bin/env python3
"""Build what a first run reads in a bench copy: the CRB clone and the case checkouts.

    prepare.py --bench-dir D [--cases FILE]

crb.clone() fetches CRB at the harness's pin, which export.py reads for the golden comments.
corpus.materialize() builds each `pr` case in FILE, one line per case, and keeps a checkout that
already matches its manifest entry.
"""
import argparse
import subprocess
import sys
from pathlib import Path

MANIFESTS = ("crb-pilot.json", "crb-large.json")
BRANCHES = ("base", "eval-case")


class Refused(Exception):
    pass


def has_branches(dest: Path) -> bool:
    """Whether dest is a checkout with the two branches a run reads."""
    if not (dest / ".git").exists():
        return False
    return all(subprocess.run(["git", "-C", str(dest), "rev-parse", "--verify", "--quiet", f"refs/heads/{b}"],
                              capture_output=True).returncode == 0 for b in BRANCHES)


def prepare(bench_dir: Path, case_ids: list[str]) -> list[str]:
    """Clone CRB and build the cases. Return the padded cases that have no checkout."""
    sys.path.insert(0, str(bench_dir / "evals" / "harness"))
    import corpus
    import crb

    known = {}
    for name in MANIFESTS:
        for case in corpus.load_manifest(bench_dir / "evals" / "corpus" / name):
            known[case["id"]] = case
    unknown = [c for c in case_ids if c not in known]
    if unknown:
        raise Refused(f"cases in no manifest: {', '.join(unknown)}")
    print(f"crb: {crb.clone()}", flush=True)
    missing = []
    for case_id in case_ids:
        case, dest = known[case_id], crb.CHECKOUTS / case_id
        # The bench data repository has no builder for a padded case, because pad_cases.py is not in it.
        # A padded checkout copied from the machine that built it is kept when it holds both branches.
        if case.get("mode") == "padded":
            if has_branches(dest):
                print(f"{case_id}: kept {dest}", flush=True)
            else:
                missing.append(case_id)
            continue
        print(f"{case_id}: {corpus.materialize(case, dest)}", flush=True)
    return missing


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--bench-dir", required=True, type=Path)
    ap.add_argument("--cases", type=Path, default=Path(__file__).resolve().parent / "cases.txt")
    args = ap.parse_args(argv)
    case_ids = [line.strip() for line in args.cases.read_text().splitlines() if line.strip()]
    try:
        missing = prepare(args.bench_dir.resolve(), case_ids)
    except Refused as e:
        print(f"prepare.py: {e}", file=sys.stderr)
        return 2
    if missing:
        print(f"prepare.py: no checkout for the padded cases {', '.join(missing)}. pad_cases.py, which builds "
              "them, is not in the bench data repository. Copy their checkouts from the machine that built "
              "them, or leave them out with BENCH_CASES.", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
