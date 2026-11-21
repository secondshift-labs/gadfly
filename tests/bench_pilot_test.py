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


STUB_RUN_VARIANCE = """
import json, os, pathlib


def completed_run(subject_id, case_id, arm, run_no, root=None):
    out = root / subject_id / case_id / arm
    try:
        record = json.loads((out / f"run-{run_no}.json").read_text())
    except (OSError, json.JSONDecodeError):
        return None
    if not (out / f"run-{run_no}.md").is_file() or record.get("exit") != 0 or record.get("findings") is None:
        return None
    return record


if __name__ == "__main__":
    pathlib.Path(os.environ["STUB_MARK"]).write_text("ran")
"""


# A stand-in for go, so that a test which reaches the build does not build gadfly.
STUB_GO = """#!/bin/sh
while [ "$#" -gt 1 ]; do
    if [ "$1" = "-o" ]; then
        printf '#!/bin/sh\\n' > "$2"
    fi
    shift
done
"""


class PilotTest(unittest.TestCase):
    """The checks that run before pilot.sh starts any review."""

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.bench = self.tmp / "bench"
        self.runs = self.tmp / "runs"
        # A run_variance.py that copies the harness's completed_run rule and records that it ran,
        # so a test can prove nothing launched.
        harness = self.bench / "evals" / "harness"
        harness.mkdir(parents=True)
        (harness / "run_variance.py").write_text(STUB_RUN_VARIANCE)
        corpus = self.bench / "evals" / "corpus"
        corpus.mkdir(parents=True)
        (corpus / "crb-pilot.json").write_text(json.dumps({"cases": [{"id": CASE}]}))
        (corpus / "crb-large.json").write_text(json.dumps({"cases": []}))
        self.mark = self.tmp / "ran"
        (self.tmp / "go").write_text(STUB_GO)
        (self.tmp / "go").chmod(0o755)

    def pilot(self, *args, **env):
        base = {"PATH": os.environ["PATH"], "HOME": str(self.tmp), "BENCH_DIR": str(self.bench),
                "GADFLY_BENCH_RUNS": str(self.runs), "STUB_MARK": str(self.mark),
                "CANDIDATE_CONFIG_DIR": str(self.tmp / "candidate"), "BENCH_GO": str(self.tmp / "go")}
        return subprocess.run(["bash", str(PILOT), *args], env=base | env,
                              capture_output=True, text=True, timeout=60)

    def store_run(self, run_no, cid=None, ok=True):
        d = self.bench / "evals" / ".workspace" / "variance" / (cid or candidate_id()) / CASE / "delegated"
        d.mkdir(parents=True, exist_ok=True)
        (d / f"run-{run_no}.json").write_text(json.dumps({"exit": 0 if ok else 1, "findings": []}))
        (d / f"run-{run_no}.md").write_text("review\n")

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

    def test_a_failed_earlier_run_counts_as_missing(self):
        self.store_run(1, ok=False)
        p = self.pilot(CASE, "2")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("run 1", p.stderr)
        self.assertFalse(self.mark.exists())

    def test_a_failed_stored_run_is_not_reported_as_stored(self):
        self.store_run(1, ok=False)
        p = self.pilot(CASE, "1")
        self.assertNotIn("already stored", p.stderr)

    def test_a_candidate_rev_is_refused(self):
        # pilot.sh reviews the checkout itself, so a rev's ID would label HEAD's results.
        p = self.pilot(CASE, "1", BENCH_CANDIDATE_REV="HEAD")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("BENCH_CANDIDATE_REV", p.stderr)
        self.assertFalse(self.mark.exists())

    def test_a_missing_harness_fails_loudly(self):
        p = self.pilot(CASE, "1", BENCH_DIR=str(self.tmp / "nowhere"))
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("no bench harness", p.stderr)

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


# A run_variance.py that stores a finished run, as the harness does after a review.
STUB_RUN_VARIANCE_STORES = STUB_RUN_VARIANCE.split('if __name__ == "__main__":')[0] + """
if __name__ == "__main__":
    import sys
    args = sys.argv[1:]
    def opt(name):
        return args[args.index(name) + 1]
    out = (pathlib.Path(__file__).resolve().parents[1] / ".workspace" / "variance" / opt("--subject")
           / opt("--case") / "delegated")
    out.mkdir(parents=True, exist_ok=True)
    (out / f"run-{opt('--runs')}.json").write_text(json.dumps({"exit": 0, "findings": []}))
    (out / f"run-{opt('--runs')}.md").write_text("review\\n")
    with open(os.environ["STUB_MARK"], "a") as mark:
        mark.write("ran\\n")
"""

# A stand-in for skill_call.py. It records how it was called, and can refuse either proof.
STUB_SKILL_CALL = """
import json, os, sys
with open(os.environ["STUB_SKILL_CALL_LOG"], "a") as log:
    log.write(json.dumps(sys.argv[1:]) + "\\n")
if os.environ.get("STUB_SKILL_FAIL"):
    sys.exit(1)
sys.exit(1 if "--guide-line" in sys.argv and os.environ.get("STUB_GUIDE_FAIL") else 0)
"""


