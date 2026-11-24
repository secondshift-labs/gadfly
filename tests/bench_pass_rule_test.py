"""bench/pass_rule.py: the cost and version join, the totals, and the ledger row."""
import contextlib
import importlib.util
import io
import json
import os
import shutil
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
BENCH = REPO / "bench"


def _load(name):
    spec = importlib.util.spec_from_file_location(name, BENCH / f"{name}.py")
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


pass_rule = _load("pass_rule")
results = _load("results")
# The tests pass the baseline as an argument, so none runs git here to resolve the pointer.
BASE = "gadfly-baseline-0123456789ab"
CAND = "gadfly-candidate-0123456789ab"
CASES = ("cal-com-10600", "grafana-79265")
LABEL = "gadfly-bench-20261117-215501"
SLUG = "claude-opus-4-5-20251101-batched-cli"


def scored(tp, fp, fn, found=()):
    return {"skipped": False, "tp": tp, "fp": fp, "fn": fn,
            "true_positives": [{"golden_comment": g} for g in found]}


def evaluations(base=(4, 1, 1), cand=(4, 1, 1)):
    out = {}
    for case in CASES:
        entry = {}
        for n in (1, 2, 3):
            entry[f"{BASE}-run{n}"] = scored(*base)
            entry[f"{CAND}-run{n}"] = scored(*cand)
        out[f"https://example.com/pr/{case}#{case}"] = entry
    return out


