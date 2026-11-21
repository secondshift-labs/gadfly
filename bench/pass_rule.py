#!/usr/bin/env python3
"""Score the gadfly bench result by the D5 = A pass rule.

D5 = A rule:
  The candidate passes when:
    1. Its mean F1 across all runs and cases >= baseline mean F1
       minus the baseline's per-run-mean standard deviation (baseline SD).
       SD used: standard deviation of the per-run mean F1 values across the
       baseline's 3 runs (each run's mean F1 over the 16 cases), i.e. the
       run-to-run variability of the baseline's aggregate performance.
    2. No case loses a finding that all three baseline runs found.
       A case that loses one gets one rerun: the candidate's runs 4 to 6 of
       that case, judged in a second label and passed as --rerun-eval-dir.
       It fails only if the rerun misses the finding too. An unchanged skill
       fails the check without the rerun about 18% of the time.

Exits 0 on PASS, 1 on FAIL, 2 when the input is incomplete, and 3 when a
lost finding needs its rerun.

Usage:
    python3 bench/pass_rule.py \\
        --eval-dir ~/.local/share/.../crb-run/<label>/results/<slug>/ \\
        --bench-dir ~/.local/share/gadfly-bench/bench \\
        --cases bench/cases.txt \\
        [--rerun-eval-dir ~/.local/share/.../crb-run/<rerun label>/results/<slug>/]
"""
import argparse
import json
import math
import sys
from pathlib import Path

SUBJECTS_FILE = Path(__file__).resolve().parent / "subjects.json"
RUNS = 3
RERUN_RUNS = (4, 5, 6)
ARM = "delegated"


def f1(tp: int, fp: int, fn: int) -> float:
    denom = tp + 0.5 * (fp + fn)
    return tp / denom if denom > 0 else 0.0


def load_evaluations(eval_dir: Path) -> dict:
    path = eval_dir / "evaluations.json"
    if not path.is_file():
        raise SystemExit(f"pass_rule.py: no evaluations at {path}")
    return json.loads(path.read_text())


def load_cases(cases_file: Path) -> list[str]:
    return [l.strip() for l in cases_file.read_text().splitlines() if l.strip()]


def load_run_records(bench_dir: Path, case_ids: list[str], subjects: list[str]) -> dict:
    """Load run-N.json for cost_usd per (subject, case, run)."""
    ws = bench_dir / "evals" / ".workspace" / "variance"
    records: dict[tuple, dict] = {}
    for subject in subjects:
        for case_id in case_ids:
            for run_no in range(1, RUNS + 1):
                p = ws / subject / case_id / ARM / f"run-{run_no}.json"
                if p.is_file():
                    records[(subject, case_id, run_no)] = json.loads(p.read_text())
    return records


def arm_cost(run_records: dict, subject: str, case_ids: list[str]) -> tuple[float, int, int]:
    """The known cost total for one arm, the runs that reported a cost, and the runs expected.

    A missing record or a null cost_usd is unknown, not zero.
    """
    total, known = 0.0, 0
    for case_id in case_ids:
        for run_no in range(1, RUNS + 1):
            cost = run_records.get((subject, case_id, run_no), {}).get("cost_usd")
            if cost is None:
                continue
            if isinstance(cost, bool) or not isinstance(cost, (int, float)) or not math.isfinite(cost) or cost < 0:
                raise SystemExit(f"pass_rule.py: cost_usd for {subject} {case_id} run {run_no} "
                                 f"is {cost!r}; expected a finite number >= 0 or null")
            total += cost
            known += 1
    return total, known, len(case_ids) * RUNS


def format_cost(total: float, known: int, expected: int) -> str:
    if known == expected:
        return f"${total:.2f} ({known} of {expected} runs)"
    if known == 0:
        return f"unknown (0 of {expected} runs report a cost)"
    return f"incomplete: ${total:.2f} known from {known} of {expected} runs"


def by_case(evaluations: dict) -> dict:
    """Index the judge's entries by case id.

    export.py keys each entry as "<golden_url>#<case_id>", because pad cases
    share a URL with their source case.
    """
    out = {}
    for key, entry in evaluations.items():
        case_id = key.rsplit("#", 1)[1] if "#" in key else key
        if case_id in out:
            raise SystemExit(f"pass_rule.py: two judge entries for case {case_id}")
        out[case_id] = entry
    return out


