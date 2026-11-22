"""bench/export.py: which folder a label's runs are read from."""
import contextlib
import importlib.util
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
BENCH = REPO / "bench"

spec = importlib.util.spec_from_file_location("export", BENCH / "export.py")
export = importlib.util.module_from_spec(spec)
spec.loader.exec_module(export)

BASE = "gadfly-baseline-0123456"
CAND = "gadfly-candidate-0123456789ab"
CASE = "cal-com-10600"
LABEL = "gadfly-rejudge-20261121-0123456"

# Stand-ins for the bench harness modules that export.py imports from the copy.
CORPUS = "import json\ndef load_manifest(path):\n    return json.load(open(path))\n"
CRB = "def golden_comments(manifest):\n    return {}\n"


class ExportCase(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.bench = self.tmp / "bench"
        harness = self.bench / "evals" / "harness"
        harness.mkdir(parents=True)
        (harness / "corpus.py").write_text(CORPUS)
        (harness / "crb.py").write_text(CRB)
        (self.bench / "evals" / "corpus").mkdir()
        (self.bench / "evals" / "corpus" / "crb-pilot.json").write_text(json.dumps(
            [{"id": CASE, "golden_url": f"https://example.com/pr/{CASE}"}]))
        self.workspace = self.bench / "evals" / ".workspace"
        self.store_root = self.tmp / "store"
        self.cases = self.tmp / "cases.txt"
        self.cases.write_text(CASE + "\n")
        for mod in ("corpus", "crb"):
            self.addCleanup(sys.modules.pop, mod, None)

    def run_record(self, root, subject, title):
        sandbox = root / "variance" / subject / CASE / "delegated"
        sandbox.mkdir(parents=True, exist_ok=True)
        for n in (1, 2, 3):
            (sandbox / f"run-{n}.json").write_text(json.dumps({"findings": [{"title": title}]}))

    def main(self, *extra):
        argv = ["export.py", "--bench-dir", str(self.bench), "--gadfly-dir", str(REPO), "--label", LABEL,
                "--cases", str(self.cases), "--baseline-id", BASE, "--candidate-id", CAND, *extra]
        old, sys.argv = sys.argv, argv
        try:
            with contextlib.redirect_stderr(io.StringIO()):
                return export.main()
        finally:
            sys.argv = old

    def results(self):
        return self.workspace / "crb-run" / LABEL / "results"

    def titles(self):
        data = json.loads((self.results() / "benchmark_data.json").read_text())
        return {r["review_comments"][0]["body"] for entry in data.values() for r in entry["reviews"]}


class TestRunsFrom(ExportCase):
    def test_the_workspace_is_the_default_and_is_named(self):
        for subject in (BASE, CAND):
            self.run_record(self.workspace, subject, "workspace finding")
            self.run_record(self.store_root, subject, "stored finding")
        self.assertEqual(self.main(), 0)
        self.assertEqual(self.titles(), {"workspace finding"})
        self.assertEqual((self.results() / "runs-from.txt").read_text(), "workspace\n")

    def test_store_reads_only_the_stored_runs_and_writes_the_label_to_the_workspace(self):
        for subject in (BASE, CAND):
            self.run_record(self.workspace, subject, "workspace finding")
            self.run_record(self.store_root, subject, "stored finding")
        before = sorted(p for p in self.store_root.rglob("*"))
        self.assertEqual(self.main("--store"), 0)
        self.assertEqual(self.titles(), {"stored finding"})
        self.assertEqual((self.results() / "runs-from.txt").read_text(), "store\n")
        self.assertEqual(sorted(p for p in self.store_root.rglob("*")), before)

    def test_store_needs_the_stored_runs(self):
        with self.assertRaises(SystemExit) as cm:
            self.main("--store")
        self.assertIn("store", str(cm.exception.code))

    def test_a_rerun_never_reads_the_store(self):
        self.run_record(self.store_root, CAND, "stored finding")
        with self.assertRaises(SystemExit) as cm:
            self.main("--store", "--rerun")
        self.assertIn("--rerun", str(cm.exception.code))


if __name__ == "__main__":
    unittest.main()