class PilotRunTest(unittest.TestCase):
    """pilot.sh from the review to its end, in a repository of its own, against stand-ins."""

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.repo = self.tmp / "gadfly"
        shutil.copytree(REPO / "bench", self.repo / "bench", ignore=lambda *_: ["__pycache__"])
        # The repository's ignore rules come along, as in the tests of run.sh: a script of the bench that
        # imports another leaves a __pycache__ folder, and pilot.sh refuses a checkout with an untracked file.
        shutil.copy(REPO / ".gitignore", self.repo / ".gitignore")
        (self.repo / "bench" / "skill_call.py").write_text(STUB_SKILL_CALL)
        # The candidate's skills are stubs: their guides are in this folder, so the script builds a gadfly.
        (self.repo / "skill-guides").mkdir()
        (self.repo / "skill-guides" / "gadfly-review-local.md").write_text("# a guide\n")
        # config.py writes the settings of a folder that is logged in.
        (self.tmp / "candidate").mkdir()
        (self.tmp / "candidate" / ".credentials.json").write_text("{}")
        git = ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(self.repo)], check=True)
        subprocess.run(git + ["add", "-A"], check=True)
        subprocess.run(git + ["commit", "-q", "-m", "x"], check=True)
        self.sha = subprocess.run(git + ["rev-parse", "--short=12", "HEAD"],
                                  capture_output=True, text=True, check=True).stdout.strip()
        self.bench = self.tmp / "bench"
        harness = self.bench / "evals" / "harness"
        harness.mkdir(parents=True)
        (harness / "run_variance.py").write_text(STUB_RUN_VARIANCE_STORES)
        corpus = self.bench / "evals" / "corpus"
        corpus.mkdir(parents=True)
        (corpus / "crb-pilot.json").write_text(json.dumps({"cases": [{"id": CASE}]}))
        (corpus / "crb-large.json").write_text(json.dumps({"cases": []}))
        (self.tmp / "go").write_text(STUB_GO)
        (self.tmp / "go").chmod(0o755)
        self.stored = (self.bench / "evals" / ".workspace" / "variance" / f"gadfly-candidate-{self.sha}"
                       / CASE / "delegated")

    def pilot(self, **env):
        base = {"PATH": os.environ["PATH"], "HOME": str(self.tmp), "BENCH_DIR": str(self.bench),
                "GADFLY_BENCH_RUNS": str(self.tmp / "runs"), "STUB_MARK": str(self.tmp / "ran"),
                "CANDIDATE_CONFIG_DIR": str(self.tmp / "candidate"), "BENCH_GO": str(self.tmp / "go"),
                "STUB_SKILL_CALL_LOG": str(self.tmp / "skill_call.jsonl")}
        return subprocess.run(["bash", str(self.repo / "bench" / "pilot.sh"), CASE, "1"], env=base | env,
                              capture_output=True, text=True, timeout=60)

    def reviews(self):
        mark = self.tmp / "ran"
        return len(mark.read_text().splitlines()) if mark.exists() else 0

    def assert_set_aside(self, times=1):
        # Each time gives the two files a name of its own, so an earlier pair stays.
        names = sorted(f.name for f in self.stored.iterdir())
        self.assertEqual(len(names), 2 * times, names)
        for name in names:
            self.assertRegex(name, r"^run-1\.(json|md)\.rejected-\d+-\d+$")
        self.assertEqual(len({name.split(".rejected-")[1] for name in names}), times, names)

    def test_a_run_that_read_another_guide_is_set_aside(self):
        p = self.pilot(STUB_GUIDE_FAIL="1")
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("read its guide from the gadfly that this script built", p.stderr)
        self.assertIn("set aside", p.stderr)
        self.assert_set_aside()
        # The second proof asks for the line of the binary that the script built from this commit.
        calls = [json.loads(line) for line in (self.tmp / "skill_call.jsonl").read_text().splitlines()]
        self.assertEqual(len(calls), 2, calls)
        self.assertNotIn("--guide-line", calls[0])
        self.assertEqual(calls[1][calls[1].index("--guide-line") + 1],
                         f"<!-- end of the guide gadfly-review-local, from gadfly bench-{self.sha} -->")
        # A second call does not take the run for a stored one: it reviews again.
        again = self.pilot(STUB_GUIDE_FAIL="1")
        self.assertNotIn("already stored", again.stderr)
        self.assertEqual(self.reviews(), 2)
        self.assert_set_aside(times=2)

    def test_a_run_that_did_not_load_the_skill_is_set_aside(self):
        p = self.pilot(STUB_SKILL_FAIL="1")
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("no run in this window loaded the gadfly skill", p.stderr)
        self.assert_set_aside()

    def test_a_run_that_passes_both_proofs_stays_stored(self):
        p = self.pilot()
        # The stand-ins keep no usage record, so the last step finds no line. The run itself is kept.
        self.assertNotIn("set aside", p.stderr)
        self.assertEqual(sorted(f.name for f in self.stored.iterdir()), ["run-1.json", "run-1.md"])
        self.assertIn("already stored", self.pilot().stderr)


if __name__ == "__main__":
    unittest.main()
