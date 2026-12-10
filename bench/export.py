#!/usr/bin/env python3
"""Build a crb_judge-compatible benchmark_data.json from gadfly bench run records.

Each of the three runs for each subject becomes its own tool entry, so the
judge treats runs independently and pass_rule.py can compute per-run F1.

Output: {bench_crb_run_workspace}/{label}/results/benchmark_data.json, and
runs-from.txt beside it, which names the folder the runs came from.

--store reads the runs from the fetched copy's store/ instead of the workspace.
The label still goes to the workspace, because the pinned copy stays clean.

Usage:
    python3 bench/export.py --bench-dir ~/.local/share/gadfly-bench/bench \\
        --gadfly-dir /path/to/gadfly --label gadfly-bench-20260101-120000 \\
        --cases bench/cases.txt [--store]
"""
import argparse
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import subjects as registry  # noqa: E402

RUNS = 3
# A lost finding's rerun: the candidate's runs 4 to 6 of that case.
RERUN_RUNS = (4, 5, 6)
ARM = "delegated"
FENCED = re.compile(r"```.*?```", re.DOTALL)
PROSE_FLOOR = 500
RUNS_FROM = "runs-from.txt"


def runs_root(bench_dir: Path, store: bool) -> Path:
    """The folder whose variance/ holds a label's runs: the workspace, or the copy's store/."""
    if not store:
        return bench_dir / "evals" / ".workspace"
    root = bench_dir.parent / "store"
    if not (root / "variance").is_dir():
        raise SystemExit(f"--store: no stored runs at {root / 'variance'}, beside the copy's bench folder")
    return root


def _captured_prose(md_path: Path) -> str | None:
    """Full review text from the .md file, or None when only a manifest remains."""
    if not md_path.is_file():
        return None
    body = md_path.read_text()
    return body if len(FENCED.sub("", body).strip()) >= PROSE_FLOOR else None


def _review_comments_from_record(record: dict) -> list[dict]:
    """Fallback: one comment per finding title when no prose is captured."""
    out = []
    for f in record.get("findings") or []:
        body = f.get("title") or f.get("text") or ""
        label = f.get("label", "")
        if label:
            body = f"[{label}] {body}"
        out.append({"path": f.get("file") or "", "line": f.get("line"),
                    "body": body, "created_at": None})
    return out


def load_cases(cases_file: Path, bench_dir: Path) -> list[dict]:
    """All 16 case entries from the bench corpus manifests."""
    sys.path.insert(0, str(bench_dir / "evals" / "harness"))
    import corpus  # noqa: PLC0415 (bench harness, not a package dep)
    case_ids = {l.strip() for l in cases_file.read_text().splitlines() if l.strip()}
    result = []
    seen = set()
    for mf_name in ("evals/corpus/crb-pilot.json", "evals/corpus/crb-large.json"):
        mf = bench_dir / mf_name
        if not mf.is_file():
            continue
        for c in corpus.load_manifest(mf):
            if c["id"] in case_ids and c["id"] not in seen:
                result.append(c)
                seen.add(c["id"])
    missing = case_ids - seen
    if missing:
        print(f"export.py: WARNING: cases not found in manifests: {sorted(missing)}",
              file=sys.stderr)
    return result


def load_golden(cases: list[dict], bench_dir: Path) -> dict[str, list]:
    """Golden comments keyed by case id, read from the pinned CRB clone."""
    sys.path.insert(0, str(bench_dir / "evals" / "harness"))
    import crb  # noqa: PLC0415
    # golden_comments() reads from the clone and keys by case id.
    # It needs the manifest to build the url->id mapping. Use crb-pilot first;
    # the large cases share the same golden sources as their pilot counterparts.
    # TODO(verify): confirm that crb.golden_comments() covers -pad cases
    # (they share the golden_url with the non-pad case, so they should map).
    combined = {}
    for mf_name in ("evals/corpus/crb-pilot.json", "evals/corpus/crb-large.json"):
        mf = bench_dir / mf_name
        if not mf.is_file():
            continue
        combined.update(crb.golden_comments(str(mf)))
    return combined


def case_key(url: str, case_id: str) -> str:
    """The export key for one case.

    Pad cases share a golden_url with their source case, so the URL alone would
    let one case overwrite another. The judge treats the key as opaque.
    """
    return f"{url}#{case_id}"


