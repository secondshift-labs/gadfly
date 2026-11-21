"""bench/prepare.py: build the CRB clone and the case checkouts a first run reads."""
import json
import subprocess
import sys
import tempfile
import textwrap
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
PREPARE = REPO / "bench" / "prepare.py"

# Stand-ins for the harness modules: each records its calls in a log next to the bench copy.
CRB = '''
import json
from pathlib import Path
REPO = Path(__file__).resolve().parents[2]
CHECKOUTS = REPO / "evals" / "corpus" / "checkouts"
LOG = REPO.parent / "calls.jsonl"
def clone():
    with LOG.open("a") as f:
        f.write(json.dumps(["clone"]) + "\\n")
    return REPO / "evals" / ".workspace" / "crb"
'''
CORPUS = '''
import json
from pathlib import Path
LOG = Path(__file__).resolve().parents[3] / "calls.jsonl"
def load_manifest(path):
    return json.loads(Path(path).read_text())["cases"]
def materialize(case, dest):
    with LOG.open("a") as f:
        f.write(json.dumps(["materialize", case["id"], str(dest)]) + "\\n")
    (Path(dest) / ".git").mkdir(parents=True)
    return Path(dest)
'''


def git(*args):
    subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null",
                    *args], check=True, capture_output=True)


class PrepareTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        # The harness resolves its own path, and on macOS /var is a link to /private/var.
        self.tmp = Path(tmp.name).resolve()
        self.bench = self.tmp / "copy" / "bench"
        harness = self.bench / "evals" / "harness"
        harness.mkdir(parents=True)
        (harness / "crb.py").write_text(CRB)
        (harness / "corpus.py").write_text(CORPUS)
        corpus = self.bench / "evals" / "corpus"
        corpus.mkdir()
        (corpus / "crb-pilot.json").write_text(json.dumps(
            {"cases": [{"id": "cal-com-1", "mode": "pr"}, {"id": "sentry-2", "mode": "pr"}]}))
        (corpus / "crb-large.json").write_text(json.dumps(
            {"cases": [{"id": "sentry-2-pad", "mode": "padded"}, {"id": "greptile-3", "mode": "pr"}]}))
        self.checkouts = corpus / "checkouts"

    def prepare(self, *cases):
        cases_file = self.tmp / "cases.txt"
        # No final newline, to check that the last case still counts.
        cases_file.write_text("\n".join(cases))
        return subprocess.run([sys.executable, str(PREPARE), "--bench-dir", str(self.bench),
                               "--cases", str(cases_file)], capture_output=True, text=True, timeout=60)

    def calls(self):
        log = self.tmp / "copy" / "calls.jsonl"
        return [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []

    def test_clones_crb_then_builds_each_pr_case(self):
        p = self.prepare("cal-com-1", "greptile-3")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(self.calls(), [["clone"],
                                        ["materialize", "cal-com-1", str(self.checkouts / "cal-com-1")],
                                        ["materialize", "greptile-3", str(self.checkouts / "greptile-3")]])
        self.assertIn(f"cal-com-1: {self.checkouts / 'cal-com-1'}", p.stdout)

    def test_a_padded_case_without_a_checkout_is_refused_by_name(self):
        p = self.prepare("cal-com-1", "sentry-2-pad")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("sentry-2-pad", p.stderr)
        self.assertIn("pad_cases.py", p.stderr)
        self.assertNotIn("sentry-2-pad", [c[1] for c in self.calls() if c[0] == "materialize"])
        self.assertFalse((self.checkouts / "sentry-2-pad").exists())

    def test_a_padded_checkout_with_both_branches_is_kept(self):
        dest = self.checkouts / "sentry-2-pad"
        dest.mkdir(parents=True)
        git("init", "-q", "-b", "eval-case", str(dest))
        (dest / "a.txt").write_text("a\n")
        git("-C", str(dest), "add", "-A")
        git("-C", str(dest), "commit", "-q", "-m", "a")
        git("-C", str(dest), "branch", "base")
        p = self.prepare("sentry-2-pad")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn(f"sentry-2-pad: kept {dest}", p.stdout)

    def test_a_padded_checkout_left_empty_is_refused(self):
        # A failed build leaves a repository with no branches, which the harness accepts.
        dest = self.checkouts / "sentry-2-pad"
        dest.mkdir(parents=True)
        git("init", "-q", str(dest))
        p = self.prepare("sentry-2-pad")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("sentry-2-pad", p.stderr)

    def test_a_case_in_no_manifest_is_refused_before_any_build(self):
        p = self.prepare("cal-com-1", "nope-9")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("nope-9", p.stderr)
        self.assertEqual(self.calls(), [])


if __name__ == "__main__":
    unittest.main()
