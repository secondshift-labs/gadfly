"""bench/fetch.py: clone the bench data repository at the pinned commit, once."""
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
FETCH = REPO / "bench" / "fetch.py"


class FetchTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.origin = self.tmp / "origin"
        self.git = ["git", "-C", str(self.origin), "-c", "user.name=t", "-c", "user.email=t@t",
                    "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(self.origin)], check=True)
        (self.origin / "bench").mkdir()
        (self.origin / "bench" / "a.txt").write_text("one\n")
        subprocess.run(self.git + ["add", "-A"], check=True)
        subprocess.run(self.git + ["commit", "-q", "-m", "one"], check=True)
        self.pinned = self.head()
        (self.origin / "bench" / "a.txt").write_text("two\n")
        subprocess.run(self.git + ["commit", "-qam", "two"], check=True)
        self.root = self.tmp / "src"
        self.state = self.tmp / "state" / "workspace"

    def head(self):
        return subprocess.run(self.git + ["rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()

    def fetch(self, *extra, commit=None, repo=None):
        source = self.tmp / "source.json"
        source.write_text(json.dumps({"repo": repo or self.origin.as_uri(), "commit": commit or self.pinned}))
        return subprocess.run([sys.executable, str(FETCH), "--source", str(source), "--root", str(self.root),
                               "--state", str(self.state), *extra],
                              capture_output=True, text=True, timeout=60)

    def test_clones_the_pinned_commit_once(self):
        p = self.fetch()
        self.assertEqual(p.returncode, 0, p.stderr)
        out = Path(p.stdout.strip())
        self.assertEqual(out, self.root / self.pinned[:12])
        self.assertEqual((out / "bench" / "a.txt").read_text(), "one\n")
        again = self.fetch()
        self.assertEqual((again.returncode, again.stdout.strip()), (0, str(out)), again.stderr)
        self.assertEqual([p.name for p in self.root.iterdir()], [self.pinned[:12]])

    def fetched(self):
        p = self.fetch()
        self.assertEqual(p.returncode, 0, p.stderr)
        out = Path(p.stdout.strip())
        self.assertTrue(out.is_relative_to(self.root), out)
        return out

    def test_a_changed_copy_is_refused_not_overwritten(self):
        out = self.fetched()
        (out / "bench" / "a.txt").write_text("local\n")
        p = self.fetch()
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("local changes", p.stderr)
        self.assertEqual((out / "bench" / "a.txt").read_text(), "local\n")

    def test_the_workspace_lives_in_the_state_folder(self):
        # A new pin is a new copy, and the runs built before it are still the baseline's.
        out = self.fetched()
        workspace = out / "bench" / "evals" / ".workspace"
        self.assertTrue(workspace.is_symlink())
        self.assertEqual(workspace.resolve(), self.state.resolve())

    def test_built_checkouts_and_runs_do_not_refuse_the_copy(self):
        out = self.fetched()
        checkout = out / "bench" / "evals" / "corpus" / "checkouts" / "case-1"
        checkout.mkdir(parents=True)
        subprocess.run(["git", "init", "-q", str(checkout)], check=True)
        (out / "bench" / "evals" / ".workspace" / "variance").mkdir()
        p = self.fetch()
        self.assertEqual((p.returncode, p.stdout.strip()), (0, str(out)), p.stderr)

    def test_a_relative_state_folder_still_links(self):
        source = self.tmp / "source.json"
        source.write_text(json.dumps({"repo": self.origin.as_uri(), "commit": self.pinned}))
        p = subprocess.run([sys.executable, str(FETCH), "--source", str(source), "--root", str(self.root),
                            "--state", "state"], cwd=self.tmp, capture_output=True, text=True, timeout=60)
        self.assertEqual(p.returncode, 0, p.stderr)
        workspace = Path(p.stdout.strip()) / "bench" / "evals" / ".workspace"
        self.assertEqual(workspace.resolve(), (self.tmp / "state").resolve())

    def test_print_dir_names_the_copy_without_fetching(self):
        p = self.fetch("--print-dir")
        self.assertEqual((p.returncode, p.stdout.strip()), (0, str(self.root / self.pinned[:12])), p.stderr)
        self.assertFalse(self.root.exists())

    def test_a_bad_pin_is_refused(self):
        for commit, message in (("abc123", "full 40-character sha"), ("f" * 40, "failed")):
            with self.subTest(commit=commit):
                p = self.fetch(commit=commit)
                self.assertEqual(p.returncode, 2, p.stderr)
                self.assertIn(message, p.stderr)
        self.assertEqual([p.name for p in self.root.iterdir()] if self.root.exists() else [], [])

    def test_the_checked_in_pin_is_well_formed(self):
        source = json.loads((REPO / "bench" / "source.json").read_text())
        self.assertRegex(source["commit"], r"^[0-9a-f]{40}$")
        self.assertTrue(source["repo"].startswith("https://github.com/"))


if __name__ == "__main__":
    unittest.main()
