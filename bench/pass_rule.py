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

Beside the verdict it reports, per arm, precision, recall and findings per run
as totals over all runs, the Claude Code versions, and the cost. Cost is Claude
Code's list-price estimate, and an arm with any run whose cost is unknown
reports cost-unknown, never 0. Cost and versions never change the verdict or
the exit code. --json-out writes the ledger row that bench/results.py records,
for every verdict.

Usage:
    python3 bench/pass_rule.py \\
        --eval-dir ~/.local/share/.../crb-run/<label>/results/<slug>/ \\
        --bench-dir ~/.local/share/gadfly-bench/bench \\
        --cases bench/cases.txt \\
        [--rerun-eval-dir ~/.local/share/.../crb-run/<rerun label>/results/<slug>/] \\
        [--runs-dir ~/.local/state/gadfly-bench/runs] [--json-out <label>/results-row.json] \\
        [--gadfly-commit <sha>] [--image-id <id>] [--store]

--store scores a label whose runs are in the fetched copy's store/. Those runs have
no launcher records, so their cost and versions are unknown.
"""
import argparse
import datetime
import json
import math
import os
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import subjects as registry  # noqa: E402
import usage  # noqa: E402

RUNS = 3
RERUN_RUNS = (4, 5, 6)
ARM = "delegated"
# export.py writes this file beside each label's judge input.
RUNS_FROM = "runs-from.txt"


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


def join_runs(ws: Path, runs_dir: Path, subjects: list[str], case_ids: list[str], stored: bool = False) -> dict:
    """Cost, Claude Code version and tokens by model for each run under ws, or None with a reason."""
    idx = usage.index(runs_dir) if runs_dir.is_dir() and not stored else None
    first = min((e[0] for es in idx.values() for e in es), default=None) if idx else None
    out = {}
    for subject in subjects:
        for case_id in case_ids:
            for run_no in range(1, RUNS + 1):
                info = {"cost": None, "version": None, "by_model": None, "reason": None}
                run_json = ws / subject / case_id / ARM / f"run-{run_no}.json"
                if not run_json.is_file():
                    info["reason"] = "no-run-record"
                elif stored:
                    # The store keeps no launcher records, and a clone resets run-N.json's mtime,
                    # so the timestamp join could pick a workspace record for the same sandbox.
                    info["reason"] = "stored-run"
                elif idx is None:
                    info["reason"] = "no-run-store"
                else:
                    written = run_json.stat().st_mtime * 1000
                    entry = usage.pick(idx.get((subject, case_id, run_no), []), written)
                    if entry is not None:
                        summary = usage.summarize(entry[2])
                        info.update(cost=summary["api_equiv_cost_usd"], version=summary["claude_code_version"],
                                    by_model=summary["by_model"], image=entry[3] or "host")
                        if info["cost"] is None:
                            info["reason"] = "no-cost-in-events"
                    elif first is not None and written < first:
                        info["reason"] = "predates-run-store"
                    else:
                        info["reason"] = "no-launcher-record"
                out[(subject, case_id, run_no)] = info
    return out


def totals(cases: dict, case_ids: list[str], subject: str) -> dict:
    """Precision, recall and findings per run, as totals over every run of one arm."""
    tp = fp = fn = 0
    for case_id in case_ids:
        for run_no in range(1, RUNS + 1):
            r = cases[case_id][f"{subject}-run{run_no}"]
            tp, fp, fn = tp + r["tp"], fp + r["fp"], fn + r["fn"]
    out = {}
    for name, num, den, reason in (("precision", tp, tp + fp, "no-findings"),
                                   ("recall", tp, tp + fn, "no-answer-key"),
                                   ("findings_per_run", tp + fp, len(case_ids) * RUNS, "no-runs")):
        out[name] = num / den if den else None
        if not den:
            out[f"{name}_reason"] = reason
    return out


def arm_cost(joined: dict, subject: str, case_ids: list[str]) -> dict:
    """The arm's cost total, mean per run and SD of per-run totals, each run summed over the cases."""
    infos = [joined[(subject, c, n)] for c in case_ids for n in range(1, RUNS + 1)]
    unknown = [i["reason"] for i in infos if i["cost"] is None]
    versions = sorted({i["version"] or "unknown" for i in infos})
    tokens = None
    if all(i["by_model"] for i in infos):
        tokens = {}
        for i in infos:
            for model, u in i["by_model"].items():
                t = tokens.setdefault(model, {"input": 0, "output": 0, "cache_read": 0, "cache_write": 0})
                for k in t:
                    t[k] = None if t[k] is None or u.get(k) is None else t[k] + u[k]
        if any(v is None for t in tokens.values() for v in t.values()):
            tokens = None
    out = {"versions": versions, "tokens_by_model": tokens, "unknown": len(unknown), "runs": len(infos),
           "images": sorted({i["image"] for i in infos if "image" in i})}
    if tokens is None:
        out["tokens_by_model_reason"] = "token-counts-unknown"
    if unknown:
        out["cost"], out["cost_reason"] = None, ", ".join(sorted(set(unknown)))
        return out
    per_run = [sum(joined[(subject, c, n)]["cost"] for c in case_ids) for n in range(1, RUNS + 1)]
    total = sum(per_run)
    out["cost"] = {"total": round(total, 6), "mean_per_run": round(total / RUNS, 6),
                   "sd_per_run": round(_stddev(per_run), 6)}
    return out