def build_export(cases: list[dict], golden: dict, variance_ws: Path,
                 subjects: list[str], run_numbers=None) -> dict:
    """Build benchmark_data.json content, one entry per case and one tool per (subject, run)."""
    data: dict[str, dict] = {}
    for case in cases:
        url = case["golden_url"]
        entry = {
            "pr_title": case.get("title", ""),
            "original_url": case.get("original_url"),
            "source_repo": case.get("golden_source", "").removesuffix(".json"),
            "golden_comments": golden.get(case["id"], []),
            "golden_source_file": case.get("golden_source", ""),
            "az_comment": case.get("az_comment"),
            "reviews": [],
        }
        for subject in subjects:
            for run_no in run_numbers or range(1, RUNS + 1):
                tool = f"{subject}-run{run_no}"
                run_json = variance_ws / subject / case["id"] / ARM / f"run-{run_no}.json"
                run_md = run_json.with_suffix(".md")
                if not run_json.is_file():
                    print(f"export.py: missing {run_json}", file=sys.stderr)
                    continue
                record = json.loads(run_json.read_text())
                if record.get("findings") is None or record.get("is_error"):
                    print(f"export.py: skipping failed run {tool}/{case['id']}",
                          file=sys.stderr)
                    continue
                # An empty findings list is either a review that did not run or one that
                # found nothing, and the record cannot tell them apart: failed runs carry
                # is_error false. Sending the prose would let the judge score a failure's
                # explanation as findings. So the run is left out, pass_rule reports the
                # arm INCOMPLETE, and a person reads the run's Coverage and decides.
                if not record["findings"]:
                    print(f"export.py: skipping empty run {tool}/{case['id']}",
                          file=sys.stderr)
                    continue
                prose = _captured_prose(run_md)
                if prose:
                    review_comments = [{"path": None, "line": None,
                                        "body": prose, "created_at": None}]
                else:
                    review_comments = _review_comments_from_record(record)
                entry["reviews"].append({
                    "tool": tool,
                    "repo_name": case["id"],
                    "pr_url": url,
                    "review_comments": review_comments,
                })
        key = case_key(url, case["id"])
        if key in data:
            raise SystemExit(f"export.py: duplicate case {case['id']}")
        data[key] = entry
    return data


ROUTING_LINE = re.compile(r"routing \((?:report only|dispatch)\):[^`\n]*|routing: failed[^`\n]*")


def collect_routing(cases: list[dict], variance_ws: Path,
                    subjects: list[str], run_numbers=None) -> dict:
    """The routing line each run recorded in its Coverage, or None, keyed like build_export.

    It goes to its own file, so that the judge's input stays as it was.
    """
    out: dict[str, dict] = {}
    for case in cases:
        runs = {}
        for subject in subjects:
            for run_no in run_numbers or range(1, RUNS + 1):
                md = variance_ws / subject / case["id"] / ARM / f"run-{run_no}.md"
                m = ROUTING_LINE.search(md.read_text()) if md.is_file() else None
                runs[f"{subject}-run{run_no}"] = m.group(0).strip() if m else None
        out[case_key(case["golden_url"], case["id"])] = runs
    return out


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--bench-dir", required=True, type=Path)
    ap.add_argument("--gadfly-dir", required=True, type=Path)
    ap.add_argument("--label", required=True)
    ap.add_argument("--cases", required=True, type=Path)
    ap.add_argument("--baseline-id", default=None,
                    help="the baseline subject id (default: the pointer in bench/subjects.json)")
    ap.add_argument("--candidate-id", default="gadfly-candidate",
                    help="the candidate subject id, which run.sh keys by commit")
    ap.add_argument("--rerun", action="store_true",
                    help="export only the candidate's runs 4 to 6, for a lost finding's rerun")
    ap.add_argument("--store", action="store_true",
                    help="read the runs from the fetched copy's store/; the label still goes to the workspace")
    args = ap.parse_args()
    if args.store and args.rerun:
        raise SystemExit("export.py: --rerun reads new runs 4 to 6, which only the workspace holds; drop --store")

    bench_dir = args.bench_dir.expanduser().resolve()
    variance_ws = runs_root(bench_dir, args.store) / "variance"
    crb_run_ws = bench_dir / "evals" / ".workspace" / "crb-run"

    cases = load_cases(args.cases, bench_dir)
    golden = load_golden(cases, bench_dir)
    # A rerun exports only the candidate's runs 4 to 6, so it never reads the baseline.
    if args.rerun:
        subjects = [args.candidate_id]
    else:
        try:
            # The pointer of this checkout, read against its own history, as pass_rule.py reads it.
            # A --baseline-id of latest-benched-release resolves the same way.
            baseline = registry.pointer({"baseline": args.baseline_id} if args.baseline_id else registry.load())
        except registry.Refused as e:
            raise SystemExit(f"export.py: subjects.json: {e}") from None
        subjects = [baseline, args.candidate_id]
    run_numbers = RERUN_RUNS if args.rerun else None
    data = build_export(cases, golden, variance_ws, subjects, run_numbers)

    out_dir = crb_run_ws / args.label / "results"
    out_dir.mkdir(parents=True, exist_ok=True)
    out_path = out_dir / "benchmark_data.json"
    out_path.write_text(json.dumps(data, indent=2) + "\n")
    routing = collect_routing(cases, variance_ws, subjects, run_numbers)
    (out_dir / "routing.json").write_text(json.dumps(routing, indent=2) + "\n")
    # pass_rule.py reads this to refuse scoring the label against the other folder's runs.
    (out_dir / RUNS_FROM).write_text(("store" if args.store else "workspace") + "\n")

    tools = {r["tool"] for entry in data.values() for r in entry["reviews"]}
    print(f"export.py: wrote {len(data)} cases, {len(tools)} tools to {out_path}, from the runs in {variance_ws}",
          file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
