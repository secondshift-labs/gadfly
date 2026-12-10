"""Tests for scripts/check_commit_msg.py."""

import importlib.util
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location(
    "check_commit_msg", Path(__file__).resolve().parent.parent / "scripts" / "check_commit_msg.py")
MOD = importlib.util.module_from_spec(spec)
spec.loader.exec_module(MOD)


class TestCommitMsg(unittest.TestCase):
    def test_accepts(self):
        for s in ("feat: add a lens", "fix(bench): leave empty runs out", "feat(skills)!: drop the old flag",
                  "chore(main): release 3.2.0", "docs: name `gadfly@gadfly` in the readme",
                  "fixup! feat: add a lens", "Merge branch 'x'"):
            self.assertEqual(MOD.problems(s), [], s)

    def test_refuses(self):
        for s in ("release 3.1.0", "Feat: add a lens", "feat: Add a lens", "feature: add a lens",
                  "feat:add a lens", "feat(Bench): add", "feat: add a lens.", "feat: " + "a" * 70):
            self.assertTrue(MOD.problems(s), s)

    def test_a_title_gets_no_exemption(self):
        # A pull request title becomes a squash commit's subject, and release-please skips a fixup! or Merge subject.
        for s in ("fixup! feat: add a lens", "squash! fix: x", "amend! fix: x", "Merge branch 'x'"):
            self.assertTrue(MOD.problems(s, title=True), s)
        self.assertEqual(MOD.problems("feat(routing): give each review a risk verdict", title=True), [])

    def test_main_reads_a_title_with_the_flag(self):
        import tempfile
        with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False) as f:
            f.write("fixup! feat: add a lens\n")
        self.assertEqual(MOD.main(["check_commit_msg.py", f.name]), 0)
        self.assertEqual(MOD.main(["check_commit_msg.py", "--title", f.name]), 1)
        Path(f.name).unlink()

    def test_subject_skips_comments_and_blank_lines(self):
        self.assertEqual(MOD.subject_of("# comment\n\nfix: x\n\nbody\n"), "fix: x")


if __name__ == "__main__":
    unittest.main()
