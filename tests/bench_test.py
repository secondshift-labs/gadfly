"""Unit tests for bench/export.py and bench/pass_rule.py."""
import importlib.util
import json
import os
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

# The image runs as uid 1000. On Linux a bind mount keeps the host's owner, so bench/launch.py and bench/login.sh
# refuse a host user with any other uid, and a test that drives them through a container can only pass as that
# user. A GitHub runner is uid 1001. Docker Desktop on macOS maps the owner, so there every user passes.
OTHER_LINUX_USER = sys.platform.startswith("linux") and os.getuid() != 1000
NEEDS_THE_IMAGE_USER = unittest.skipIf(OTHER_LINUX_USER, "on Linux the bench runs only as uid 1000, the image's user")

REPO = Path(__file__).resolve().parents[1]
BENCH = REPO / "bench"


def _load(name: str, path: Path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


export = _load("export", BENCH / "export.py")
pass_rule = _load("pass_rule", BENCH / "pass_rule.py")
resolver = _load("subjects", BENCH / "subjects.py")
REGISTRY = json.loads((BENCH / "subjects.json").read_text())
# The unit tests take the baseline as an argument. The run.sh tests resolve the pointer in their own
# repository, so no test runs git here to resolve it.
BASE = "gadfly-baseline-0123456789ab"
# The run.sh fixtures point at latest-benched-release, whatever the registry pins, so its template is the
# baseline's entry there.
POINTER_ENTRY = next(s for s in REGISTRY["subjects"] if s["id"] == resolver.LATEST)
BASE_SKILL = POINTER_ENTRY["dry_run"]["skill"]
BASE_KIND = POINTER_ENTRY["kind"]
RELEASE_TAG = "v" + json.loads((REPO / resolver.MANIFEST).read_text())["."]
# The baseline that a rerun's first label was judged against, which the pointer has left since.
RERUN_BASE = "gadfly-baseline-aaaaaaaaaaaa"
CAND = "gadfly-candidate"


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------

def _make_record(findings=None, is_error=False, cost_usd=None):
    return {
        "case": "test-case",
        "arm": "delegated",
        "run": 1,
        "subject": BASE,
        "exit": 0,
        "is_error": is_error,
        "cost_usd": cost_usd,
        "findings": findings,
    }


def _make_evaluations(baseline_tp, baseline_fp, baseline_fn,
                      candidate_tp, candidate_fp, candidate_fn,
                      url="https://github.com/example/repo/pull/1",
                      runs=3):
    """Build a minimal evaluations.json structure for three runs each."""
    entry = {}
    for run_no in range(1, runs + 1):
        entry[f"{BASE}-run{run_no}"] = {
            "skipped": False,
            "tp": baseline_tp,
            "fp": baseline_fp,
            "fn": baseline_fn,
            "precision": baseline_tp / (baseline_tp + baseline_fp) if (baseline_tp + baseline_fp) else 0.0,
            "recall": baseline_tp / (baseline_tp + baseline_fn) if (baseline_tp + baseline_fn) else 0.0,
            "true_positives": [{"golden_comment": f"finding-{i}"}
                               for i in range(baseline_tp)],
            "false_positives": [],
            "false_negatives": [],
        }
        entry[f"gadfly-candidate-run{run_no}"] = {
            "skipped": False,
            "tp": candidate_tp,
            "fp": candidate_fp,
            "fn": candidate_fn,
            "precision": candidate_tp / (candidate_tp + candidate_fp) if (candidate_tp + candidate_fp) else 0.0,
            "recall": candidate_tp / (candidate_tp + candidate_fn) if (candidate_tp + candidate_fn) else 0.0,
            "true_positives": [{"golden_comment": f"finding-{i}"}
                               for i in range(candidate_tp)],
            "false_positives": [],
            "false_negatives": [],
        }
    return {f"{url}#test-case": entry}


# ---------------------------------------------------------------------------
# export.py tests
# ---------------------------------------------------------------------------

class TestCapturedProse(unittest.TestCase):

    def test_prose_returned_when_long_enough(self):
        body = "This is a code review. " * 40  # > 500 chars outside fences
        result = export._captured_prose.__wrapped__(body) if hasattr(
            export._captured_prose, "__wrapped__") else None
        # Call directly by writing a temp file
        with tempfile.NamedTemporaryFile(suffix=".md", mode="w", delete=False) as f:
            f.write(body)
            tmp = Path(f.name)
        try:
            result = export._captured_prose(tmp)
            self.assertEqual(result, body)
        finally:
            tmp.unlink()

    def test_prose_none_when_only_fence(self):
        body = "```json\n{\"findings\": []}\n```\n"
        with tempfile.NamedTemporaryFile(suffix=".md", mode="w", delete=False) as f:
            f.write(body)
            tmp = Path(f.name)
        try:
            result = export._captured_prose(tmp)
            self.assertIsNone(result)
        finally:
            tmp.unlink()

    def test_prose_none_for_missing_file(self):
        result = export._captured_prose(Path("/nonexistent/path.md"))
        self.assertIsNone(result)


class TestReviewCommentsFromRecord(unittest.TestCase):

    def test_builds_comments_from_findings(self):
        record = _make_record(findings=[
            {"file": "foo.py", "line": 10, "label": "issue", "title": "Bug A"},
            {"file": "bar.py", "line": None, "label": "suggestion", "title": "Suggestion B"},
        ])
        comments = export._review_comments_from_record(record)
        self.assertEqual(len(comments), 2)
        self.assertIn("Bug A", comments[0]["body"])
        self.assertIn("issue", comments[0]["body"])
        self.assertIsNone(comments[0]["created_at"])

    def test_empty_findings(self):
        record = _make_record(findings=[])
        self.assertEqual(export._review_comments_from_record(record), [])


CASE = {
    "id": "test-case",
    "golden_url": "https://github.com/example/repo/pull/1",
    "title": "Test PR",
    "original_url": None,
    "golden_source": "example.json",
    "az_comment": None,
}
KEY = "https://github.com/example/repo/pull/1#test-case"


class TestBuildExport(unittest.TestCase):

    def _make_run_files(self, tmp: Path, subject: str, case_id: str,
                        run_no: int, findings=None, prose=None):
        arm_dir = tmp / subject / case_id / "delegated"
        arm_dir.mkdir(parents=True, exist_ok=True)
        record = _make_record(findings=findings or [
            {"file": "f.py", "line": 1, "label": "issue", "title": "Title"}
        ])
        record["subject"] = subject
        (arm_dir / f"run-{run_no}.json").write_text(json.dumps(record))
        md_body = prose or ("This is a review. " * 40)
        (arm_dir / f"run-{run_no}.md").write_text(md_body)

    def _all_runs(self, ws, case_id, subjects=(BASE, CAND)):
        for subject in subjects:
            for run_no in range(1, export.RUNS + 1):
                self._make_run_files(ws, subject, case_id, run_no)

    def test_builds_one_tool_per_run(self):
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            self._all_runs(ws, "test-case")
            data = export.build_export([CASE], {}, ws, [BASE, CAND])
            tools = {r["tool"] for r in data[KEY]["reviews"]}
            self.assertEqual(len(tools), 6)
            self.assertIn(f"{BASE}-run1", tools)
            self.assertIn("gadfly-candidate-run3", tools)

    def test_a_rerun_exports_only_the_candidates_runs_4_to_6(self):
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            self._all_runs(ws, "test-case")
            for run_no in (4, 5, 6):
                self._make_run_files(ws, "gadfly-candidate", "test-case", run_no)
            data = export.build_export([CASE], {}, ws, ["gadfly-candidate"], export.RERUN_RUNS)
            tools = sorted(r["tool"] for r in data[KEY]["reviews"])
            self.assertEqual(tools, ["gadfly-candidate-run4", "gadfly-candidate-run5", "gadfly-candidate-run6"])

    def test_cases_sharing_a_url_stay_separate(self):
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            pad = {**CASE, "id": "test-case-pad"}
            self._all_runs(ws, "test-case")
            self._all_runs(ws, "test-case-pad")
            data = export.build_export([CASE, pad], {}, ws, [BASE, CAND])
            self.assertEqual(sorted(data), [KEY, KEY + "-pad"])
            self.assertEqual({r["repo_name"] for r in data[KEY + "-pad"]["reviews"]}, {"test-case-pad"})

    def test_candidate_id_names_the_tools(self):
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            subjects = [BASE, "gadfly-candidate-abc123"]
            self._all_runs(ws, "test-case", subjects)
            data = export.build_export([CASE], {}, ws, subjects)
            tools = {r["tool"] for r in data[KEY]["reviews"]}
            self.assertIn("gadfly-candidate-abc123-run2", tools)

    def test_skips_failed_run(self):
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            arm_dir = ws / BASE / "test-case" / "delegated"
            arm_dir.mkdir(parents=True, exist_ok=True)
            (arm_dir / "run-1.json").write_text(json.dumps(_make_record(findings=None, is_error=True)))
            (arm_dir / "run-1.md").write_text("")
            for run_no in [2, 3]:
                self._make_run_files(ws, BASE, "test-case", run_no)
            for run_no in range(1, export.RUNS + 1):
                self._make_run_files(ws, "gadfly-candidate", "test-case", run_no)
            data = export.build_export([CASE], {}, ws, [BASE, CAND])
            tools = {r["tool"] for r in data[KEY]["reviews"]}
            self.assertEqual(len(tools), 5)
            self.assertNotIn(f"{BASE}-run1", tools)


    def test_skips_empty_run_even_with_long_prose(self):
        # A run that reviewed nothing can still write long Coverage prose about why.
        # The judge would score that prose, so the export MUST leave the run out.
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            arm_dir = ws / "gadfly-candidate" / "test-case" / "delegated"
            arm_dir.mkdir(parents=True, exist_ok=True)
            (arm_dir / "run-1.json").write_text(json.dumps(_make_record(findings=[])))
            (arm_dir / "run-1.md").write_text("The review did not run. " * 40)
            for run_no in range(1, export.RUNS + 1):
                self._make_run_files(ws, BASE, "test-case", run_no)
            for run_no in [2, 3]:
                self._make_run_files(ws, "gadfly-candidate", "test-case", run_no)
            data = export.build_export([CASE], {}, ws, [BASE, CAND])
            tools = {r["tool"] for r in data[KEY]["reviews"]}
            self.assertEqual(len(tools), 5)
            self.assertNotIn("gadfly-candidate-run1", tools)

    def test_skips_a_completed_empty_review_too(self):
        # The record cannot tell a clean review from a failed one, so both are left out
        # for a person to decide. This pins that choice.
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            arm_dir = ws / "gadfly-candidate" / "test-case" / "delegated"
            arm_dir.mkdir(parents=True, exist_ok=True)
            (arm_dir / "run-1.json").write_text(json.dumps(_make_record(findings=[])))
            (arm_dir / "run-1.md").write_text("Reviewed the whole diff and found no defects.")
            for run_no in range(1, export.RUNS + 1):
                self._make_run_files(ws, BASE, "test-case", run_no)
            for run_no in [2, 3]:
                self._make_run_files(ws, "gadfly-candidate", "test-case", run_no)
            data = export.build_export([CASE], {}, ws, [BASE, CAND])
            self.assertNotIn("gadfly-candidate-run1", {r["tool"] for r in data[KEY]["reviews"]})

class TestCollectRouting(unittest.TestCase):

    def test_collects_the_line_per_run(self):
        line = ("routing (report only): depth=quick; lenses=correctness (required); "
                "signals=none; 4 meaningful lines in 1 system (src); wide reach=unknown")
        with tempfile.TemporaryDirectory() as tmp_str:
            ws = Path(tmp_str)
            for subject in (BASE, CAND):
                arm = ws / subject / "test-case" / "delegated"
                arm.mkdir(parents=True)
                for run_no in range(1, export.RUNS + 1):
                    (arm / f"run-{run_no}.json").write_text(json.dumps(_make_record()))
            cand = ws / "gadfly-candidate" / "test-case" / "delegated"
            (cand / "run-1.md").write_text(f"Coverage\n- Routing: `{line}`\n")
            (cand / "run-2.md").write_text("Coverage\n- routing: failed (no such ref)\n")
            dispatched = line.replace("(report only)", "(dispatch)")
            (cand / "run-3.md").write_text(f"Coverage\n- Routing: `{dispatched}`\n")
            routing = export.collect_routing([CASE], ws, [BASE, CAND])
            runs = routing[KEY]
            self.assertEqual(runs["gadfly-candidate-run1"], line)
            self.assertEqual(runs["gadfly-candidate-run2"], "routing: failed (no such ref)")
            self.assertEqual(runs["gadfly-candidate-run3"], dispatched)
            self.assertIsNone(runs[f"{BASE}-run1"])


# ---------------------------------------------------------------------------
# pass_rule.py tests
# ---------------------------------------------------------------------------

class TestF1(unittest.TestCase):

    def test_perfect(self):
        self.assertAlmostEqual(pass_rule.f1(5, 0, 0), 1.0)

    def test_zero_tp(self):
        self.assertAlmostEqual(pass_rule.f1(0, 3, 2), 0.0)

    def test_typical(self):
        # tp=3 fp=1 fn=1 -> F1 = 3 / (3 + 0.5*2) = 3/4 = 0.75
        self.assertAlmostEqual(pass_rule.f1(3, 1, 1), 0.75)

    def test_all_zero(self):
        self.assertAlmostEqual(pass_rule.f1(0, 0, 0), 0.0)


class TestStddev(unittest.TestCase):

    def test_zero_variance(self):
        self.assertAlmostEqual(pass_rule._stddev([0.5, 0.5, 0.5]), 0.0)

    def test_single_value(self):
        self.assertAlmostEqual(pass_rule._stddev([0.5]), 0.0)

    def test_typical(self):
        # [0.4, 0.5, 0.6] -> mean=0.5, sum_sq_dev=0.02, var=0.01, sd=0.1
        self.assertAlmostEqual(pass_rule._stddev([0.4, 0.5, 0.6]), 0.1)


class TestPerRunF1s(unittest.TestCase):
    def test_computes_per_run_means(self):
        cases = pass_rule.by_case(_make_evaluations(4, 1, 1, 3, 1, 2))
        means = pass_rule.per_run_f1s(cases, ["test-case"], BASE)
        self.assertEqual(len(means), 3)
        self.assertAlmostEqual(means[0], pass_rule.f1(4, 1, 1))


class TestPassRule(unittest.TestCase):
    def _main(self, evaluations, cases_lines=("test-case",), candidate_id=None, rerun=None, records=None,
              baseline_id=None):
        with tempfile.TemporaryDirectory() as tmp_str:
            tmp = Path(tmp_str)
            # records: {(subject, case, run): run-N.json content}, as run_variance.py stores them.
            for (subject, case_id, run_no), record in (records or {}).items():
                d = tmp / "evals" / ".workspace" / "variance" / subject / case_id / "delegated"
                d.mkdir(parents=True, exist_ok=True)
                (d / f"run-{run_no}.json").write_text(json.dumps(record))
            (tmp / "evaluations.json").write_text(json.dumps(evaluations))
            (tmp / "cases.txt").write_text("\n".join(cases_lines) + "\n")
            argv = sys.argv
            sys.argv = ["pass_rule.py", "--eval-dir", str(tmp), "--bench-dir", str(tmp),
                        "--cases", str(tmp / "cases.txt"), "--runs-dir", str(tmp / "runs")]
            if candidate_id:
                sys.argv += ["--candidate-id", candidate_id]
            sys.argv += ["--baseline-id", baseline_id or BASE]
            if rerun is not None:
                (tmp / "rerun").mkdir()
                (tmp / "rerun" / "evaluations.json").write_text(json.dumps(rerun))
                sys.argv += ["--rerun-eval-dir", str(tmp / "rerun")]
            import io, contextlib
            out = io.StringIO()
            try:
                with contextlib.redirect_stdout(out):
                    code = pass_rule.main()
            finally:
                sys.argv = argv
            return code, out.getvalue()

    def test_pass_case(self):
        code, out = self._main(_make_evaluations(4, 1, 1, 4, 1, 1))
        self.assertEqual(code, 0, out)
        self.assertIn("PASS", out)

    def test_f1_drop_fail(self):
        code, out = self._main(_make_evaluations(4, 0, 0, 1, 3, 3))
        self.assertEqual(code, 1, out)

    def _lost_finding_1(self):
        evaluations = _make_evaluations(2, 0, 0, 2, 0, 0)
        for run_no in range(1, 4):
            evaluations[KEY][f"{CAND}-run{run_no}"]["true_positives"] = [{"golden_comment": "finding-0"}]
        return evaluations

    def _rerun(self, *found_per_run):
        # The candidate's runs 4 to 6 of the lost case, judged in a separate label.
        return {KEY: {f"{CAND}-run{4 + i}": {"skipped": False, "tp": len(found), "fp": 0, "fn": 0,
                                               "true_positives": [{"golden_comment": g} for g in found]}
                      for i, found in enumerate(found_per_run)}}

    def test_lost_finding_asks_for_one_rerun(self):
        evaluations = self._lost_finding_1()
        lost = pass_rule.find_lost_findings(pass_rule.by_case(evaluations), ["test-case"], BASE, CAND)
        self.assertEqual(lost, [{"case": "test-case", "missing_findings": ["finding-1"]}])
        code, out = self._main(evaluations)
        self.assertEqual(code, 3, out)
        self.assertIn("RERUN", out)
        self.assertIn("BENCH_RERUN=", out)
        self.assertNotIn("\nPASS", out)
        # The row went nowhere, and the rerun reads its arms from the label's row.
        self.assertIn("The rerun reads both arms from", out)
        self.assertIn("results-row.json, so first score this label again with --json-out", out)

    def test_rerun_that_finds_it_passes(self):
        code, out = self._main(self._lost_finding_1(),
                               rerun=self._rerun(["finding-0"], ["finding-0", "finding-1"], ["finding-0"]))
        self.assertEqual(code, 0, out)
        self.assertIn("\nPASS", out)

    def test_rerun_that_still_misses_it_fails(self):
        code, out = self._main(self._lost_finding_1(),
                               rerun=self._rerun(["finding-0"], ["finding-0"], []))
        self.assertEqual(code, 1, out)
        self.assertIn("finding-1", out)
        self.assertIn("\nFAIL", out)

    def test_an_incomplete_rerun_is_incomplete(self):
        code, out = self._main(self._lost_finding_1(),
                               rerun=self._rerun(["finding-0", "finding-1"], ["finding-0"]))
        self.assertEqual(code, 2, out)
        self.assertIn("run6", out)

    def test_an_f1_fail_needs_no_rerun(self):
        evaluations = _make_evaluations(4, 0, 0, 1, 3, 3)
        code, out = self._main(evaluations)
        self.assertEqual(code, 1, out)
        self.assertNotIn("RERUN", out)

    def test_no_lost_findings_when_candidate_matches(self):
        evaluations = _make_evaluations(2, 0, 0, 2, 0, 0)
        self.assertEqual(pass_rule.find_lost_findings(pass_rule.by_case(evaluations), ["test-case"], BASE, CAND), [])

    def test_empty_evaluations_are_incomplete(self):
        code, out = self._main({})
        self.assertEqual(code, 2, out)
        self.assertIn("INCOMPLETE", out)

    def test_missing_case_is_incomplete(self):
        code, out = self._main(_make_evaluations(4, 1, 1, 4, 1, 1), ("test-case", "other-case"))
        self.assertEqual(code, 2, out)
        self.assertIn("other-case: no judge entry", out)

    def test_missing_baseline_run_is_incomplete(self):
        evaluations = _make_evaluations(4, 1, 1, 4, 1, 1)
        del evaluations[KEY][f"{BASE}-run2"]
        code, out = self._main(evaluations)
        self.assertEqual(code, 2, out)

    def test_skipped_candidate_run_is_incomplete(self):
        evaluations = _make_evaluations(4, 1, 1, 4, 1, 1)
        evaluations[KEY][f"{CAND}-run3"]["skipped"] = True
        code, out = self._main(evaluations)
        self.assertEqual(code, 2, out)


    def test_model_suffixed_candidate_id(self):
        cid = "gadfly-candidate-0123456789ab_anthropic_claude-sonnet-5-5_team"
        evaluations = _make_evaluations(4, 1, 1, 4, 1, 1)
        entry = evaluations[KEY]
        for run_no in range(1, 4):
            entry[f"{cid}-run{run_no}"] = entry.pop(f"{CAND}-run{run_no}")
        code, out = self._main(evaluations, candidate_id=cid)
        self.assertEqual(code, 0, out)
        self.assertIn("PASS", out)

    def test_baseline_id_names_another_baseline(self):
        evaluations = _make_evaluations(4, 1, 1, 4, 1, 1)
        entry = evaluations[KEY]
        for run_no in range(1, 4):
            entry[f"gadfly-baseline-other-run{run_no}"] = entry.pop(f"{BASE}-run{run_no}")
        code, out = self._main(evaluations, baseline_id="gadfly-baseline-other")
        self.assertEqual(code, 0, out)
        self.assertIn("Baseline (gadfly-baseline-other)", out)
        code, out = self._main(evaluations)
        self.assertEqual(code, 2, out)
        self.assertIn(f"no scored result for {BASE}-run1", out)


class TestCandidateId(unittest.TestCase):
    """bench/run.sh --print-candidate-id: the ID rules and the input checks."""

    def _run(self, **env):
        clean = {k: v for k, v in os.environ.items() if not k.startswith("BENCH_")}
        # The ID needs no bench copy, so a machine that has not fetched one can still ask for it.
        clean["XDG_DATA_HOME"] = str(self.no_copy)
        clean.update(env)
        return subprocess.run([str(BENCH / "run.sh"), "--print-candidate-id"], env=clean,
                              capture_output=True, text=True, check=False)

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.no_copy = Path(tmp.name)

    @classmethod
    def setUpClass(cls):
        sha = subprocess.run(["git", "-C", str(REPO), "rev-parse", "--short=12", "HEAD"],
                             capture_output=True, text=True, check=True).stdout.strip()
        cls.base = f"gadfly-candidate-{sha}"

    def assert_id(self, expected, **env):
        result = self._run(**env)
        self.assertEqual((result.returncode, result.stdout.strip()), (0, expected), result.stderr)

    def assert_refused(self, message, **env):
        result = self._run(**env)
        self.assertEqual((result.returncode, result.stdout), (2, ""))
        self.assertIn(message, result.stderr)

    def test_default_id_is_the_commit(self):
        self.assert_id(self.base)
        self.assert_id(self.base, BENCH_ARMS="candidate", BENCH_PROMPT="single")

    def test_model_adds_its_slug(self):
        self.assert_id(f"{self.base}_anthropic_claude-sonnet-5-5",
                       BENCH_ARMS="candidate", BENCH_MODEL="anthropic/claude-sonnet-5-5")

    def test_ids_do_not_collide(self):
        configs = [("openai/gpt-6.astra", "single"), ("openai/gpt-6-astra", "single"),
                   ("a/b", "team"), ("a/b-team", "single"), ("a-b/c", "single"), ("a/b-c", "single"),
                   ("", "team"), ("", "single")]
        ids = set()
        for model, prompt in configs:
            env = {"BENCH_ARMS": "candidate", "BENCH_PROMPT": prompt}
            if model:
                env["BENCH_MODEL"] = model
            result = self._run(**env)
            self.assertEqual(result.returncode, 0, result.stderr)
            ids.add(result.stdout.strip())
        self.assertEqual(len(ids), len(configs), ids)

    def test_team_prompt_adds_team_last(self):
        self.assert_id(f"{self.base}_team", BENCH_PROMPT="team")
        self.assert_id(f"{self.base}_anthropic_claude-opus-5-5_team", BENCH_ARMS="candidate",
                       BENCH_MODEL="anthropic/claude-opus-5-5", BENCH_PROMPT="team")

    def test_model_needs_candidate_only(self):
        self.assert_refused("BENCH_MODEL needs BENCH_ARMS=candidate",
                            BENCH_MODEL="anthropic/claude-sonnet-5-5")

    def test_bad_values_are_refused(self):
        self.assert_refused("BENCH_ARMS must be", BENCH_ARMS="judge")
        self.assert_refused("BENCH_PROMPT must be", BENCH_PROMPT="solo")
        self.assert_refused("BENCH_WORKERS must be", BENCH_WORKERS="0")
        for model in ("claude-sonnet-5-5", "Anthropic/claude", "anthropic/claude sonnet", "a/b/c"):
            self.assert_refused("BENCH_MODEL must be", BENCH_ARMS="candidate", BENCH_MODEL=model)
        for limit in ("0", "1.5", "80", "0.8x", "-0.5"):
            self.assert_refused("BENCH_QUOTA_STOP must be", BENCH_QUOTA_STOP=limit)

    def test_a_rerun_is_checked(self):
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(__import__("shutil").rmtree, tmp)
        (tmp / "one.txt").write_text("cal-com-10600\n")
        self.assert_refused("BENCH_RERUN needs BENCH_ARMS=candidate",
                            BENCH_RERUN="gadfly-bench-20260101-000000", BENCH_CASES=str(tmp / "one.txt"))
        self.assert_refused("BENCH_RERUN needs BENCH_CASES",
                            BENCH_RERUN="gadfly-bench-20260101-000000", BENCH_ARMS="candidate")
        self.assert_refused("BENCH_RERUN must be",
                            BENCH_RERUN="../x", BENCH_ARMS="candidate", BENCH_CASES=str(tmp / "one.txt"))

    def test_a_baseline_build_is_checked(self):
        self.assert_refused("BENCH_MODEL needs BENCH_ARMS=candidate",
                            BENCH_ARMS="baseline", BENCH_MODEL="anthropic/claude-sonnet-5-5")
        self.assert_refused("BENCH_PROMPT=team needs BENCH_ARMS=both or candidate",
                            BENCH_ARMS="baseline", BENCH_PROMPT="team")
        self.assert_refused("BENCH_BASELINE_ID needs BENCH_ARMS=baseline",
                            BENCH_BASELINE_ID=BASE)
        self.assert_refused("BENCH_BASELINE_ID 'gadfly-baseline-missing' names no entry",
                            BENCH_ARMS="baseline", BENCH_BASELINE_ID="gadfly-baseline-missing")
        result = subprocess.run([str(BENCH / "run.sh"), "--judge", "--print-candidate-id"],
                                env={**{k: v for k, v in os.environ.items() if not k.startswith("BENCH_")},
                                     "BENCH_ARMS": "baseline"}, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertIn("BENCH_ARMS=baseline does not judge", result.stderr)

    def test_case_subsets_are_checked(self):
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(__import__("shutil").rmtree, tmp)
        (tmp / "empty.txt").write_text("\n")
        (tmp / "unknown.txt").write_text("cal-com-10600\nnot-a-case\n")
        self.assert_refused("BENCH_CASES names no file", BENCH_CASES=str(tmp / "absent.txt"))
        self.assert_refused("BENCH_CASES lists no case", BENCH_CASES=str(tmp / "empty.txt"))
        self.assert_refused("not in bench/cases.txt: not-a-case", BENCH_CASES=str(tmp / "unknown.txt"))


STUB_RUN_VARIANCE = """
import json, os, signal, subprocess, sys, time
from pathlib import Path


def completed_run(subject_id, case_id, arm, run_no, root=None):
    return (root / subject_id / case_id / arm / f"run-{run_no}.md").is_file() or None


if __name__ == "__main__":
    args = sys.argv[1:]
    def opt(name):
        return args[args.index(name) + 1]
    cases = [args[i + 1] for i, a in enumerate(args) if a == "--case"]
    subject = opt("--subject")
    bench = Path(__file__).resolve().parents[2]
    registry = json.loads(Path(opt("--subjects")).read_text())
    entry = next(s for s in registry["subjects"] if s["id"] == subject)
    prompt = entry["prompt"]
    manifest = {c["id"] for c in json.loads((bench / opt("--manifest")).read_text())["cases"]}
    cases = [c for c in cases if c in manifest]
    with open(bench / "calls.jsonl", "a") as log:
        log.write(json.dumps({"subject": subject, "runs": opt("--runs"), "prompt": prompt,
                              "manifest": opt("--manifest"), "cases": cases,
                              "model": os.environ.get("BENCH_MODEL"),
                              "config": os.environ.get("CLAUDE_CONFIG_DIR"),
                              "launcher": os.environ.get("BENCH_LAUNCHER"),
                              "runs_store": os.environ.get("GADFLY_BENCH_RUNS"),
                              "judge_key_seen": "JUDGE_ANTHROPIC_API_KEY" in os.environ,
                              "registry_keys": sorted(registry), "entry_keys": sorted(entry),
                              "image": os.environ.get("BENCH_IMAGE"),
                              "plugin_root": os.environ.get("BENCH_PLUGIN_ROOT"),
                              "gadfly_bin": os.environ.get("BENCH_GADFLY_BIN")}) + "\\n")
    if os.environ.get("STUB_LOCK_PROBE"):
        # A fresh open file takes its own lock, so it conflicts with the gate's shared one.
        import fcntl
        with open(os.environ["STUB_LOCK_FILE"], "a") as lock:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                state = "free"
            except BlockingIOError:
                state = "held"
        open(os.environ["STUB_LOCK_PROBE"], "a").write(state + "\\n")
    if os.environ.get("STUB_HANG") and opt("--runs") in ("3", "6"):
        # Stand in for a sweep that reaches the weekly limit. The launcher records the signal that stops it.
        if os.environ.get("STUB_FREEZE_PARENT"):
            os.kill(os.getppid(), signal.SIGSTOP)
        store = Path(os.environ["GADFLY_BENCH_RUNS"])
        store.mkdir(parents=True, exist_ok=True)
        window = {"utilization": 0.9, "resetsAt": time.time() + 86400}
        (store / "live.events.jsonl").write_text(json.dumps(
            {"type": "rate_limit_event", "rate_limit_info": {"unifiedWindows": {"seven_day": window}}}) + "\\n")
        signals = bench / "launcher-signals"
        launcher = subprocess.Popen([sys.executable, "-c",
            "import signal, sys, time\\n"
            "signal.signal(signal.SIGTERM, lambda *_: (open(sys.argv[1], 'a').write('TERM\\\\n'), sys.exit(143)))\\n"
            "time.sleep(120)\\n", str(signals)])
        launcher.wait()
        sys.exit(1)
    for case in cases:
        out = bench / "evals/.workspace/variance" / subject / case / "delegated"
        out.mkdir(parents=True, exist_ok=True)
        (out / "run-1.md").write_text(os.environ.get("STUB_COVERAGE", "flavor: default") + "\\n")
"""


# A stand-in for go. It records how it was called, and writes a file where the build would write gadfly.
STUB_GO = """#!/usr/bin/env python3
import json, os, sys
with open(os.environ["STUB_GO_LOG"], "a") as log:
    log.write(json.dumps({"argv": sys.argv[1:], "cwd": os.getcwd(), "cgo": os.environ.get("CGO_ENABLED"),
                          "goos": os.environ.get("GOOS"), "goarch": os.environ.get("GOARCH")}) + "\\n")
if os.environ.get("STUB_GO_FAIL"):
    sys.exit(1)
out = sys.argv[sys.argv.index("-o") + 1]
open(out, "w").write("#!/bin/sh\\n")
os.chmod(out, 0o755)
"""

# A stand-in for skill_call.py. It records how it was called, and can refuse every proof, or the proof of the guide.
STUB_SKILL_CALL = """
import json, os, sys
with open(os.environ["STUB_SKILL_LOG"], "a") as log:
    log.write(json.dumps(sys.argv[1:]) + "\\n")
if os.environ.get("STUB_SKILL_FAIL"):
    sys.exit(1)
sys.exit(1 if "--guide-line" in sys.argv and os.environ.get("STUB_GUIDE_FAIL") else 0)
"""

# A stand-in for crb_judge.py that records how run.sh called it.
STUB_JUDGE = """
import json, os, sys
from pathlib import Path
bench = Path(__file__).resolve().parents[2]
with open(bench / "judge.jsonl", "a") as log:
    log.write(json.dumps({"argv": sys.argv[1:], "launcher": os.environ.get("BENCH_LAUNCHER"),
                          "config": os.environ.get("CLAUDE_CONFIG_DIR"), "image": os.environ.get("BENCH_IMAGE"),
                          "judge_key_seen": "JUDGE_ANTHROPIC_API_KEY" in os.environ}) + "\\n")
"""


BASELINE_AGENTS = {"reviewer": "# reviewer\n", "verifier": "# verifier\n", "codebase-reviewer": "# codebase\n"}


class TestArmSelection(unittest.TestCase):
    """bench/run.sh end to end against a stub run_variance.py: which arms run, and with what."""

    shell = None

    def _run(self, seed_settings=None, expect_ok=True, rerun_label=None, args=(), subjects=None, guides=False,
             logged_out=(), prepared=True, agents=None, release_tag=True, first_arms=None,
             first_verdict="RERUN", first_runs_from=None, background=False, **env):
        self.base_id = None
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(__import__("shutil").rmtree, tmp)
        self.tmp = tmp
        for cfg in ("base-cfg", "cand-cfg", "judge-cfg"):
            (tmp / cfg).mkdir()
            if cfg not in logged_out:
                (tmp / cfg / ".credentials.json").write_text("{}")
        agents_repo = tmp / "agents-repo"
        (agents_repo / "agents").mkdir(parents=True)
        for name, text in (BASELINE_AGENTS if agents is None else agents).items():
            (agents_repo / "agents" / f"{name}.md").write_text(text)
        agit = ["git", "-C", str(agents_repo), "-c", "user.name=t", "-c", "user.email=t@t",
                "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(agents_repo)], check=True)
        subprocess.run(agit + ["add", "-A"], check=True)
        subprocess.run(agit + ["commit", "-q", "-m", "agents"], check=True)
        agents_rev = subprocess.run(agit + ["rev-parse", "HEAD"], check=True,
                                    capture_output=True, text=True).stdout.strip()
        if seed_settings is not None:
            (tmp / "cand-cfg" / "settings.json").write_text(json.dumps(seed_settings))
        repo = tmp / "gadfly"
        __import__("shutil").copytree(BENCH, repo / "bench", ignore=lambda *_: ["__pycache__"])
        (repo / "bench" / "empty-subject" / ".keep").write_text("")
        # bench/disk.py imports quota.py, so the bytecode cache needs the real ignore rules.
        __import__("shutil").copy(REPO / ".gitignore", repo / ".gitignore")
        # The pointer reads the manifest, the release tag and bench/passes.txt, matched as the release gate does.
        __import__("shutil").copy(REPO / resolver.MANIFEST, repo / resolver.MANIFEST)
        (repo / "scripts").mkdir()
        __import__("shutil").copy(REPO / "scripts" / "release_gate.py", repo / "scripts" / "release_gate.py")
        registry = json.loads((repo / "bench" / "subjects.json").read_text())
        # The fixtures test the benched baseline, so they point at it even when the registry pins another.
        registry["baseline"] = resolver.LATEST
        # The pinned rev is absent from this one-commit copy, so it points at HEAD instead.
        for entry in registry["subjects"]:
            if entry.get("kind") == "plugin-at-rev":
                entry["rev"] = "HEAD"
        if subjects is not None:
            subjects(registry)
        (repo / "bench" / "subjects.json").write_text(json.dumps(registry))
        if guides:
            # A plugin whose skills are stubs keeps their guides here, and the bench gives such an arm a gadfly.
            (repo / "skill-guides").mkdir()
            (repo / "skill-guides" / "gadfly-review-local.md").write_text("# a guide\n")
        (repo / "bench" / "skill_call.py").write_text(STUB_SKILL_CALL)
        (repo / "bench" / "export.py").write_text(
            "import json, os, sys\n"
            "open(os.environ['STUB_EXPORT_LOG'], 'w').write(json.dumps(sys.argv[1:]))\n")
        git = ["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(repo)], check=True)
        subprocess.run(git + ["add", "-A"], check=True)
        subprocess.run(git + ["commit", "-q", "-m", "x"], check=True)
        self.benched = subprocess.run(git + ["rev-parse", "HEAD"], capture_output=True, text=True,
                                      check=True).stdout.strip()
        if release_tag:
            # The first commit was benchmarked, and the release commit after it records that pass.
            with open(repo / "bench" / "passes.txt", "a") as f:
                f.write(f"{self.benched} 2026-01-01 gadfly-bench-20260101-000000 PASS fixture\n")
            subprocess.run(git + ["commit", "-q", "-am", "release"], check=True)
            subprocess.run(git + ["-c", "tag.gpgSign=false", "tag", RELEASE_TAG], check=True)
            self.base_id = resolver.pointer(registry, repo)
        bench = tmp / "bench"
        (bench / "evals" / "harness").mkdir(parents=True)
        (bench / "evals" / "corpus").mkdir()
        (bench / "evals" / "harness" / "run_variance.py").write_text(STUB_RUN_VARIANCE)
        (bench / "evals" / "harness" / "crb_judge.py").write_text(STUB_JUDGE)
        (bench / "evals" / "harness" / "crb_score.py").write_text("")
        cases = [c for c in (BENCH / "cases.txt").read_text().split() if c]
        large = [c for c in cases if c.endswith("-pad") or "greptile" in c]
        (bench / "evals" / "corpus" / "crb-pilot.json").write_text(
            json.dumps({"cases": [{"id": c} for c in cases if c not in large]}))
        (bench / "evals" / "corpus" / "crb-large.json").write_text(
            json.dumps({"cases": [{"id": c} for c in large]}))
        if prepared:
            (bench / "evals" / ".workspace" / "crb" / ".git").mkdir(parents=True)
            for c in cases:
                (bench / "evals" / "corpus" / "checkouts" / c / ".git").mkdir(parents=True)
        self.bench = bench
        if rerun_label:
            first = bench / "evals" / ".workspace" / "crb-run" / rerun_label / "results"
            first.mkdir(parents=True)
            # The first label covered two cases, so the rerun scores those two. Its row judged RERUN_BASE
            # against the candidate at this commit, unless first_arms names other arms, where CANDIDATE
            # stands for that candidate, or is False for no row.
            head = subprocess.run(git + ["rev-parse", "--short=12", "HEAD"], capture_output=True, text=True,
                                  check=True).stdout.strip()
            (first / "benchmark_data.json").write_text(json.dumps(
                {"https://example.com/pr/1#cal-com-10600": {}, "https://example.com/pr/2#keycloak-33832-pad": {}}))
            if first_runs_from is not None:
                (first / "runs-from.txt").write_text(first_runs_from + "\n")
            if first_arms is not False:
                base, cand = [f"gadfly-candidate-{head}" if arm == "CANDIDATE" else arm
                              for arm in (first_arms or (RERUN_BASE, "CANDIDATE"))]
                (first.parent / "results-row.json").write_text(json.dumps(
                    {"verdict": first_verdict,
                     "arms": {"baseline": {"subject": base}, "candidate": {"subject": cand}}}))
        (tmp / "go").write_text(STUB_GO)
        (tmp / "go").chmod(0o755)
        # A run store or launcher exported in the shell would take the stand-in runs.
        clean = {k: v for k, v in os.environ.items() if not k.startswith(("BENCH_", "GADFLY_BENCH_"))}
        clean.update({"BENCH_DIR": str(bench), "BENCH_HOST": "1", "XDG_STATE_HOME": str(tmp / "state"),
                      "BENCH_GO": str(tmp / "go"), "STUB_GO_LOG": str(tmp / "go.jsonl"),
                      "BASELINE_CONFIG_DIR": str(tmp / "base-cfg"),
                      "CANDIDATE_CONFIG_DIR": str(tmp / "cand-cfg"),
                      "JUDGE_CONFIG_DIR": str(tmp / "judge-cfg"),
                      "BASELINE_AGENTS_REPO": str(agents_repo), "BASELINE_AGENTS_REV": agents_rev,
                      "STUB_EXPORT_LOG": str(tmp / "export.json"),
                      "STUB_SKILL_LOG": str(tmp / "skill.jsonl")}, **env)
        command = [str(repo / "bench" / "run.sh"), *args]
        if self.shell:
            command.insert(0, self.shell)
            # A nested call through the shebang would find this bash too, so no step leaves 3.2.
            (tmp / "bin").mkdir()
            (tmp / "bin" / "bash").symlink_to(self.shell)
            clean["PATH"] = f"{tmp / 'bin'}:{clean['PATH']}"
        if background:
            # Its own process group, so the cleanup reaches every process the run left behind.
            with open(tmp / "stderr.txt", "w") as err:
                run = subprocess.Popen(command, env=clean, stdout=subprocess.DEVNULL, stderr=err,
                                       start_new_session=True)
            self.addCleanup(self.kill_group, run)
            return run
        result = subprocess.run(command, env=clean,
                                capture_output=True, text=True, check=False, timeout=120)
        self.result = result
        if expect_ok:
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("STOPPED BEFORE THE JUDGE", result.stderr)
        log = bench / "calls.jsonl"
        calls = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
        base = self.base_id
        role = lambda subject: "baseline" if subject in (base, f"{base}-dryrun") else "candidate"
        return [(role(c["subject"]), c["runs"]) for c in calls], calls

    def test_each_folder_gets_its_settings_whole(self):
        self._run(seed_settings={
            "extraKnownMarketplaces": {"gadfly-bench": {"source": {"source": "directory", "path": "/old"}},
                                       "other": {"source": {"source": "github", "repo": "o/r"}}},
            "enabledPlugins": {"gadfly@gadfly-bench": True, "x@other": True},
            "permissions": {"additionalDirectories": ["/old"]},
        })
        settings = json.loads((self.tmp / "cand-cfg" / "settings.json").read_text())
        gadfly = str(self.tmp / "gadfly")
        self.assertEqual(settings["extraKnownMarketplaces"],
                         {"gadfly": {"source": {"source": "directory", "path": gadfly}}})
        self.assertEqual(settings["enabledPlugins"], {"gadfly@gadfly": True})
        self.assertEqual(settings["permissions"]["additionalDirectories"], [gadfly])
        self.assertEqual(json.loads((self.tmp / "judge-cfg" / "settings.json").read_text()), {})
        base = json.loads((self.tmp / "base-cfg" / "settings.json").read_text())
        dirs = base.get("permissions", {}).get("additionalDirectories", [])
        if BASE_KIND == "skill-folder":
            self.assertEqual(base, {})
        else:
            self.assertEqual(len(dirs), 1)
            self.assertEqual(Path(dirs[0]).parent, self.tmp / "state" / "gadfly-bench" / "rev-src")

    def test_a_baseline_at_a_rev_loads_from_its_export(self):
        def at_rev(registry):
            base = next(s for s in registry["subjects"] if s["id"] == registry["baseline"])
            registry["subjects"].append({**base, "id": "gadfly-baseline-at-head", "kind": "plugin-at-rev", "rev": "HEAD",
                                         "dry_run": {"skill": "gadfly:gadfly-review-local", "overlay_check": 1}})
            registry["baseline"] = "gadfly-baseline-at-head"
        self._run(subjects=at_rev)
        sha = subprocess.run(["git", "-C", str(self.tmp / "gadfly"), "rev-parse", "HEAD"],
                             capture_output=True, text=True, check=True).stdout.strip()
        root = self.tmp / "state" / "gadfly-bench" / "rev-src" / sha[:12]
        self.assertTrue((root / "bench" / "run.sh").is_file())
        settings = json.loads((self.tmp / "base-cfg" / "settings.json").read_text())
        self.assertEqual(settings["permissions"]["additionalDirectories"], [str(root)])
        log = [json.loads(line) for line in (self.tmp / "skill.jsonl").read_text().splitlines()]
        self.assertEqual(log[0][log[0].index("--plugin-root") + 1], str(root))

    def test_a_candidate_at_a_rev_loads_from_its_export(self):
        _, calls = self._run(BENCH_ARMS="candidate", BENCH_CANDIDATE_REV="HEAD")
        sha = subprocess.run(["git", "-C", str(self.tmp / "gadfly"), "rev-parse", "HEAD"],
                             capture_output=True, text=True, check=True).stdout.strip()
        root = str(self.tmp / "state" / "gadfly-bench" / "rev-src" / sha[:12])
        self.assertEqual({(c["subject"], c["plugin_root"]) for c in calls}, {(f"gadfly-candidate-{sha[:12]}", root)})
        settings = json.loads((self.tmp / "cand-cfg" / "settings.json").read_text())
        self.assertEqual(settings["permissions"]["additionalDirectories"], [root])
        self.assertIn(f"--gadfly-commit {sha}", self.result.stderr)
        log = [json.loads(line) for line in (self.tmp / "skill.jsonl").read_text().splitlines()]
        self.assertEqual([call[call.index("--plugin-root") + 1] for call in log], [root])

    def test_a_candidate_rev_that_names_no_commit_is_refused(self):
        for env in ({"BENCH_CANDIDATE_REV": "no-such-rev"},
                    {"BENCH_CANDIDATE_REV": "HEAD", "BENCH_ARMS": "baseline"}):
            with self.subTest(env=env):
                arms, _ = self._run(expect_ok=False, **env)
                self.assertEqual(self.result.returncode, 2, self.result.stderr)
                self.assertIn("BENCH_CANDIDATE_REV", self.result.stderr)
                self.assertEqual(arms, [])

    def test_the_dry_run_needs_the_flavor_or_the_overlay_named_in_any_form(self):
        for coverage in ("flavor: default", "The overlay is not resolved."):
            self._run(args=("--dry-run",), expect_ok=False, BENCH_ARMS="candidate", STUB_COVERAGE=coverage)
            self.assertEqual(self.result.returncode, 0, self.result.stderr)
        self._run(args=("--dry-run",), expect_ok=False, BENCH_ARMS="candidate", STUB_COVERAGE="No gaps.")
        self.assertEqual(self.result.returncode, 1, self.result.stderr)
        self.assertIn("names no flavor and no overlay", self.result.stderr)

    def test_a_review_run_needs_an_image_or_an_explicit_host_run(self):
        arms, _ = self._run(expect_ok=False, BENCH_HOST="")
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("BENCH_HOST=1", self.result.stderr)
        self.assertEqual(arms, [])

    def test_an_unprepared_copy_stops_before_any_review(self):
        arms, _ = self._run(expect_ok=False, prepared=False)
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("mise run bench:prepare", self.result.stderr)
        self.assertIn("the CRB clone", self.result.stderr)
        self.assertEqual(arms, [])

    def scratch_state(self):
        state = Path(tempfile.mkdtemp())
        self.addCleanup(__import__("shutil").rmtree, state)
        (state / "gadfly-bench").mkdir()
        return state, state / "gadfly-bench" / "bench.lock"

    def test_a_gate_holds_the_lock_through_its_runs(self):
        state, lock = self.scratch_state()
        probe = state / "probe.txt"
        self._run(XDG_STATE_HOME=str(state), STUB_LOCK_PROBE=str(probe), STUB_LOCK_FILE=str(lock))
        self.assertEqual(set(probe.read_text().split()), {"held"})

    def test_a_gate_runs_beside_another_gate(self):
        import fcntl
        state, lock = self.scratch_state()
        with open(lock, "a") as f:
            fcntl.flock(f, fcntl.LOCK_SH)
            self._run(XDG_STATE_HOME=str(state))

    def test_a_gate_refuses_while_the_cleanup_holds_the_lock(self):
        import fcntl
        state, lock = self.scratch_state()
        with open(lock, "a") as f:
            fcntl.flock(f, fcntl.LOCK_EX)
            arms, _ = self._run(expect_ok=False, XDG_STATE_HOME=str(state))
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("bench:clean", self.result.stderr)
        self.assertEqual(arms, [])

    def test_a_full_disk_stops_before_the_dry_run(self):
        arms, _ = self._run(expect_ok=False, BENCH_MIN_FREE_GB="999999999")
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("needs 999999999.0 GB", self.result.stderr)
        self.assertIn("mise run bench:clean", self.result.stderr)
        self.assertEqual(arms, [])

    def test_the_free_space_check_reports_its_estimate(self):
        self._run()
        self.assertRegex(self.result.stderr, r"Disk: \d+ sandboxes")

    def test_a_dry_run_makes_no_free_space_check(self):
        self._run(args=("--dry-run",), expect_ok=False, BENCH_MIN_FREE_GB="999999999")
        self.assertEqual(self.result.returncode, 0, self.result.stderr)
        self.assertNotIn("Disk:", self.result.stderr)

    def test_a_threshold_that_is_no_number_is_refused(self):
        arms, _ = self._run(expect_ok=False, BENCH_MIN_FREE_GB="lots")
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("BENCH_MIN_FREE_GB", self.result.stderr)
        self.assertEqual(arms, [])

    def test_a_cases_file_without_a_final_newline_keeps_its_last_case(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        cases = Path(tmp.name) / "two.txt"
        cases.write_text("cal-com-10600\ngrafana-79265")
        _, calls = self._run(BENCH_ARMS="candidate", BENCH_CASES=str(cases))
        self.assertEqual(sorted({c for call in calls for c in call["cases"]}), ["cal-com-10600", "grafana-79265"])

    def test_each_arm_names_its_plugin_folder_to_the_launcher(self):
        _, calls = self._run()
        sha = subprocess.run(["git", "-C", str(self.tmp / "gadfly"), "rev-parse", "HEAD"],
                             capture_output=True, text=True, check=True).stdout.strip()
        expected_base = ("" if BASE_KIND == "skill-folder"
                         else str(self.tmp / "state" / "gadfly-bench" / "rev-src" / self.benched[:12]))
        roots = {("baseline" if c["subject"].startswith(self.base_id) else "candidate", c["plugin_root"])
                 for c in calls}
        self.assertEqual(roots, {("baseline", expected_base), ("candidate", str(self.tmp / "gadfly"))})

    def test_a_folder_with_no_login_stops_the_run(self):
        for cfg in ("cand-cfg", "judge-cfg"):
            with self.subTest(cfg=cfg):
                arms, _ = self._run(expect_ok=False, logged_out=(cfg,))
                self.assertEqual(self.result.returncode, 2, self.result.stderr)
                self.assertIn(f"{self.tmp / cfg} has no login", self.result.stderr)
                self.assertEqual(arms, [])

    def test_the_judge_folder_may_not_be_the_primary_folder(self):
        home = Path(tempfile.mkdtemp())
        self.addCleanup(__import__("shutil").rmtree, home)
        (home / ".claude").mkdir()
        arms, _ = self._run(expect_ok=False, HOME=str(home), JUDGE_CONFIG_DIR=str(home / ".claude"))
        self.assertEqual(self.result.returncode, 1, self.result.stderr)
        self.assertIn("primary Claude config folder", self.result.stderr)
        self.assertEqual(arms, [])

    def gadfly_sha(self):
        return subprocess.run(["git", "-C", str(self.tmp / "gadfly"), "rev-parse", "--short=12", "HEAD"],
                              capture_output=True, text=True, check=True).stdout.strip()

    def builds(self):
        log = self.tmp / "go.jsonl"
        return [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []

    def skill_calls(self):
        log = self.tmp / "skill.jsonl"
        return [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []

    def test_an_arm_with_an_older_plugin_gets_no_gadfly(self):
        # The copy's plugin has no skill-guides folder, as a release before the stubs has none.
        _, calls = self._run()
        self.assertEqual(self.builds(), [])
        self.assertTrue(calls)
        for call in calls:
            self.assertFalse(call["gadfly_bin"], call)
        for call in self.skill_calls():
            self.assertNotIn("--guide-line", call)

    def test_each_arm_with_stubs_gets_the_gadfly_of_its_own_plugin_folder(self):
        _, calls = self._run(guides=True)
        head, benched = self.gadfly_sha(), self.benched[:12]
        state = self.tmp / "state" / "gadfly-bench"
        # The candidate's is built from the checkout, and the baseline's from the export of the commit that was
        # benchmarked. Each gadfly is named for the commit of its own plugin folder.
        sha_of = {str((self.tmp / "gadfly").resolve()): head, str((state / "rev-src" / benched).resolve()): benched}
        builds = self.builds()
        # The full run starts with a dry run, which is this script again, so each arm is built more than once.
        self.assertTrue(builds)
        roots = set()
        for build in builds:
            root = build.pop("cwd")
            self.assertIn(root, sha_of)
            roots.add(root)
            sha = sha_of[root]
            self.assertEqual(build, {
                "argv": ["build", "-buildvcs=false", "-ldflags",
                         f"-X github.com/secondshift-labs/gadfly/internal/cli.version=bench-{sha}",
                         "-o", str(state / "bin" / f"bench-{sha}" / "gadfly"), "./cmd/gadfly"],
                "cgo": "0", "goos": None, "goarch": None})
        self.assertEqual(roots, set(sha_of))
        for sha in (head, benched):
            self.assertTrue((state / "bin" / f"bench-{sha}" / "gadfly").is_file())
        # The launcher gets the folder of the arm's own gadfly for every review.
        self.assertTrue(calls)
        for call in calls:
            sha = benched if call["subject"].startswith(self.base_id) else head
            self.assertEqual(call["gadfly_bin"], str(state / "bin" / f"bench-{sha}"), call)
        # A headless run denies what needs approval, so the command that loads the guide is allowed.
        allow = json.loads((self.tmp / "cand-cfg" / "settings.json").read_text())["permissions"]["allow"]
        self.assertIn("Bash(gadfly skills get gadfly-review-local)", allow)
        self.assertIn(f"Bash(python3 {self.tmp / 'gadfly'}/core/scripts/route.py:*)", allow)
        # So is the command that the skill's first step asks for the flavor with.
        self.assertIn("Bash(gadfly method resolve:*)", allow)

    def test_the_dry_run_asks_each_arm_for_the_guide_of_its_own_gadfly(self):
        self._run(guides=True)
        asked = [c[c.index("--guide-line") + 1] for c in self.skill_calls() if "--guide-line" in c]
        # One question for each arm of the dry run: the baseline's gadfly is of the commit that was benchmarked,
        # and the candidate's is of the checkout.
        line = "<!-- end of the guide gadfly-review-local, from gadfly bench-%s -->"
        self.assertEqual(asked, [line % self.benched[:12], line % self.gadfly_sha()])

    def test_an_arm_that_read_another_guide_fails_the_dry_run(self):
        arms, _ = self._run(expect_ok=False, guides=True, args=("--dry-run",), BENCH_ARMS="candidate",
                            STUB_GUIDE_FAIL="1")
        self.assertEqual(self.result.returncode, 1, self.result.stderr)
        self.assertIn("did not read its guide from the gadfly that this run built", self.result.stderr)
        # The run is set aside, so that no later run takes it for a run of this commit's skill.
        stored = sorted(p.name.split(".rejected-")[0] + (" (set aside)" if ".rejected-" in p.name else "")
                        for p in (self.bench / "evals" / ".workspace" / "variance").glob("*/*/delegated/*"))
        self.assertEqual(stored, ["run-1.md (set aside)"])
        self.assertIn("was set aside", self.result.stderr)

    def test_a_gadfly_that_does_not_build_starts_no_review(self):
        _, calls = self._run(expect_ok=False, guides=True, STUB_GO_FAIL="1")
        self.assertEqual(self.result.returncode, 1, self.result.stderr)
        self.assertIn("could not build gadfly", self.result.stderr)
        self.assertEqual(calls, [])

    @NEEDS_THE_IMAGE_USER
    def test_a_run_in_an_image_builds_gadfly_for_the_images_linux(self):
        _, calls = self._run(guides=True, BENCH_ARMS="candidate", BENCH_IMAGE="gadfly-bench:test",
                             GADFLY_BENCH_DOCKER=self.fake_docker())
        bin_dir = self.tmp / "state" / "gadfly-bench" / "bin" / f"bench-{self.gadfly_sha()}-linux-arm64"
        builds = self.builds()
        self.assertTrue(builds)
        for build in builds:
            self.assertEqual((build["goos"], build["goarch"], build["argv"][-2]),
                             ("linux", "arm64", str(bin_dir / "gadfly")), build)
        self.assertTrue(calls)
        for call in calls:
            self.assertEqual(call["gadfly_bin"], str(bin_dir), call)

    def test_a_plugin_of_a_release_before_flavors_names_its_overlay(self):
        # Such a baseline writes "overlay:" where the skill of today writes "flavor:", and both pass the dry run.
        self._run(STUB_COVERAGE="overlay: none")

    def test_both_arms_run_by_default(self):
        arms, _ = self._run()
        self.assertEqual(arms, [("baseline", "1"), ("candidate", "1")]
                         + [("baseline", "3")] * 2 + [("candidate", "3")] * 2)

    @staticmethod
    def skill_folder_baseline(registry):
        registry["baseline"] = next(s["id"] for s in registry["subjects"] if s.get("kind") == "skill-folder")

    def test_baseline_agents_are_copied_into_the_baseline_config(self):
        self._run(subjects=self.skill_folder_baseline)
        for name, text in BASELINE_AGENTS.items():
            self.assertEqual((self.tmp / "base-cfg" / "agents" / f"{name}.md").read_text(), text)

    def test_a_missing_baseline_agents_repo_stops_the_run(self):
        arms, _ = self._run(expect_ok=False, subjects=self.skill_folder_baseline,
                            BASELINE_AGENTS_REPO="/nonexistent/agents-repo")
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("cannot read", self.result.stderr)
        self.assertIn("BASELINE_AGENTS_REPO", self.result.stderr)
        self.assertEqual(arms, [])

    def test_an_empty_baseline_agent_stops_the_run(self):
        arms, _ = self._run(expect_ok=False, subjects=self.skill_folder_baseline,
                            agents={**BASELINE_AGENTS, "verifier": ""})
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("agents/verifier.md", self.result.stderr)
        self.assertEqual(arms, [])
        self.assertFalse((self.tmp / "base-cfg" / "agents" / "verifier.md").exists())

    def test_a_candidate_only_run_needs_no_baseline_agents(self):
        self._run(subjects=self.skill_folder_baseline, BENCH_ARMS="candidate",
                  BASELINE_AGENTS_REPO="/nonexistent/agents-repo")
        self.assertFalse((self.tmp / "base-cfg" / "agents").exists())

    def skill_checks(self):
        log = self.tmp / "skill.jsonl"
        lines = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
        return [argv[argv.index("--skill") + 1] for argv in lines]

    def test_the_baseline_arm_comes_from_the_pointer(self):
        def point_elsewhere(registry):
            base = next(s for s in registry["subjects"] if s["id"] == registry["baseline"])
            registry["subjects"].append({**base, "id": "gadfly-baseline-other",
                                         "dry_run": {"skill": "other-skill", "overlay_check": 0}})
            registry["baseline"] = "gadfly-baseline-other"
        _, calls = self._run(subjects=point_elsewhere)
        # The dry run goes to the scratch subject, so it never rewrites a stored baseline run.
        self.assertEqual([c["subject"] for c in calls if "baseline" in c["subject"]],
                         ["gadfly-baseline-other-dryrun"] + ["gadfly-baseline-other"] * 2)
        self.assertEqual(self.skill_checks(), ["other-skill", "gadfly:gadfly-review-local"])

    def test_the_harness_sees_no_registry_fields(self):
        _, calls = self._run()
        for call in calls:
            self.assertEqual(call["registry_keys"], ["subjects"], call)
            self.assertFalse({"kind", "rev", "dry_run"} & set(call["entry_keys"]), call)

    def test_a_bad_registry_is_refused(self):
        def no_entry(registry):
            registry["baseline"] = "gadfly-baseline-missing"

        def no_rev(registry):
            # The release template gets its rev from the manifest, so an entry written out loses it.
            base = next(s for s in registry["subjects"] if s["id"] == registry["baseline"])
            registry["subjects"].append({k: v for k, v in base.items() if k != "rev"}
                                        | {"id": "gadfly-baseline-norev", "kind": "plugin-at-rev"})
            registry["baseline"] = "gadfly-baseline-norev"

        def bad_kind(registry):
            next(s for s in registry["subjects"] if s["id"] == registry["baseline"])["kind"] = "zip"

        for mutate, message in ((no_entry, "baseline 'gadfly-baseline-missing' names no entry"),
                                (no_rev, "needs a rev"), (bad_kind, "kind")):
            with self.subTest(message=message):
                self._run(expect_ok=False, subjects=mutate)
                self.assertEqual(self.result.returncode, 2, self.result.stderr)
                self.assertIn(message, self.result.stderr)
                self.assertFalse((self.bench / "calls.jsonl").exists())

    def test_a_baseline_build_runs_only_the_baseline_and_prints_the_comparison(self):
        def two_baselines(registry):
            base = next(s for s in registry["subjects"] if s["id"] == registry["baseline"])
            registry["subjects"].append({**base, "id": "gadfly-baseline-new"})
        arms, calls = self._run(expect_ok=False, subjects=two_baselines, BENCH_ARMS="baseline",
                                BENCH_BASELINE_ID="gadfly-baseline-new")
        err = self.result.stderr
        self.assertEqual(self.result.returncode, 0, err)
        self.assertEqual([(c["subject"], c["runs"]) for c in calls],
                         [("gadfly-baseline-new-dryrun", "1")] + [("gadfly-baseline-new", "3")] * 2)
        for call in calls:
            self.assertTrue(call["config"].endswith("base-cfg"), call)
        self.assertIn("BASELINE BUILT", err)
        self.assertIn(f"--baseline-id {self.base_id} --candidate-id gadfly-baseline-new", err)
        self.assertIn("crb_judge.py", err)
        self.assertIn("pass_rule.py", err)
        self.assertFalse((self.tmp / "export.json").exists())
        self.assertFalse((self.tmp / "cand-cfg" / "settings.json").exists())
        self.assertEqual(self.skill_checks(), [BASE_SKILL])

    def test_the_benched_baseline_loads_from_its_pass_commit(self):
        _, calls = self._run()
        self.assertEqual(self.base_id, f"gadfly-baseline-{self.benched[:12]}")
        root = str(self.tmp / "state" / "gadfly-bench" / "rev-src" / self.benched[:12])
        self.assertEqual({(c["subject"], c["plugin_root"]) for c in calls if c["subject"].startswith(self.base_id)},
                         {(f"{self.base_id}-dryrun", root), (self.base_id, root)})
        self.assertIn(f"run.sh: the baseline is {self.base_id}, the PASS line for {self.benched[:12]} "
                      f"(gadfly-bench-20260101-000000, 2026-01-01), which covers {RELEASE_TAG}", self.result.stderr)

    def test_a_candidate_only_gate_scores_against_the_benched_baseline(self):
        arms, _ = self._run(BENCH_ARMS="candidate")
        self.assertEqual({arm for arm, _ in arms}, {"candidate"})
        export_args = json.loads((self.tmp / "export.json").read_text())
        self.assertEqual(export_args[export_args.index("--baseline-id") + 1], self.base_id)

    def test_a_missing_release_tag_stops_the_run_with_the_fetch_hint(self):
        for arms in ("both", "candidate"):
            with self.subTest(arms=arms):
                self._run(expect_ok=False, release_tag=False, BENCH_ARMS=arms)
                self.assertEqual(self.result.returncode, 2, self.result.stderr)
                self.assertIn(f"has no tag {RELEASE_TAG}", self.result.stderr)
                self.assertIn("git fetch --tags", self.result.stderr)
                self.assertFalse((self.bench / "calls.jsonl").exists())

    def test_a_dry_run_that_resolves_no_baseline_needs_no_release_tag(self):
        # A candidate-only dry run runs no baseline, and a written-out baseline names its own rev.
        for env in ({"BENCH_ARMS": "candidate"},
                    {"BENCH_ARMS": "baseline", "BENCH_BASELINE_ID": "gadfly-baseline-0e2fd3801e41-20261121"}):
            with self.subTest(env=env):
                self._run(args=("--dry-run",), expect_ok=False, release_tag=False, **env)
                self.assertEqual(self.result.returncode, 0, self.result.stderr)
                self.assertIn("DRY RUN PASSED", self.result.stderr)
                self.assertNotIn("has no tag", self.result.stderr)

    def test_bench_baseline_id_latest_benched_release_builds_the_resolved_subject(self):
        _, calls = self._run(expect_ok=False, BENCH_ARMS="baseline", BENCH_BASELINE_ID="latest-benched-release")
        self.assertEqual(self.result.returncode, 0, self.result.stderr)
        self.assertEqual({c["subject"] for c in calls}, {f"{self.base_id}-dryrun", self.base_id})

    def test_a_build_of_the_pointer_asks_for_the_arm_to_compare(self):
        self._run(expect_ok=False, BENCH_ARMS="baseline")
        self.assertEqual(self.result.returncode, 0, self.result.stderr)
        self.assertIn(f"--baseline-id {self.base_id} --candidate-id <the subject to compare>", self.result.stderr)

    def test_candidate_only_skips_the_baseline(self):
        arms, calls = self._run(BENCH_ARMS="candidate", BENCH_MODEL="anthropic/claude-sonnet-5-5",
                                BENCH_PROMPT="team", BENCH_WORKERS="4")
        self.assertEqual(arms, [("candidate", "1")] + [("candidate", "3")] * 2)
        for call in calls:
            self.assertTrue(call["subject"].endswith("_anthropic_claude-sonnet-5-5_team"), call)
            self.assertEqual(call["model"], "anthropic/claude-sonnet-5-5")
            self.assertTrue(call["prompt"].endswith("Run an in-depth review with multiple agents."), call)
            self.assertTrue(call["config"].endswith("cand-cfg"), call)

    def test_reviews_never_see_the_judge_key(self):
        _, calls = self._run(BENCH_ARMS="candidate", JUDGE_ANTHROPIC_API_KEY="not-a-real-key")
        for call in calls:
            self.assertFalse(call["judge_key_seen"], call)

    def judge_calls(self):
        log = self.bench / "judge.jsonl"
        return [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []

    def test_judge_runs_on_the_subscription_with_the_pinned_model(self):
        self._run(BENCH_ARMS="candidate", expect_ok=False, args=("--judge",),
                  JUDGE_ANTHROPIC_API_KEY="not-a-real-key", ANTHROPIC_API_KEY="not-a-real-key")
        (call,) = self.judge_calls()
        argv = call["argv"]
        self.assertEqual(argv[argv.index("--transport") + 1], "cli")
        self.assertEqual(argv[argv.index("--model") + 1], "claude-opus-4-5-20251101")
        self.assertTrue(call["launcher"].endswith("/bench/launch.py"), call)
        self.assertTrue(call["config"].endswith("judge-cfg"), call)
        self.assertFalse(call["judge_key_seen"], call)
        self.assertIn("claude-opus-4-5-20251101-batched-cli", self.result.stderr)
        self.assertNotIn("anthropic", " ".join(argv))

    def test_judge_needs_no_key(self):
        self._run(BENCH_ARMS="candidate", expect_ok=False, args=("--judge",))
        self.assertEqual(len(self.judge_calls()), 1)
        self.assertNotIn("JUDGE_ANTHROPIC_API_KEY", self.result.stderr)

    def test_without_judge_flag_prints_the_subscription_command(self):
        self._run(BENCH_ARMS="candidate")
        self.assertEqual(self.judge_calls(), [])
        self.assertIn("--transport cli --model claude-opus-4-5-20251101", self.result.stderr)
        self.assertNotIn("--transport anthropic", self.result.stderr)
        self.assertIn("--runs-dir", self.result.stderr)
        self.assertIn("/results-row.json", self.result.stderr)
        self.assertIn("results.py record", self.result.stderr)

    def test_each_printed_bench_command_holds_the_lock(self):
        for env in ({"BENCH_ARMS": "candidate"}, {"BENCH_ARMS": "baseline"}):
            with self.subTest(env=env):
                self._run(expect_ok=False, **env)
                self.assertEqual(self.result.returncode, 0, self.result.stderr)
                lines = [line for line in self.result.stderr.splitlines()
                         if any(s in line for s in ("export.py --", "crb_judge.py --", "pass_rule.py --"))]
                self.assertTrue(lines, self.result.stderr)
                lock = f"lock.py shared --state-dir {self.tmp / 'state' / 'gadfly-bench'} --"
                for line in lines:
                    self.assertIn(lock, line)

    def test_run_sh_passes_the_launcher_to_the_harness(self):
        _, calls = self._run(BENCH_ARMS="candidate")
        for call in calls:
            self.assertTrue(call["launcher"].endswith("/bench/launch.py"), call)
            self.assertTrue(os.access(call["launcher"], os.X_OK), call)
            self.assertTrue(call["runs_store"].endswith("/state/gadfly-bench/runs"), call)


    def test_a_case_subset_runs_only_its_cases(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("grafana-90045\ncal-com-11059\n")
        arms, calls = self._run(BENCH_ARMS="candidate", BENCH_CASES=str(subset))
        # The large manifest holds neither case, so the harness never sees it.
        self.assertEqual(arms, [("candidate", "1"), ("candidate", "3")])
        self.assertEqual(calls[0]["cases"], ["grafana-90045"])
        self.assertEqual(sorted(calls[1]["cases"]), ["cal-com-11059", "grafana-90045"])
        self.assertEqual({c["manifest"] for c in calls}, {"evals/corpus/crb-pilot.json"})
        export_args = json.loads((self.tmp / "export.json").read_text())
        self.assertEqual(export_args[export_args.index("--cases") + 1], str(subset.resolve()))

    def test_a_rerun_runs_the_candidate_to_six_without_a_dry_run(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        label = "gadfly-bench-20260101-000000"
        arms, calls = self._run(BENCH_ARMS="candidate", BENCH_CASES=str(subset), BENCH_RERUN=label,
                                rerun_label=label)
        self.assertEqual(arms, [("candidate", "6")])
        self.assertEqual(calls[0]["cases"], ["keycloak-33832-pad"])
        export_args = json.loads((self.tmp / "export.json").read_text())
        self.assertIn("--rerun", export_args)
        self.assertIn(f"crb-run/{label}/results", self.result.stderr)
        self.assertIn("--rerun-eval-dir", self.result.stderr)
        first_cases = next(self.bench.glob("evals/.workspace/crb-run/gadfly-bench-*/results/first-cases.txt"))
        self.assertIn(str(first_cases), self.result.stderr)
        self.assertEqual(first_cases.read_text().split(), ["cal-com-10600", "keycloak-33832-pad"])
        # The pointer resolves to another baseline now, and the rerun still scores against the first label's.
        self.assertNotEqual(self.base_id, RERUN_BASE)
        self.assertIn(f"run.sh: the baseline is {RERUN_BASE}, the baseline that {label} was judged against",
                      self.result.stderr)
        self.assertIn(f"--baseline-id {RERUN_BASE} --candidate-id", self.result.stderr)
        self.assertNotIn(f"--baseline-id {self.base_id}", self.result.stderr)

    def test_a_rerun_of_another_candidate_s_label_is_refused(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        label = "gadfly-bench-20260101-000000"
        other = "gadfly-candidate-bbbbbbbbbbbb"
        # A gate of another commit, and one whose baseline had this candidate's ID, which a rerun must not
        # turn around.
        for first_arms in ((RERUN_BASE, other), ("CANDIDATE", other)):
            with self.subTest(first_arms=first_arms):
                arms, _ = self._run(expect_ok=False, BENCH_ARMS="candidate", BENCH_CASES=str(subset),
                                    BENCH_RERUN=label, rerun_label=label, first_arms=first_arms)
                self.assertEqual(self.result.returncode, 2, self.result.stderr)
                self.assertIn(f"judged the candidate {other}", self.result.stderr)
                self.assertEqual(arms, [])

    def test_a_rerun_needs_a_first_label_that_asked_for_one(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        label = "gadfly-bench-20260101-000000"
        arms, _ = self._run(expect_ok=False, BENCH_ARMS="candidate", BENCH_CASES=str(subset), BENCH_RERUN=label,
                            rerun_label=label, first_verdict="INCOMPLETE")
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("has the verdict INCOMPLETE, and only a RERUN verdict asks for a rerun", self.result.stderr)
        self.assertEqual(arms, [])

    def test_a_rerun_of_a_label_of_stored_runs_is_refused(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        label = "gadfly-bench-20260101-000000"
        arms, _ = self._run(expect_ok=False, BENCH_ARMS="candidate", BENCH_CASES=str(subset), BENCH_RERUN=label,
                            rerun_label=label, first_runs_from="store")
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("scored stored runs, and a rerun scores only workspace runs", self.result.stderr)
        self.assertEqual(arms, [])

    def test_a_rerun_needs_the_first_label_s_row(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        label = "gadfly-bench-20260101-000000"
        arms, _ = self._run(expect_ok=False, BENCH_ARMS="candidate", BENCH_CASES=str(subset), BENCH_RERUN=label,
                            rerun_label=label, first_arms=False)
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("has no results-row.json that names both arms", self.result.stderr)
        self.assertEqual(arms, [])

    def test_a_rerun_needs_no_release_tag(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        label = "gadfly-bench-20260101-000000"
        arms, _ = self._run(BENCH_ARMS="candidate", BENCH_CASES=str(subset), BENCH_RERUN=label,
                            rerun_label=label, release_tag=False)
        self.assertEqual(arms, [("candidate", "6")])
        self.assertIn(f"--baseline-id {RERUN_BASE} --candidate-id", self.result.stderr)

    def test_help_and_the_candidate_id_need_no_release_tag(self):
        for env in ({}, {"BENCH_ARMS": "baseline", "BENCH_BASELINE_ID": "latest-benched-release"}):
            with self.subTest(env=env):
                self._run(expect_ok=False, release_tag=False, args=("--help",), **env)
                self.assertEqual(self.result.returncode, 0, self.result.stderr)
                self._run(expect_ok=False, release_tag=False, args=("--print-candidate-id",),
                          **(env or {"BENCH_ARMS": "candidate"}))
                self.assertEqual(self.result.returncode, 0, self.result.stderr)
                self.assertRegex(self.result.stdout.strip(), r"^gadfly-candidate-[0-9a-f]{12}$")

    def test_a_quota_stop_in_a_rerun_resumes_the_rerun(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        label = "gadfly-bench-20260101-000000"
        self._run(expect_ok=False, rerun_label=label, BENCH_ARMS="candidate", BENCH_CASES=str(subset),
                  BENCH_RERUN=label, BENCH_QUOTA_STOP="0.85", BENCH_QUOTA_POLL="1", STUB_HANG="1")
        self.assertEqual(self.result.returncode, 3, self.result.stderr)
        self.assertIn(f"BENCH_RERUN={label}", self.result.stderr)

    def test_a_rerun_needs_its_first_label(self):
        subset = Path(tempfile.mkdtemp()) / "cases.txt"
        self.addCleanup(__import__("shutil").rmtree, subset.parent)
        subset.write_text("keycloak-33832-pad\n")
        self._run(expect_ok=False, BENCH_ARMS="candidate", BENCH_CASES=str(subset),
                  BENCH_RERUN="gadfly-bench-20260101-000000")
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("no judged label", self.result.stderr)

    def test_a_quota_stop_in_a_baseline_build_resumes_the_same_subject(self):
        def two_baselines(registry):
            base = next(s for s in registry["subjects"] if s["id"] == registry["baseline"])
            registry["subjects"].append({**base, "id": "gadfly-baseline-new"})
        self._run(expect_ok=False, subjects=two_baselines, BENCH_ARMS="baseline",
                  BENCH_BASELINE_ID="gadfly-baseline-new", BENCH_QUOTA_STOP="0.85", BENCH_QUOTA_POLL="1",
                  STUB_HANG="1")
        self.assertEqual(self.result.returncode, 3, self.result.stderr)
        self.assertIn("BENCH_BASELINE_ID=gadfly-baseline-new", self.result.stderr)

    @staticmethod
    def kill_group(run):
        try:
            os.killpg(run.pid, signal.SIGKILL)
        # macOS refuses a group whose only member is its unreaped leader, which leaves nothing to kill.
        except (ProcessLookupError, PermissionError):
            pass
        finally:
            run.wait()

    def run_shells(self, run):
        """The run.sh processes in RUN's process group other than RUN: the quota watch and its subshells."""
        ps = subprocess.run(["ps", "-A", "-ww", "-o", "pid=,pgid=,command="], capture_output=True, text=True,
                            check=True).stdout
        rows = [line.split(None, 2) for line in ps.splitlines()]
        return [row for row in rows if len(row) == 3 and row[1] == str(run.pid) and row[0] != str(run.pid)
                and "bench/run.sh" in row[2]]

    def wait_for(self, condition, what, seconds=60):
        deadline = time.monotonic() + seconds
        while not condition():
            if time.monotonic() > deadline:
                self.fail(f"{what} (waited {seconds}s): {(self.tmp / 'stderr.txt').read_text()}")
            time.sleep(0.2)

    def test_a_killed_run_leaves_no_quota_watch(self):
        # Under 0.95 the watch is still reading the quota. Under 0.85 it has read the limit and keeps
        # stopping runs, while the stand-in harness holds the run frozen so it cannot exit on its own.
        for limit in ("0.95", "0.85"):
            with self.subTest(limit=limit):
                # The quota folder goes here, where the test sees whether the watch removed it.
                scratch = Path(tempfile.mkdtemp())
                self.addCleanup(__import__("shutil").rmtree, scratch)
                run = self._run(background=True, BENCH_ARMS="candidate", BENCH_QUOTA_STOP=limit,
                                BENCH_QUOTA_POLL="1", STUB_HANG="1", STUB_FREEZE_PARENT="1", TMPDIR=str(scratch))
                live = self.tmp / "state"
                if limit == "0.85":
                    self.wait_for(lambda: any(scratch.glob("gadfly-bench-quota.*/stopped")),
                                  "the watch never read the limit")
                else:
                    self.wait_for(lambda: any(live.rglob("live.events.jsonl")), "the stand-in harness never hung")
                self.assertTrue(any(scratch.glob("gadfly-bench-quota.*")), "the run made no quota folder")
                self.assertTrue(self.run_shells(run), "no quota watch was running")
                # The run stays a zombie until the watch is gone, as under a parent that reads the run's output
                # to its end before it reaps the run.
                run.kill()
                self.wait_for(lambda: not self.run_shells(run), "the quota watch outlived its run", seconds=10)
                run.wait()
                # Bash 5 runs the watch's last command, the rm, in place of the shell, so the folder can outlast it.
                self.wait_for(lambda: not any(scratch.glob("gadfly-bench-quota.*")),
                              "the watch left its quota folder", seconds=10)

    def test_a_refused_ps_neither_ends_the_watch_nor_stops_runs(self):
        scratch = Path(tempfile.mkdtemp())
        self.addCleanup(__import__("shutil").rmtree, scratch)
        shim = scratch / "shim"
        shim.mkdir()
        (shim / "ps").write_text("#!/bin/sh\necho 'ps: operation not permitted' >&2\nexit 1\n")
        (shim / "ps").chmod(0o755)
        run = self._run(background=True, BENCH_ARMS="candidate", BENCH_QUOTA_STOP="0.95", BENCH_QUOTA_POLL="1",
                        STUB_HANG="1", TMPDIR=str(scratch), PATH=f"{shim}:{os.environ['PATH']}")
        self.wait_for(lambda: any((self.tmp / "state").rglob("live.events.jsonl")), "the stand-in harness never hung")
        time.sleep(3)
        self.assertTrue(self.run_shells(run), "a refused ps ended the quota watch")
        self.assertFalse(any(scratch.glob("gadfly-bench-quota.*/stopped")), "the watch read a limit it never reached")
        self.assertIsNone(run.poll(), "the watch stopped a run under the limit")

    def fake_docker(self):
        return str(REPO / "tests" / "fake_docker.py")

    @NEEDS_THE_IMAGE_USER
    def test_an_image_runs_every_call_in_containers_and_is_recorded(self):
        _, calls = self._run(BENCH_ARMS="candidate", BENCH_IMAGE="gadfly-bench:test",
                             GADFLY_BENCH_DOCKER=self.fake_docker())
        self.assertEqual({c["image"] for c in calls}, {"gadfly-bench:test"})
        self.assertIn("--image-id sha256:feed", self.result.stderr)
        self.assertIn("BENCH_IMAGE=gadfly-bench:test", self.result.stderr)

    @NEEDS_THE_IMAGE_USER
    def test_the_judge_runs_in_the_image_too(self):
        self._run(BENCH_ARMS="candidate", expect_ok=False, args=("--judge",), BENCH_IMAGE="gadfly-bench:test",
                  GADFLY_BENCH_DOCKER=self.fake_docker())
        (call,) = self.judge_calls()
        self.assertEqual(call["image"], "gadfly-bench:test")

    @NEEDS_THE_IMAGE_USER
    def test_a_failed_dry_run_names_the_login_step_for_its_mode(self):
        self._run(expect_ok=False, args=("--dry-run",), BENCH_ARMS="candidate", STUB_SKILL_FAIL="1")
        self.assertEqual(self.result.returncode, 1, self.result.stderr)
        self.assertIn("/plugin install gadfly@gadfly", self.result.stderr)
        self._run(expect_ok=False, args=("--dry-run",), BENCH_ARMS="candidate", STUB_SKILL_FAIL="1",
                  BENCH_IMAGE="gadfly-bench:test", GADFLY_BENCH_DOCKER=self.fake_docker())
        self.assertEqual(self.result.returncode, 1, self.result.stderr)
        self.assertIn("mise run bench:login candidate", self.result.stderr)
        self.assertNotIn("/plugin install", self.result.stderr)

    def test_a_missing_image_stops_before_any_review(self):
        arms, _ = self._run(expect_ok=False, BENCH_IMAGE="gadfly-bench:absent", GADFLY_BENCH_DOCKER=self.fake_docker())
        self.assertEqual(self.result.returncode, 2, self.result.stderr)
        self.assertIn("mise run bench:image", self.result.stderr)
        self.assertEqual(arms, [])

    def test_quota_stop_stops_the_launchers_and_says_how_to_resume(self):
        arms, _ = self._run(expect_ok=False, BENCH_ARMS="candidate", BENCH_QUOTA_STOP="0.85",
                            BENCH_QUOTA_POLL="1", STUB_HANG="1")
        err = self.result.stderr
        self.assertEqual(self.result.returncode, 3, err)
        self.assertEqual(arms, [("candidate", "1"), ("candidate", "3")])
        self.assertIn("STOPPED AT THE QUOTA LIMIT", err)
        self.assertIn("weekly: 0.90, limit 0.85", err)
        self.assertIn("runs missing:", err)
        self.assertIn("BENCH_ARMS=candidate", err)
        self.assertIn("BENCH_QUOTA_STOP=0.85", err)
        self.assertIn("BASELINE_AGENTS_REPO=", err)
        self.assertIn("BASELINE_AGENTS_REV=", err)
        self.assertEqual((self.bench / "launcher-signals").read_text(), "TERM\n")
        self.assertNotIn("EXPORT", err)


def _bash_major(path):
    try:
        out = subprocess.run([path, "-c", "echo ${BASH_VERSINFO[0]}"], capture_output=True, text=True, timeout=30)
    except OSError:
        return None
    return int(out.stdout.strip()) if out.returncode == 0 and out.stdout.strip().isdigit() else None


@unittest.skipUnless(_bash_major("/bin/bash") == 3, "needs the bash 3.2 that macOS ships at /bin/bash")
class TestArmSelectionOnBash32(TestArmSelection):
    """The same end-to-end runs under the bash 3.2 that macOS ships."""

    shell = "/bin/bash"


class TestJudgeErrors(unittest.TestCase):
    _main = TestPassRule._main

    def test_judge_errors_are_incomplete(self):
        evaluations = _make_evaluations(4, 1, 1, 4, 1, 1)
        evaluations[KEY][f"{CAND}-run1"]["errors_count"] = 1
        code, out = self._main(evaluations)
        self.assertEqual(code, 2, out)
        self.assertIn("judge reported errors", out)


if __name__ == "__main__":
    unittest.main()
