"""Tests for bench/quota.py, the weekly-quota reading behind BENCH_QUOTA_STOP."""
import importlib.util
import io
import json
import os
import tempfile
import shutil
import time
import unittest
from contextlib import redirect_stdout
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
QUOTA = REPO / "bench" / "quota.py"

spec = importlib.util.spec_from_file_location("quota", QUOTA)
quota = importlib.util.module_from_spec(spec)
spec.loader.exec_module(quota)

NOW = 1_800_000_000
FUTURE = NOW + 3 * 86400


def rate_event(utilization, resets_at=FUTURE):
    return {"type": "rate_limit_event",
            "rate_limit_info": {"unifiedWindows": {"seven_day": {"utilization": utilization,
                                                                 "resetsAt": resets_at}}}}


class QuotaCase(unittest.TestCase):
    def setUp(self):
        self.runs = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.runs, ignore_errors=True)

    def events(self, name, *items, age=0):
        path = self.runs / f"{name}.events.jsonl"
        lines = [{"type": "system", "subtype": "init"}, *items, {"type": "result"}]
        path.write_text("".join(json.dumps(i) + "\n" for i in lines))
        os.utime(path, (NOW - age, NOW - age))
        return path


class TestReading(QuotaCase):
    def test_takes_the_highest_fresh_reading(self):
        self.events("a", rate_event(0.41), rate_event(0.43), age=30)
        self.events("b", rate_event(0.42), age=5)
        self.assertEqual(quota.reading(self.runs, now=NOW), 0.43)

    def test_ignores_a_file_older_than_the_limit(self):
        self.events("old", rate_event(0.95), age=11 * 60)
        self.events("new", rate_event(0.40), age=60)
        self.assertEqual(quota.reading(self.runs, now=NOW), 0.40)

    def test_ignores_a_window_that_has_reset(self):
        self.events("a", rate_event(0.95, resets_at=NOW - 1), rate_event(0.02, resets_at=FUTURE))
        self.assertEqual(quota.reading(self.runs, now=NOW), 0.02)

    def test_none_without_a_fresh_reading(self):
        self.events("old", rate_event(0.95), age=3600)
        self.events("quiet", age=0)
        self.assertIsNone(quota.reading(self.runs, now=NOW))
        self.assertIsNone(quota.reading(self.runs / "absent", now=NOW))

    def test_a_partial_last_line_is_skipped(self):
        path = self.events("live", rate_event(0.5))
        with path.open("a") as f:
            f.write('{"type": "rate_limit_ev')
        os.utime(path, (NOW, NOW))
        self.assertEqual(quota.reading(self.runs, now=NOW), 0.5)


class TestCheck(QuotaCase):
    def check(self, limit):
        out = io.StringIO()
        with redirect_stdout(out):
            code = quota.main(["check", "--runs-dir", str(self.runs), "--limit", str(limit),
                               "--now", str(NOW)])
        return code, out.getvalue()

    def test_reached(self):
        self.events("a", rate_event(0.80))
        code, out = self.check(0.80)
        self.assertEqual(code, 0)
        self.assertIn("0.80", out)

    def test_below(self):
        self.events("a", rate_event(0.79))
        self.assertEqual(self.check(0.80)[0], 1)

    def test_unknown_never_stops(self):
        self.assertEqual(self.check(0.10), (1, "weekly: unknown\n"))


class TestMissing(unittest.TestCase):
    def setUp(self):
        self.bench = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.bench, ignore_errors=True)
        harness = self.bench / "evals" / "harness"
        harness.mkdir(parents=True)
        # The real harness counts a run as done by its own rule. This stand-in counts a .json file.
        (harness / "run_variance.py").write_text(
            "def completed_run(subject_id, case_id, arm, run_no, root=None):\n"
            "    return (root / subject_id / case_id / arm / f'run-{run_no}.json').is_file() or None\n")
        done = self.bench / "evals" / ".workspace" / "variance" / "subj-a" / "case-1" / "delegated"
        done.mkdir(parents=True)
        (done / "run-1.json").write_text("{}")
        (done / "run-3.json").write_text("{}")

    def test_lists_the_runs_skip_complete_would_run(self):
        out = io.StringIO()
        with redirect_stdout(out):
            code = quota.main(["missing", "--bench-dir", str(self.bench), "--runs", "3",
                               "--subject", "subj-a", "--subject", "subj-b",
                               "--case", "case-1", "--case", "case-2"])
        self.assertEqual(code, 0)
        self.assertEqual(out.getvalue().splitlines(), [
            "10 runs missing:",
            "  subj-a case-1: run 2",
            "  subj-a case-2: runs 1, 2, 3",
            "  subj-b case-1: runs 1, 2, 3",
            "  subj-b case-2: runs 1, 2, 3",
        ])


if __name__ == "__main__":
    unittest.main()
