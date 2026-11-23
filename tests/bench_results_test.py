import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
RESULTS = REPO / "bench" / "results.py"


def row(label="gadfly-bench-20261117-215501", date="2026-11-17", **over):
    arm = {"subject": "gadfly-baseline-x", "model": None, "model_reason": "harness-default",
           "prompt": "single", "versions": ["unknown"], "per_run_f1": [0.34, 0.35, 0.34],
           "mean_f1": 0.343, "sd_f1": 0.005, "precision": 0.2, "recall": 0.6, "findings_per_run": 13.0,
           "cost": None, "cost_reason": "predates-run-store"}
    r = {"schema": 1, "label": label, "date": date,
         "judge": {"model": "claude-opus-4-5-20251101", "transport": "cli"},
         "cases_file": "cases.txt", "case_count": 1,
         "arms": {"baseline": arm, "candidate": {**arm, "subject": "gadfly-candidate-abc", "mean_f1": 0.361}},
         "verdict": "PASS", "threshold": 0.338, "lost_findings": [], "delta_f1": 0.018,
         "delta_cost": None, "delta_cost_reason": "cost-unknown",
         "image_id": None, "image_id_reason": "host-run",
         "gadfly_commit": None, "gadfly_commit_reason": "not-recorded",
         "cases": {"cal-com-10600": {"baseline": [{"tp": 1, "fp": 2, "fn": 0, "cost": None,
                                                    "cost_reason": "predates-run-store"}] * 3,
                                     "candidate": [{"tp": 1, "fp": 1, "fn": 0, "cost": 0.5}] * 3}}}
    r.update(over)
    return r


