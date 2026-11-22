#!/usr/bin/env python3
"""Build what a first run reads in a bench copy: the CRB clone and the case checkouts.

    prepare.py --bench-dir D [--cases FILE]

crb.clone() fetches CRB at the harness's pin, which export.py reads for the golden comments.
crb.materialize_all() builds each case in FILE, one line per case, padded cases included, and
keeps a checkout that already matches its manifest entry. corpus.require() then checks every
case, so a run never starts on an empty or partial checkout.
"""
import argparse
import sys
from pathlib import Path


class Refused(Exception):
    pass


def prepare(bench_dir: Path, case_ids: list[str]) -> None:
    harness = bench_dir / "evals" / "harness"
    if not (harness / "crb.py").is_file():
        raise Refused(f"{bench_dir} is not a bench copy: it has no evals/harness/crb.py. Run mise run bench:fetch")
    sys.path.insert(0, str(harness))
    import corpus
    import crb

    # The f4e3f8d harness has no padded builder, so checking before the clone keeps it from half-building.
    if not hasattr(crb, "materialize_all"):
        raise Refused(f"the harness in {bench_dir} has no crb.py --materialize, so it cannot build the padded "
                      "cases. Point bench/source.json at a gadfly-bench commit that has it, then run "
                      "mise run bench:fetch")
    known = crb.manifest_cases(crb.MANIFESTS)
    unknown = [c for c in case_ids if c not in known]
    if unknown:
        raise Refused(f"cases in no manifest: {', '.join(unknown)}")
    print(f"crb: {crb.clone()}", flush=True)
    crb.materialize_all(crb.MANIFESTS, case_ids)
    bad = []
    for case_id in case_ids:
        try:
            corpus.require(crb.CHECKOUTS / case_id, known[case_id])
        except corpus.CheckoutMissing as e:
            print(f"{case_id}: {e}", file=sys.stderr)
            bad.append(case_id)
    if bad:
        raise Refused(f"no usable checkout for {', '.join(bad)}. Rerun prepare to rebuild them")
    print(f"{len(case_ids)}/{len(case_ids)} cases checked", flush=True)


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--bench-dir", required=True, type=Path)
    ap.add_argument("--cases", type=Path, default=Path(__file__).resolve().parent / "cases.txt")
    args = ap.parse_args(argv)
    case_ids = list(dict.fromkeys(line.strip() for line in args.cases.read_text().splitlines() if line.strip()))
    try:
        prepare(args.bench_dir.resolve(), case_ids)
    except Refused as e:
        print(f"prepare.py: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