def format_arm_cost(c: dict) -> str:
    if c["cost"] is None:
        return f"cost-unknown ({c['unknown']} of {c['runs']} runs: {c['cost_reason']})"
    return f"${c['cost']['total']:.2f} total, ${c['cost']['mean_per_run']:.2f} per run (SD ${c['cost']['sd_per_run']:.2f})"


def money(value: float) -> str:
    return f"{'-' if value < 0 else '+'}${abs(value):.2f}"


MODEL_SUFFIX = re.compile(r"_([a-z0-9][a-z0-9-]*)_([a-z0-9][a-z0-9.-]*)(?:_team)?$")


def arm_row(subject: str, run_f1s, cost: dict, scores: dict | None) -> dict:
    m = MODEL_SUFFIX.search(subject)
    row = {"subject": subject, "model": f"{m.group(1)}/{m.group(2)}" if m else None,
           "prompt": "team" if subject.endswith("_team") else "single", "versions": cost["versions"],
           "tokens_by_model": cost["tokens_by_model"], "cost": cost["cost"], "images": cost["images"]}
    for key in ("tokens_by_model_reason", "cost_reason"):
        if key in cost:
            row[key] = cost[key]
    if not m:
        row["model_reason"] = "harness-default"
    if run_f1s is None:
        for key in ("per_run_f1", "mean_f1", "sd_f1", "precision", "recall", "findings_per_run"):
            row[key], row[f"{key}_reason"] = None, "incomplete"
        return row
    row.update(per_run_f1=run_f1s, mean_f1=sum(run_f1s) / len(run_f1s), sd_f1=_stddev(run_f1s), **scores)
    return row


def case_rows(cases: dict, case_ids: list[str], subject: str, joined: dict) -> dict:
    out = {}
    for case_id in case_ids:
        runs = []
        for run_no in range(1, RUNS + 1):
            info = joined[(subject, case_id, run_no)]
            result = cases.get(case_id, {}).get(f"{subject}-run{run_no}")
            if not result or result.get("skipped") or result.get("errors_count") or result.get("errors"):
                run = {"unscored_reason": "not-scored"}
            else:
                run = {"tp": result["tp"], "fp": result["fp"], "fn": result["fn"]}
            run["cost"] = info["cost"]
            if info["cost"] is None:
                run["cost_reason"] = info["reason"]
            runs.append(run)
        out[case_id] = runs
    return out


def label_date(label: str) -> str:
    m = re.search(r"-(\d{4})(\d{2})(\d{2})(?:-|$)", label)
    return f"{m.group(1)}-{m.group(2)}-{m.group(3)}" if m else datetime.date.today().isoformat()