class ResultsCase(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.ledger = self.tmp / "results.jsonl"
        self.view = self.tmp / "RESULTS.md"
        self.cases = self.tmp / "cases.txt"
        self.ledger.write_text("")
        self.cases.write_text("cal-com-10600\ngrafana-79265\n")
        self.results("render")

    def results(self, *args):
        return subprocess.run([sys.executable, str(RESULTS), *args, "--ledger", str(self.ledger),
                               "--view", str(self.view), "--cases", str(self.cases)],
                              capture_output=True, text=True, timeout=60)

    def label_dir(self, r, name=None):
        d = self.tmp / (name or r["label"])
        d.mkdir()
        (d / "results-row.json").write_text(json.dumps(r))
        return d

    def rows(self):
        return [json.loads(line) for line in self.ledger.read_text().splitlines()]


class TestRecord(ResultsCase):
    def test_records_a_label_and_renders_the_view(self):
        p = self.results("record", str(self.label_dir(row())))
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual([r["label"] for r in self.rows()], ["gadfly-bench-20261117-215501"])
        view = self.view.read_text()
        self.assertIn("gadfly-bench-20261117-215501", view)
        self.assertIn("+0.0180", view)
        self.assertIn("cost-unknown", view)
        self.assertEqual(self.results("check").returncode, 0)

    def test_accepts_a_row_file(self):
        f = self.tmp / "row.json"
        f.write_text(json.dumps(row()))
        p = self.results("record", str(f))
        self.assertEqual(p.returncode, 0, p.stderr)

    def test_newest_row_first_and_past_rows_unchanged(self):
        self.results("record", str(self.label_dir(row())))
        first = self.ledger.read_text()
        p = self.results("record", str(self.label_dir(row(label="gadfly-bench-20261120-010101",
                                                          date="2026-11-20"))))
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertTrue(self.ledger.read_text().startswith(first))
        view = self.view.read_text()
        self.assertLess(view.index("20261120-010101"), view.index("20261117-215501"))

    def test_a_duplicate_label_is_refused(self):
        self.results("record", str(self.label_dir(row())))
        before = self.ledger.read_text()
        f = self.tmp / "again.json"
        f.write_text(json.dumps(row()))
        p = self.results("record", str(f))
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("already recorded", p.stderr)
        self.assertEqual(self.ledger.read_text(), before)

    def test_an_unknown_case_is_refused(self):
        r = row()
        r["cases"]["work-repo-1"] = r["cases"]["cal-com-10600"]
        p = self.results("record", str(self.label_dir(r)))
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("work-repo-1", p.stderr)
        self.assertEqual(self.ledger.read_text(), "")

    def test_a_row_missing_a_field_is_refused(self):
        for field in ("label", "verdict", "arms", "cases", "image_id", "gadfly_commit"):
            with self.subTest(field=field):
                r = row()
                del r[field]
                f = self.tmp / f"{field}.json"
                f.write_text(json.dumps(r))
                p = self.results("record", str(f))
                self.assertEqual(p.returncode, 2, p.stderr)
                self.assertIn(field, p.stderr)
        self.assertEqual(self.ledger.read_text(), "")

    def test_a_null_needs_its_reason(self):
        r = row()
        del r["image_id_reason"]
        f = self.tmp / "row.json"
        f.write_text(json.dumps(r))
        p = self.results("record", str(f))
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("image_id is null without image_id_reason", p.stderr)

    def test_a_nested_null_needs_its_reason(self):
        r = row()
        del r["arms"]["candidate"]["cost_reason"]
        f = self.tmp / "row.json"
        f.write_text(json.dumps(r))
        p = self.results("record", str(f))
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("arms.candidate.cost is null without cost_reason", p.stderr)

    def test_a_wrong_schema_is_refused(self):
        f = self.tmp / "row.json"
        f.write_text(json.dumps(row(schema=2)))
        p = self.results("record", str(f))
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("schema", p.stderr)


class TestCheck(ResultsCase):
    def test_an_empty_ledger_renders_and_checks(self):
        self.assertEqual(self.results("check").returncode, 0)
        self.assertIn("No runs are recorded yet.", self.view.read_text())

    def test_a_hand_edit_fails_the_check(self):
        self.view.write_text(self.view.read_text() + "edited\n")
        p = self.results("check")
        self.assertEqual(p.returncode, 1)
        self.assertIn("results.py render", p.stderr)

    def test_a_ledger_row_added_by_hand_fails_the_check(self):
        with self.ledger.open("a") as f:
            f.write(json.dumps(row()) + "\n")
        self.assertEqual(self.results("check").returncode, 1)


def scored(*runs):
    return [{"tp": tp, "fp": fp, "fn": fn, "cost": cost} for tp, fp, fn, cost in runs]


def readme_row(**over):
    r = row(label="gadfly-bench-20261121-223918", date="2026-11-21", case_count=2,
            cases_file="cases-pilot.txt", gadfly_commit="88bcb7762b2384fd968a033dfce904d650cdd7e7")
    r.pop("gadfly_commit_reason")
    r["cases"] = {"cal-com-10600": {"baseline": [], "candidate": scored((2, 2, 0, 1.0), (1, 1, 1, 2.0),
                                                                        (2, 0, 0, 1.5))},
                  "grafana-79265": {"baseline": [], "candidate": scored((0, 2, 2, 1.0), (1, 1, 1, 1.0),
                                                                        (2, 2, 0, 0.5))}}
    r.update(over)
    return r


BEGIN = "<!-- bench-results label=gadfly-bench-20261121-223918 release=v3.4.0 -->"


class TestReadme(ResultsCase):
    def setUp(self):
        super().setUp()
        self.readme_file = self.tmp / "README.md"
        self.readme_file.write_text(f"# x\n\n## Benchmark\n\n{BEGIN}\nold\n<!-- /bench-results -->\n\n## Next\n")
        self.ledger.write_text(json.dumps(readme_row()) + "\n")

    def readme(self, *args):
        return subprocess.run([sys.executable, str(RESULTS), "readme", *args, "--ledger", str(self.ledger),
                               "--readme", str(self.readme_file)], capture_output=True, text=True, timeout=60)

    def test_renders_the_candidate_figures_from_the_marked_label(self):
        p = self.readme()
        self.assertEqual(p.returncode, 0, p.stderr)
        text = self.readme_file.read_text()
        self.assertTrue(text.startswith(f"# x\n\n## Benchmark\n\n{BEGIN}\n"))
        self.assertTrue(text.endswith("<!-- /bench-results -->\n\n## Next\n"))
        self.assertNotIn("old\n", text)
        for line in ("| F1 | 0.56 | 0.25 |", "| Precision | 0.50 | 0.17 |", "| Recall | 0.67 | 0.29 |",
                     "| Cost per review | $1.17 | $0.29 |"):
            self.assertIn(line, text)
        for fact in ("2026-11-21", "v3.4.0", "`88bcb7762b23`", "`gadfly-bench-20261121-223918`",
                     "`bench/cases-pilot.txt`", "2 cases", "3 times", "`claude-opus-4-5-20251101`",
                     "(bench/RESULTS.md)"):
            self.assertIn(fact, text)

    def test_a_commit_picks_its_newest_row_and_rewrites_the_marker(self):
        newer = readme_row(label="gadfly-bench-20261122-010101", date="2026-11-22")
        with self.ledger.open("a") as f:
            f.write(json.dumps(newer) + "\n")
        p = self.readme("--commit", "88bcb7762b23", "--release", "v3.4.1")
        self.assertEqual(p.returncode, 0, p.stderr)
        text = self.readme_file.read_text()
        self.assertIn("<!-- bench-results label=gadfly-bench-20261122-010101 release=v3.4.1 -->", text)
        self.assertIn("2026-11-22", text)

    def test_a_new_row_needs_its_release(self):
        p = self.readme("--label", "gadfly-bench-20261121-223918")
        self.assertEqual(p.returncode, 2)
        self.assertIn("--release", p.stderr)

    def test_an_unknown_commit_is_refused(self):
        p = self.readme("--commit", "deadbeef", "--release", "v9")
        self.assertEqual(p.returncode, 2)
        self.assertIn("deadbeef", p.stderr)

    def test_missing_markers_are_refused(self):
        self.readme_file.write_text("# x\n")
        p = self.readme()
        self.assertEqual(p.returncode, 2)
        self.assertIn("bench-results", p.stderr)

    def test_an_unscored_run_is_refused(self):
        r = readme_row()
        r["cases"]["grafana-79265"]["candidate"][1] = {"unscored_reason": "not-scored", "cost": 1.0}
        self.ledger.write_text(json.dumps(r) + "\n")
        p = self.readme()
        self.assertEqual(p.returncode, 2)
        self.assertIn("grafana-79265", p.stderr)

    def test_an_unknown_cost_is_refused(self):
        r = readme_row()
        r["cases"]["grafana-79265"]["candidate"][0].update(cost=None, cost_reason="no-launcher-record")
        self.ledger.write_text(json.dumps(r) + "\n")
        p = self.readme()
        self.assertEqual(p.returncode, 2)
        self.assertIn("cost", p.stderr)


class TestCommittedReadme(unittest.TestCase):
    def test_the_readme_block_matches_the_ledger(self):
        with tempfile.TemporaryDirectory() as tmp:
            copy = Path(tmp) / "README.md"
            copy.write_text((REPO / "README.md").read_text())
            p = subprocess.run([sys.executable, str(RESULTS), "readme", "--readme", str(copy)],
                               capture_output=True, text=True, timeout=60)
            self.assertEqual(p.returncode, 0, p.stderr)
            self.assertEqual(copy.read_text(), (REPO / "README.md").read_text(),
                             "README.md is out of date with bench/results.jsonl; run bench/results.py readme")


if __name__ == "__main__":
    unittest.main()