class PassRuleCase(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.bench = self.tmp / "bench"
        self.runs = self.tmp / "runs"
        self.runs.mkdir()
        self.eval_dir = self.bench / "evals" / ".workspace" / "crb-run" / LABEL / "results" / SLUG
        self.eval_dir.mkdir(parents=True)
        self.cases = self.tmp / "cases.txt"
        self.cases.write_text("\n".join(CASES) + "\n")
        self.clock = 1_700_000_000.0
        self.cand = CAND

    def store(self, subject, case, n, cost=0.5, version="2.1.330", exit_code=0, record=True,
              by_model=None, image=None):
        """One stored run, with the launcher record that made it, as the harness and launcher leave them."""
        self.clock += 10
        sandbox = self.bench / "evals" / ".workspace" / "variance" / subject / case / "delegated"
        name = f"r{self.clock:.0f}-{subject[-4:]}-{case}-{n}-{exit_code}"
        if record:
            init = {"type": "system", "subtype": "init", "cwd": str(sandbox / f"sandbox-{n}"),
                    "claude_code_version": version, "apiKeySource": "none"}
            result = {"type": "result", "subtype": "success", "is_error": False, "total_cost_usd": cost,
                      "modelUsage": by_model or {"claude-opus-5-5": {"inputTokens": 1, "outputTokens": 2,
                                                                     "cacheReadInputTokens": 3,
                                                                     "cacheCreationInputTokens": 4}}}
            (self.runs / f"{name}.events.jsonl").write_text(json.dumps(init) + "\n" + json.dumps(result) + "\n")
            launcher = {"id": name, "command": "run", "cwd": str(sandbox / f"sandbox-{n}"), "exitCode": exit_code,
                        "finishedAt": int(self.clock * 1000)}
            if image is not None:
                launcher.update(image=image, container=f"gadfly-bench-{name}")
            (self.runs / f"{name}.json").write_text(json.dumps(launcher))
        if exit_code == 0:
            sandbox.mkdir(parents=True, exist_ok=True)
            run_json = sandbox / f"run-{n}.json"
            run_json.write_text("{}")
            os.utime(run_json, (self.clock + 1, self.clock + 1))

    def store_all(self, base_cost=0.5, cand_cost=1.0, image=None):
        for case in CASES:
            for n in (1, 2, 3):
                self.store(BASE, case, n, cost=base_cost, version="2.1.0", image=image)
                self.store(CAND, case, n, cost=cand_cost, image=image)

    def main(self, evals, *extra, json_out=True):
        (self.eval_dir / "evaluations.json").write_text(json.dumps(evals))
        argv = ["pass_rule.py", "--eval-dir", str(self.eval_dir), "--bench-dir", str(self.bench),
                "--cases", str(self.cases), "--baseline-id", BASE, "--candidate-id", self.cand,
                "--runs-dir", str(self.runs), *extra]
        self.row_path = self.tmp / "row.json"
        if json_out:
            argv += ["--json-out", str(self.row_path)]
        old, sys.argv = sys.argv, argv
        out = io.StringIO()
        try:
            with contextlib.redirect_stdout(out):
                code = pass_rule.main()
        finally:
            sys.argv = old
        return code, out.getvalue()

    def row(self):
        return json.loads(self.row_path.read_text())

    def line(self, out, prefix, nth=0):
        return [ln.strip() for ln in out.splitlines() if ln.strip().startswith(prefix)][nth]


class TestTotals(PassRuleCase):
    def test_precision_recall_and_findings_are_totals_over_runs(self):
        evals = evaluations(cand=(2, 3, 2))
        evals[f"https://example.com/pr/{CASES[0]}#{CASES[0]}"][f"{CAND}-run1"] = scored(6, 0, 0)
        code, out = self.main(evals)
        cand = self.row()["arms"]["candidate"]
        # tp 2*5+6 = 16, fp 3*5 = 15, fn 2*5 = 10, over 6 runs.
        self.assertAlmostEqual(cand["precision"], 16 / 31)
        self.assertAlmostEqual(cand["recall"], 16 / 26)
        self.assertAlmostEqual(cand["findings_per_run"], 31 / 6)
        self.assertIn(f"Precision:       {16 / 31:.4f}", out)


class TestD5Rule(PassRuleCase):
    """The D5 arithmetic, on inputs where each wrong reading of the rule gives another answer."""

    def by_run(self, base_runs, cand_runs, base_found=None, cand_found=None):
        out = {}
        for case in CASES:
            entry = {}
            for n in (1, 2, 3):
                entry[f"{BASE}-run{n}"] = scored(*base_runs[n - 1], found=(base_found or {}).get((case, n), ()))
                entry[f"{CAND}-run{n}"] = scored(*cand_runs[n - 1], found=(cand_found or {}).get((case, n), ()))
            out[f"https://example.com/pr/{case}#{case}"] = entry
        return out

    def test_f1_is_the_mean_over_cases_not_the_pooled_counts(self):
        # One case scores F1 1.0 and the other 2/11: their mean is 0.5909, pooled counts give 0.3077.
        cases = {CASES[0]: {f"{BASE}-run{n}": scored(1, 0, 0) for n in (1, 2, 3)},
                 CASES[1]: {f"{BASE}-run{n}": scored(1, 9, 0) for n in (1, 2, 3)}}
        self.assertEqual([round(f, 4) for f in pass_rule.per_run_f1s(cases, list(CASES), BASE)], [0.5909] * 3)

    def test_the_threshold_is_the_baseline_mean_less_one_sd(self):
        # Baseline runs score 0.6, 0.8 and 1.0: mean 0.8, SD 0.2, threshold 0.6.
        base = [(3, 2, 2), (4, 1, 1), (5, 0, 0)]
        for cand, verdict in (((13, 7, 7), "PASS"), ((11, 9, 9), "FAIL")):
            with self.subTest(candidate_f1=2 * cand[0] / (2 * cand[0] + cand[1] + cand[2])):
                self.main(self.by_run(base, [cand] * 3))
                self.assertEqual(self.row()["verdict"], verdict)
                self.assertAlmostEqual(self.row()["threshold"], 0.6)

    def test_a_finding_is_lost_only_when_every_baseline_run_found_it_and_no_candidate_run_did(self):
        every = (4, 1, 1)
        base_found = {(CASES[0], n): ("all-three", "two-runs", "kept-once") if n < 3 else ("all-three", "kept-once")
                      for n in (1, 2, 3)}
        cand_found = {(CASES[0], 2): ("kept-once",)}
        self.main(self.by_run([every] * 3, [every] * 3, base_found, cand_found))
        self.assertEqual(self.row()["lost_findings"], [{"case": CASES[0], "missing_findings": ["all-three"]}])


class TestCostJoin(PassRuleCase):
    def test_costs_and_versions_come_from_the_launcher_records(self):
        self.store_all()
        code, out = self.main(evaluations())
        self.assertEqual(code, 0, out)
        self.assertEqual(self.line(out, "Cost:"), "Cost:            $3.00 total, $1.00 per run (SD $0.00)")
        self.assertEqual(self.line(out, "Cost:", 1), "Cost:            $6.00 total, $2.00 per run (SD $0.00)")
        self.assertEqual(self.line(out, "Claude Code:"), "Claude Code:     2.1.0")
        self.assertEqual(self.line(out, "Claude Code:", 1), "Claude Code:     2.1.330")
        self.assertEqual(self.line(out, "Δcost:"), "Δcost:           +$1.00 per run (SD $0.00 baseline, $0.00 candidate)")
        row = self.row()
        self.assertEqual(row["arms"]["candidate"]["cost"], {"total": 6.0, "mean_per_run": 2.0, "sd_per_run": 0.0})
        self.assertEqual(row["delta_cost"], 1.0)
        self.assertNotIn("delta_cost_reason", row)
        self.assertEqual(row["cases"][CASES[0]]["candidate"][0]["cost"], 1.0)
        self.assertEqual(row["arms"]["candidate"]["tokens_by_model"],
                         {"claude-opus-5-5": {"input": 6, "output": 12, "cache_read": 18, "cache_write": 24}})

    def test_container_runs_keep_the_image_id_and_name_their_image(self):
        self.store_all(image="gadfly-bench:abc")
        self.main(evaluations(), "--image-id", "sha256:" + "c" * 64)
        row = self.row()
        self.assertEqual(row["image_id"], "sha256:" + "c" * 64)
        self.assertNotIn("image_id_reason", row)
        self.assertEqual(row["arms"]["baseline"]["images"], ["gadfly-bench:abc"])
        self.assertEqual(row["arms"]["candidate"]["images"], ["gadfly-bench:abc"])

    def test_a_reused_host_run_voids_the_image_id(self):
        self.store_all(image="gadfly-bench:abc")
        # A later host record of the same sandbox is the one the join picks.
        self.store(BASE, CASES[0], 2, cost=0.5)
        self.main(evaluations(), "--image-id", "sha256:" + "c" * 64)
        row = self.row()
        self.assertEqual((row["image_id"], row["image_id_reason"]), (None, "includes-host-runs"))
        self.assertEqual(row["arms"]["baseline"]["images"], ["gadfly-bench:abc", "host"])

    def test_a_killed_attempt_is_left_out_and_its_retry_counted(self):
        self.store_all()
        # Run 2 of one case was killed, then retried, and the retry wrote run-2.json.
        self.store(CAND, CASES[0], 2, cost=9.0, exit_code=7)
        self.store(CAND, CASES[0], 2, cost=3.0)
        code, out = self.main(evaluations())
        self.assertEqual(self.row()["cases"][CASES[0]]["candidate"][1]["cost"], 3.0)
        self.assertEqual(self.row()["arms"]["candidate"]["cost"]["total"], 8.0)

    def test_a_run_with_no_record_makes_the_arm_cost_unknown_not_zero(self):
        self.store_all()
        for f in self.runs.glob(f"*-{CAND[-4:]}-{CASES[1]}-3-0.*"):
            f.unlink()
        code, out = self.main(evaluations())
        self.assertEqual(code, 0, out)
        self.assertEqual(self.line(out, "Cost:", 1), "Cost:            cost-unknown (1 of 6 runs: no-launcher-record)")
        self.assertEqual(self.line(out, "Δcost:"), "Δcost:           cost-unknown")
        row = self.row()
        self.assertIsNone(row["arms"]["candidate"]["cost"])
        self.assertEqual(row["arms"]["candidate"]["cost_reason"], "no-launcher-record")
        self.assertIsNone(row["delta_cost"])
        self.assertEqual(row["cases"][CASES[1]]["candidate"][2]["cost_reason"], "no-launcher-record")
        self.assertNotIn("$0.00 total", out)

    def test_runs_older_than_the_store_predate_it(self):
        self.store_all()
        for case in CASES:
            for n in (1, 2, 3):
                p = self.bench / "evals" / ".workspace" / "variance" / BASE / case / "delegated" / f"run-{n}.json"
                os.utime(p, (1000, 1000))
        code, out = self.main(evaluations())
        row = self.row()
        self.assertEqual(row["arms"]["baseline"]["cost_reason"], "predates-run-store")
        self.assertEqual(row["arms"]["baseline"]["versions"], ["unknown"])
        self.assertIn("Claude Code:     unknown", out)
        self.assertEqual(row["arms"]["candidate"]["cost"]["total"], 6.0)

    def test_cost_never_changes_the_verdict(self):
        code, out = self.main(evaluations(base=(4, 0, 0), cand=(1, 3, 3)))
        self.assertEqual(code, 1, out)
        self.assertEqual(self.row()["verdict"], "FAIL")
        self.assertEqual(self.row()["arms"]["baseline"]["cost_reason"], "no-run-record")


class TestRow(PassRuleCase):
    def assert_recordable(self, row):
        results.validate(row, set(CASES))

    def test_a_pass_writes_a_row_the_ledger_accepts(self):
        self.store_all()
        code, out = self.main(evaluations(), "--gadfly-commit", "a" * 40)
        self.assertEqual(code, 0, out)
        row = self.row()
        self.assert_recordable(row)
        self.assertEqual((row["schema"], row["label"], row["date"], row["verdict"]), (1, LABEL, "2026-11-17", "PASS"))
        self.assertEqual(row["judge"], {"model": "claude-opus-4-5-20251101", "transport": "cli"})
        self.assertEqual((row["cases_file"], row["case_count"]), ("cases.txt", 2))
        self.assertEqual(row["gadfly_commit"], "a" * 40)
        self.assertEqual((row["image_id"], row["image_id_reason"]), (None, "host-run"))
        self.assertEqual(row["arms"]["baseline"]["subject"], BASE)
        self.assertEqual(row["arms"]["candidate"]["prompt"], "single")
        self.assertAlmostEqual(row["delta_f1"], 0.0)
        self.assertEqual(row["cases"][CASES[0]]["baseline"][0]["tp"], 4)

    def test_an_image_and_a_model_are_named(self):
        cand = "gadfly-candidate-0123456789ab_anthropic_claude-sonnet-5-5_team"
        evals = {k: {key.replace(CAND, cand): v for key, v in entry.items()}
                 for k, entry in evaluations().items()}
        self.cand = cand
        code, out = self.main(evals, "--image-id", "sha256:" + "b" * 64)
        row = self.row()
        self.assertEqual(row["image_id"], "sha256:" + "b" * 64)
        self.assertNotIn("image_id_reason", row)
        self.assertEqual(row["arms"]["candidate"]["model"], "anthropic/claude-sonnet-5-5")
        self.assertEqual(row["arms"]["candidate"]["prompt"], "team")
        self.assertEqual((row["gadfly_commit"], row["gadfly_commit_reason"]), (None, "not-given"))
        self.assert_recordable(row)

    def test_an_incomplete_run_still_writes_a_row(self):
        evals = evaluations()
        del evals[f"https://example.com/pr/{CASES[1]}#{CASES[1]}"][f"{BASE}-run2"]
        code, out = self.main(evals)
        self.assertEqual(code, 2, out)
        row = self.row()
        self.assertEqual(row["verdict"], "INCOMPLETE")
        self.assertIn(f"{CASES[1]}: no scored result for {BASE}-run2", row["problems"])
        self.assertIsNone(row["delta_f1"])
        self.assertEqual(row["cases"][CASES[1]]["baseline"][1]["unscored_reason"], "not-scored")
        self.assert_recordable(row)

    def test_a_rerun_request_writes_a_row(self):
        evals = evaluations(base=(2, 0, 0), cand=(2, 0, 0))
        for entry in evals.values():
            for n in (1, 2, 3):
                entry[f"{BASE}-run{n}"]["true_positives"] = [{"golden_comment": "a"}, {"golden_comment": "b"}]
                entry[f"{CAND}-run{n}"]["true_positives"] = [{"golden_comment": "a"}]
        code, out = self.main(evals)
        self.assertEqual(code, 3, out)
        row = self.row()
        self.assertEqual(row["verdict"], "RERUN")
        self.assertEqual(row["lost_findings"][0], {"case": CASES[0], "missing_findings": ["b"]})
        self.assert_recordable(row)

    def test_a_rerun_row_carries_the_rerun_label(self):
        evals = evaluations(base=(2, 0, 0), cand=(2, 0, 0))
        for entry in evals.values():
            for n in (1, 2, 3):
                entry[f"{BASE}-run{n}"]["true_positives"] = [{"golden_comment": "a"}, {"golden_comment": "b"}]
                entry[f"{CAND}-run{n}"]["true_positives"] = [{"golden_comment": "a"}]
        rerun_dir = self.bench / "evals" / ".workspace" / "crb-run" / "gadfly-bench-20261118-010203" / "results" / SLUG
        rerun_dir.mkdir(parents=True)
        (rerun_dir / "evaluations.json").write_text(json.dumps(
            {k: {f"{CAND}-run{n}": scored(2, 0, 0, ("a", "b")) for n in (4, 5, 6)} for k in evals}))
        code, out = self.main(evals, "--rerun-eval-dir", str(rerun_dir))
        self.assertEqual(code, 0, out)
        row = self.row()
        self.assertEqual((row["label"], row["first_label"], row["date"]),
                         ("gadfly-bench-20261118-010203", LABEL, "2026-11-18"))
        self.assert_recordable(row)

    def test_a_missing_token_count_makes_the_tokens_unknown_with_a_reason(self):
        self.store_all()
        self.store(CAND, CASES[0], 1, by_model={"claude-opus-5-5": {"inputTokens": 1, "outputTokens": 2}})
        code, out = self.main(evaluations())
        cand = self.row()["arms"]["candidate"]
        self.assertIsNone(cand["tokens_by_model"])
        self.assertEqual(cand["tokens_by_model_reason"], "token-counts-unknown")
        self.assert_recordable(self.row())

    def test_no_json_out_writes_nothing(self):
        code, out = self.main(evaluations(), json_out=False)
        self.assertEqual(code, 0, out)
        self.assertFalse(self.row_path.exists())


class TestStore(PassRuleCase):
    """A label in the fetched copy's store/, beside its bench folder, with its runs in store/variance."""

    def setUp(self):
        super().setUp()
        self.store_root = self.tmp / "store"
        self.eval_dir = self.store_root / "crb-run" / LABEL / "results" / SLUG
        self.eval_dir.mkdir(parents=True)
        for subject in (BASE, CAND):
            for case in CASES:
                sandbox = self.store_root / "variance" / subject / case / "delegated"
                sandbox.mkdir(parents=True)
                for n in (1, 2, 3):
                    (sandbox / f"run-{n}.json").write_text("{}")

    def refusal(self, evals, *extra):
        with self.assertRaises(SystemExit) as cm:
            self.main(evals, *extra)
        return str(cm.exception.code)

    def test_a_stored_label_scores_as_a_workspace_label_and_names_the_store(self):
        code, out = self.main(evaluations(base=(4, 1, 1), cand=(3, 2, 1)), "--store")
        self.assertEqual(code, 1, out)
        self.assertEqual(self.line(out, "Mean F1:"), "Mean F1:         0.8000")
        self.assertEqual(self.line(out, "Mean F1:", 1), "Mean F1:         0.6667")
        runs_line = self.line(out, "Runs from:")
        self.assertIn("store", runs_line)
        self.assertIn(str((self.store_root / "variance").resolve()), runs_line)
        self.assertEqual(self.row()["runs_from"], "store")
        results.validate(self.row(), set(CASES))

    def test_stored_runs_are_never_joined_to_launcher_records(self):
        self.store_all()
        code, out = self.main(evaluations(), "--store")
        for arm in ("baseline", "candidate"):
            self.assertIsNone(self.row()["arms"][arm]["cost"])
            self.assertEqual(self.row()["arms"][arm]["cost_reason"], "stored-run")
            self.assertEqual(self.row()["arms"][arm]["versions"], ["unknown"])

    def test_a_stored_label_without_store_is_refused(self):
        self.assertIn("pass --store", self.refusal(evaluations()))

    def test_a_label_exported_from_the_store_needs_store(self):
        self.eval_dir = self.bench / "evals" / ".workspace" / "crb-run" / LABEL / "results" / SLUG
        (self.eval_dir.parent / "runs-from.txt").write_text("store\n")
        self.assertIn("pass --store", self.refusal(evaluations()))
        (self.eval_dir.parent / "runs-from.txt").write_text("workspace\n")
        self.assertIn("drop --store", self.refusal(evaluations(), "--store"))

    def test_store_needs_the_stored_runs(self):
        shutil.rmtree(self.store_root / "variance")
        self.assertIn("store", self.refusal(evaluations(), "--store"))

    def test_a_stored_label_s_rerun_points_at_a_workspace_label(self):
        evals = {}
        for case in CASES:
            # Every baseline run finds g1 and no candidate run does, at an equal F1, so the rule asks for a rerun.
            evals[f"https://example.com/pr/{case}#{case}"] = {
                **{f"{BASE}-run{n}": scored(4, 1, 1, found=("g1",)) for n in (1, 2, 3)},
                **{f"{CAND}-run{n}": scored(4, 1, 1) for n in (1, 2, 3)}}
        code, out = self.main(evals, "--store")
        self.assertEqual(code, 3, out)
        self.assertIn("This label scored stored runs, and a rerun scores only workspace runs", out)
        self.assertNotIn("score this label again with --json-out", out)

    def test_a_row_is_never_written_into_the_store(self):
        inside = self.store_root / "crb-run" / LABEL / "results-row.json"
        with self.assertRaises(SystemExit) as cm:
            self.main(evaluations(), "--store", "--json-out", str(inside), json_out=False)
        self.assertIn("store", str(cm.exception.code))
        self.assertFalse(inside.exists())

    def test_a_workspace_label_names_the_workspace_and_its_row_is_unchanged(self):
        self.eval_dir = self.bench / "evals" / ".workspace" / "crb-run" / LABEL / "results" / SLUG
        code, out = self.main(evaluations())
        self.assertEqual(code, 0, out)
        self.assertIn("workspace", self.line(out, "Runs from:"))
        self.assertNotIn("runs_from", self.row())


if __name__ == "__main__":
    unittest.main()