def write_row(args, eval_dir: Path, case_ids, cases, joined, baseline, candidate, costs, verdict, **fields):
    """Write the schema-1 ledger row to --json-out. A missing value is null with a reason."""
    if args.json_out is None:
        return
    # The ledger can already hold the first label's RERUN row, and results.py refuses a duplicate label.
    label = eval_dir.parents[1].name
    if args.rerun_eval_dir is not None:
        label = args.rerun_eval_dir.expanduser().resolve().parents[1].name
        fields["first_label"] = eval_dir.parents[1].name
    slug = re.fullmatch(r"(.+)-batched-([a-z]+)", eval_dir.name)
    judge = {"model": slug.group(1), "transport": slug.group(2)} if slug else \
        {"model": eval_dir.name, "transport": None, "transport_reason": "unparsed-results-folder"}
    row = {"schema": 1, "label": label, "date": label_date(label), "judge": judge,
           "cases_file": args.cases.name, "case_count": len(case_ids), "verdict": verdict,
           "image_id": args.image_id, "gadfly_commit": args.gadfly_commit}
    if args.image_id is None:
        row["image_id_reason"] = "host-run"
    elif any("host" in fields[arm].get("images", ()) for arm in ("baseline_arm", "candidate_arm")):
        # A stored host run that the join picked did not run in the image this call names.
        row["image_id"], row["image_id_reason"] = None, "includes-host-runs"
    if args.gadfly_commit is None:
        row["gadfly_commit_reason"] = "not-given"
    if args.store:
        row["runs_from"] = "store"
    for key in ("threshold", "delta_f1", "delta_cost"):
        row[key] = fields.pop(key, None)
        reason = fields.pop(f"{key}_reason", "incomplete")
        if row[key] is None:
            row[f"{key}_reason"] = reason
    row["lost_findings"] = fields.pop("lost_findings", [])
    row["arms"] = {"baseline": fields.pop("baseline_arm"), "candidate": fields.pop("candidate_arm")}
    row["cases"] = {c: {"baseline": b, "candidate": case_rows(cases, case_ids, candidate, joined)[c]}
                    for c, b in case_rows(cases, case_ids, baseline, joined).items()}
    row.update(fields)
    args.json_out.parent.mkdir(parents=True, exist_ok=True)
    args.json_out.write_text(json.dumps(row, indent=2, sort_keys=True) + "\n")


def print_arm_extras(scores: dict, cost: dict) -> None:
    for name, key, fmt in (("Precision:", "precision", ".4f"), ("Recall:", "recall", ".4f"),
                           ("Findings/run:", "findings_per_run", ".1f")):
        value = scores[key]
        print(f"  {name:<17}{scores[key + '_reason'] if value is None else format(value, fmt)}")
    print(f"  {'Claude Code:':<17}{', '.join(cost['versions'])}")
    print(f"  {'Cost:':<17}{format_arm_cost(cost)}")