def completeness_problems(cases: dict, case_ids: list[str], subjects: list[str]) -> list[str]:
    """Every case MUST have a scored result for every run of every arm."""
    problems = []
    for case_id in case_ids:
        entry = cases.get(case_id)
        if entry is None:
            problems.append(f"{case_id}: no judge entry")
            continue
        for subject in subjects:
            for run_no in range(1, RUNS + 1):
                result = entry.get(f"{subject}-run{run_no}")
                if not result or result.get("skipped"):
                    problems.append(f"{case_id}: no scored result for {subject}-run{run_no}")
                elif result.get("errors_count") or result.get("errors"):
                    problems.append(f"{case_id}: the judge reported errors for {subject}-run{run_no}")
    return problems


def per_run_f1s(cases: dict, case_ids: list[str], subject: str) -> list[float]:
    """Mean F1 over the cases, for each run of one subject. Input MUST be complete."""
    means = []
    for run_no in range(1, RUNS + 1):
        scores = []
        for case_id in case_ids:
            r = cases[case_id][f"{subject}-run{run_no}"]
            scores.append(f1(r["tp"], r["fp"], r["fn"]))
        means.append(sum(scores) / len(scores))
    return means


def _stddev(values: list[float]) -> float:
    if len(values) < 2:
        return 0.0
    mean = sum(values) / len(values)
    variance = sum((v - mean) ** 2 for v in values) / (len(values) - 1)
    return math.sqrt(variance)


def matched(result: dict) -> set:
    return {tp["golden_comment"] for tp in result.get("true_positives", [])}


def find_lost_findings(cases: dict, case_ids: list[str], baseline: str,
                       candidate: str) -> list[dict]:
    """Cases where no candidate run found a golden comment that all baseline runs found."""
    lost = []
    for case_id in case_ids:
        entry = cases[case_id]
        all_found = set.intersection(*(matched(entry[f"{baseline}-run{n}"])
                                       for n in range(1, RUNS + 1)))
        found = set().union(*(matched(entry[f"{candidate}-run{n}"])
                              for n in range(1, RUNS + 1)))
        missing = all_found - found
        if missing:
            lost.append({"case": case_id, "missing_findings": sorted(missing)})
    return lost


def rerun_problems(rerun: dict, lost: list[dict], candidate: str) -> list[str]:
    """Every lost case MUST have a scored result for each rerun run."""
    problems = []
    for item in lost:
        entry = rerun.get(item["case"], {})
        for run_no in RERUN_RUNS:
            result = entry.get(f"{candidate}-run{run_no}")
            if not result or result.get("skipped"):
                problems.append(f"{item['case']}: no scored rerun result for {candidate}-run{run_no}")
            elif result.get("errors_count") or result.get("errors"):
                problems.append(f"{item['case']}: the judge reported errors for {candidate}-run{run_no}")
    return problems


