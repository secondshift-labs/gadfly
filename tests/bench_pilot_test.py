import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
PILOT = REPO / "bench" / "pilot.sh"
CASE = "cal-com-11059"


def candidate_id():
    return "gadfly-candidate-" + subprocess.run(
        ["git", "-C", str(REPO), "rev-parse", "--short=12", "HEAD"],
        capture_output=True, text=True, check=True).stdout.strip()


class PilotTest(unittest.TestCase):
    """The checks that run before pilot.sh starts any review."""

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.bench = self.tmp / "bench"
        self.runs = self.tmp / "runs"
        # A run_variance.py that records that it ran, so a test can prove nothing launched.
        harness = self.bench / "evals" / "harness"
        harness.mkdir(parents=True)
        (harness / "run_variance.py").write_text(
            "import os, pathlib\npathlib.Path(os.environ['STUB_MARK']).write_text('ran')\n")
        corpus = self.bench / "evals" / "corpus"
        corpus.mkdir(parents=True)
        (corpus / "crb-pilot.json").write_text(json.dumps({"cases": [{"id": CASE}]}))
        (corpus / "crb-large.json").write_text(json.dumps({"cases": []}))
        self.mark = self.tmp / "ran"

    def pilot(self, *args, **env):
        base = {"PATH": os.environ["PATH"], "HOME": str(self.tmp), "BENCH_DIR": str(self.bench),
                "GADFLY_BENCH_RUNS": str(self.runs), "STUB_MARK": str(self.mark),
                "CANDIDATE_CONFIG_DIR": str(self.tmp / "candidate")}
        return subprocess.run(["bash", str(PILOT), *args], env=base | env,
                              capture_output=True, text=True, timeout=60)

    def store_run(self, run_no, cid=None):
        d = self.bench / "evals" / ".workspace" / "variance" / (cid or candidate_id()) / CASE / "delegated"
        d.mkdir(parents=True, exist_ok=True)
        (d / f"run-{run_no}.json").write_text("{}")

    def test_refuses_the_primary_config_folder(self):
        primary = self.tmp / ".claude"
        primary.mkdir()
        p = self.pilot(CASE, "1", CANDIDATE_CONFIG_DIR=str(primary))
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("primary Claude config folder", p.stderr)
        self.assertFalse((primary / "settings.json").exists())
        self.assertFalse(self.mark.exists())

    def test_refuses_the_primary_config_folder_through_a_symlink(self):
        primary = self.tmp / ".claude"
        primary.mkdir()
        (self.tmp / "link").symlink_to(primary)
        p = self.pilot(CASE, "1", CANDIDATE_CONFIG_DIR=str(self.tmp / "link"))
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("primary Claude config folder", p.stderr)

    def test_refuses_a_run_whose_earlier_runs_are_missing(self):
        self.store_run(1)
        p = self.pilot(CASE, "3")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("run 2", p.stderr)
        self.assertFalse(self.mark.exists())

    def test_the_team_prompt_keys_its_own_runs(self):
        # Run 1 exists for the single-prompt ID only, so a team run 2 lacks its run 1.
        self.store_run(1)
        p = self.pilot(CASE, "2", BENCH_PROMPT="team")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn(candidate_id() + "_team", p.stderr)

    def test_a_stored_run_is_reported_without_a_new_review(self):
        self.store_run(1)
        p = self.pilot(CASE, "1")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("already stored", p.stderr)
        self.assertIn("no usage record", p.stderr)
        self.assertFalse(self.mark.exists())


if __name__ == "__main__":
    unittest.main()