def check_runs_from(args, eval_dir: Path, store_dir: Path) -> None:
    """Refuse to score a label against the runs of the other folder, so its runs come from one root."""
    marker = eval_dir.parent / RUNS_FROM
    if marker.is_file():
        recorded = marker.read_text().strip()
    else:
        recorded = "store" if eval_dir.is_relative_to(store_dir) else None
    chosen = "store" if args.store else "workspace"
    if recorded is not None and recorded != chosen:
        fix = "pass --store" if recorded == "store" else "drop --store"
        raise SystemExit(f"pass_rule.py: the runs of {eval_dir.parents[1].name} are in the {recorded}; {fix}")
    # fetch.py refuses a copy with local changes, so a row written into store/ blocks the next fetch.
    if args.json_out is not None and args.json_out.expanduser().resolve().is_relative_to(store_dir):
        raise SystemExit(f"pass_rule.py: --json-out {args.json_out} is inside {store_dir}; write the row elsewhere")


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
    ap.add_argument("--runs-dir", type=Path,
                    default=Path(os.environ.get("GADFLY_BENCH_RUNS")
                                 or Path.home() / ".local/state/gadfly-bench/runs"),
                    help="the launcher's run store, for cost and Claude Code versions")
    ap.add_argument("--json-out", type=Path, default=None, help="write the ledger row here")
    ap.add_argument("--gadfly-commit", default=None, help="the gadfly commit that ran the bench")
    ap.add_argument("--image-id", default=None, help="the agent image's ID, for a container run")
    ap.add_argument("--store", action="store_true",
                    help="read the runs from the fetched copy's store/; stored runs have no cost or version")
    args = ap.parse_args()
    try:
        # A --baseline-id of latest-benched-release resolves as the pointer does.
        baseline = registry.pointer({"baseline": args.baseline_id} if args.baseline_id else registry.load())
    except registry.Refused as e:
        raise SystemExit(f"pass_rule.py: subjects.json: {e}") from None
    candidate = args.candidate_id

    eval_dir = args.eval_dir.expanduser().resolve()
    bench_dir = args.bench_dir.expanduser().resolve()
    store_dir = (bench_dir.parent / "store").resolve()
    check_runs_from(args, eval_dir, store_dir)
    ws = (store_dir if args.store else bench_dir / "evals" / ".workspace") / "variance"
    if args.store and not ws.is_dir():
        raise SystemExit(f"pass_rule.py: --store: no stored runs at {ws}, beside the copy's bench folder")
    print(f"Runs from: {'store' if args.store else 'workspace'}, {ws.resolve()}")

    case_ids = load_cases(args.cases)
    if not case_ids:
        raise SystemExit(f"pass_rule.py: no cases in {args.cases}")
    cases = by_case(load_evaluations(eval_dir))
    joined = join_runs(ws, args.runs_dir.expanduser(), [baseline, candidate], case_ids, stored=args.store)
    costs = {s: arm_cost(joined, s, case_ids) for s in (baseline, candidate)}
    row_args = (args, eval_dir, case_ids, cases, joined, baseline, candidate, costs)
    problems = completeness_problems(cases, case_ids, [baseline, candidate])
    if problems:
        print("INCOMPLETE: the D5 rule needs every case with three scored runs per arm.")
        for line in problems:
            print(f"  {line}")
        write_row(*row_args, "INCOMPLETE", problems=problems,
                  baseline_arm=arm_row(baseline, None, costs[baseline], None),
                  candidate_arm=arm_row(candidate, None, costs[candidate], None))
        return 2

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
            write_row(*row_args, "INCOMPLETE", problems=problems,
                      baseline_arm=arm_row(baseline, None, costs[baseline], None),
                      candidate_arm=arm_row(candidate, None, costs[candidate], None))
            return 2
        lost = still_lost(rerun, first_lost, candidate)
    elif first_lost:
        rerun_needed = True

    scores = {s: totals(cases, case_ids, s) for s in (baseline, candidate)}
    arms = {"baseline_arm": arm_row(baseline, baseline_run_f1s, costs[baseline], scores[baseline]),
            "candidate_arm": arm_row(candidate, candidate_run_f1s, costs[candidate], scores[candidate])}
    delta_f1 = candidate_mean - baseline_mean
    base_cost, cand_cost = costs[baseline]["cost"], costs[candidate]["cost"]
    delta_cost = (round(cand_cost["mean_per_run"] - base_cost["mean_per_run"], 6)
                  if base_cost and cand_cost else None)

    # Report
    print("=" * 60)
    print("GADFLY BENCH RESULT")
    print("=" * 60)
    print(f"\nBaseline ({baseline}):")
    print(f"  Per-run mean F1: {[f'{v:.4f}' for v in baseline_run_f1s]}")
    print(f"  Mean F1:         {baseline_mean:.4f}")
    print(f"  Run-to-run SD:   {baseline_sd:.4f}  (baseline's own SD, used as threshold)")
    print(f"  Threshold:       {threshold:.4f}  (mean - SD)")
    print_arm_extras(scores[baseline], costs[baseline])

    print(f"\nCandidate ({candidate}):")
    print(f"  Per-run mean F1: {[f'{v:.4f}' for v in candidate_run_f1s]}")
    print(f"  Mean F1:         {candidate_mean:.4f}")
    print_arm_extras(scores[candidate], costs[candidate])

    print("\nCandidate - baseline:")
    print(f"  ΔF1:             {delta_f1:+.4f}  (baseline SD {baseline_sd:.4f})")
    if delta_cost is None:
        print("  Δcost:           cost-unknown")
    else:
        print(f"  Δcost:           {money(delta_cost)} per run (SD ${base_cost['sd_per_run']:.2f} baseline,"
              f" ${cand_cost['sd_per_run']:.2f} candidate)")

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
        print(f"  BENCH_ARMS=candidate BENCH_CASES=/tmp/rerun-cases.txt BENCH_RERUN={label} mise run bench --judge")
        # run.sh takes the rerun's arms from this label's row, so a row written elsewhere or not at all
        # would leave the command above to refuse.
        row = args.eval_dir.expanduser().resolve().parents[1] / "results-row.json"
        if args.store or row.is_relative_to(store_dir):
            # A rerun scores its first label without --store, so run.sh refuses a label of stored runs.
            print("This label scored stored runs, and a rerun scores only workspace runs, so run.sh refuses")
            print("the command above. Run a new gate instead.")
        elif args.json_out is None or args.json_out.expanduser().resolve() != row:
            print(f"The rerun reads both arms from {row}, so first score this label again with --json-out {row}.")
        print("=" * 60)
        write_row(*row_args, "RERUN", threshold=threshold, delta_f1=delta_f1, delta_cost=delta_cost,
                  delta_cost_reason="cost-unknown", lost_findings=lost, **arms)
        return 3

    overall = f1_pass and findings_pass
    print(f"\n{'PASS' if overall else 'FAIL'}")
    print("=" * 60)
    write_row(*row_args, "PASS" if overall else "FAIL", threshold=threshold, delta_f1=delta_f1,
              delta_cost=delta_cost, delta_cost_reason="cost-unknown", lost_findings=lost, **arms)

    return 0 if overall else 1


if __name__ == "__main__":
    sys.exit(main())