def still_lost(rerun: dict, lost: list[dict], candidate: str) -> list[dict]:
    """The lost findings that the rerun's three runs also miss."""
    out = []
    for item in lost:
        found = set().union(*(matched(rerun[item["case"]][f"{candidate}-run{n}"]) for n in RERUN_RUNS))
        missing = [f for f in item["missing_findings"] if f not in found]
        if missing:
            out.append({"case": item["case"], "missing_findings": missing})
    return out


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--eval-dir", required=True, type=Path)
    ap.add_argument("--bench-dir", required=True, type=Path)
    ap.add_argument("--cases", required=True, type=Path)
    ap.add_argument("--baseline-id", default=None,
                    help="the baseline subject id (default: the pointer in bench/subjects.json)")
    ap.add_argument("--candidate-id", default="gadfly-candidate",
                    help="the candidate subject id, which run.sh keys by commit")
    ap.add_argument("--rerun-eval-dir", type=Path, default=None,
                    help="the judge results of the candidate's runs 4 to 6 of each lost case")
    args = ap.parse_args()
    baseline = args.baseline_id or json.loads(SUBJECTS_FILE.read_text())["baseline"]
    candidate = args.candidate_id

    eval_dir = args.eval_dir.expanduser().resolve()
    bench_dir = args.bench_dir.expanduser().resolve()

    case_ids = load_cases(args.cases)
    if not case_ids:
        raise SystemExit(f"pass_rule.py: no cases in {args.cases}")
    cases = by_case(load_evaluations(eval_dir))
    problems = completeness_problems(cases, case_ids, [baseline, candidate])
    if problems:
        print("INCOMPLETE: the D5 rule needs every case with three scored runs per arm.")
        for line in problems:
            print(f"  {line}")
        return 2
    run_records = load_run_records(bench_dir, case_ids, [baseline, candidate])

    # Per-run mean F1 for each subject
    baseline_run_f1s = per_run_f1s(cases, case_ids, baseline)
    candidate_run_f1s = per_run_f1s(cases, case_ids, candidate)

    baseline_mean = sum(baseline_run_f1s) / len(baseline_run_f1s)
    candidate_mean = sum(candidate_run_f1s) / len(candidate_run_f1s)

    # SD: baseline's per-run-mean standard deviation (run-to-run variability)
    baseline_sd = _stddev(baseline_run_f1s)
    threshold = baseline_mean - baseline_sd

    first_lost = find_lost_findings(cases, case_ids, baseline, candidate)
    lost, rerun_needed = first_lost, False
    if first_lost and args.rerun_eval_dir is not None:
        rerun = by_case(load_evaluations(args.rerun_eval_dir.expanduser().resolve()))
        problems = rerun_problems(rerun, first_lost, candidate)
        if problems:
            print("INCOMPLETE: the rerun needs three scored runs of each lost case.")
            for line in problems:
                print(f"  {line}")
            return 2
        lost = still_lost(rerun, first_lost, candidate)
    elif first_lost:
        rerun_needed = True

    baseline_cost = format_cost(*arm_cost(run_records, baseline, case_ids))
    candidate_cost = format_cost(*arm_cost(run_records, candidate, case_ids))

    # Report
    print("=" * 60)
    print("GADFLY BENCH RESULT")
    print("=" * 60)
    print(f"\nBaseline ({baseline}):")
    print(f"  Per-run mean F1: {[f'{v:.4f}' for v in baseline_run_f1s]}")
    print(f"  Mean F1:         {baseline_mean:.4f}")
    print(f"  Run-to-run SD:   {baseline_sd:.4f}  (baseline's own SD, used as threshold)")
    print(f"  Threshold:       {threshold:.4f}  (mean - SD)")
    print(f"  Cost:            {baseline_cost}")

    print(f"\nCandidate ({candidate}):")
    print(f"  Per-run mean F1: {[f'{v:.4f}' for v in candidate_run_f1s]}")
    print(f"  Mean F1:         {candidate_mean:.4f}")
    print(f"  Cost:            {candidate_cost}")

    f1_pass = candidate_mean >= threshold
    findings_pass = len(lost) == 0

    print(f"\nD5 = A rule:")
    print(f"  F1 check:   candidate mean {candidate_mean:.4f} >= threshold {threshold:.4f}"
          f"  -> {'PASS' if f1_pass else 'FAIL'}")
    if first_lost and not rerun_needed:
        print(f"  Lost findings check: {len(first_lost)} case(s) lost a finding all 3 baseline runs found;"
              f" after one rerun, {len(lost)} still did  -> {'PASS' if findings_pass else 'FAIL'}")
    else:
        print(f"  Lost findings check: {len(lost)} case(s) lost a finding all 3 baseline runs found"
              f"  -> {'RERUN' if rerun_needed and f1_pass else 'PASS' if findings_pass else 'FAIL'}")

    if lost:
        print("\n  Lost findings per case:")
        for item in lost:
            print(f"    {item['case']}")
            for fc in item["missing_findings"]:
                print(f"      - {fc}")

    if rerun_needed and f1_pass:
        label = args.eval_dir.expanduser().resolve().parents[1].name
        names = " ".join(item["case"] for item in lost)
        print("\nRERUN: each case above gets one rerun of the candidate's runs 4 to 6.")
        print("It fails only if those runs miss the finding too. From the gadfly checkout at the")
        print("same commit, with the same BENCH_MODEL and BENCH_PROMPT as the first run:")
        print(f"  printf '%s\\n' {names} > /tmp/rerun-cases.txt")
        print(f"  BENCH_ARMS=candidate BENCH_CASES=/tmp/rerun-cases.txt BENCH_RERUN={label} bench/run.sh --judge")
        print("=" * 60)
        return 3

    overall = f1_pass and findings_pass
    print(f"\n{'PASS' if overall else 'FAIL'}")
    print("=" * 60)

    return 0 if overall else 1


if __name__ == "__main__":
    sys.exit(main())
