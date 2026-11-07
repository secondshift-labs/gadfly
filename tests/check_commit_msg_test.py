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

    def test_subject_skips_comments_and_blank_lines(self):
        self.assertEqual(MOD.subject_of("# comment\n\nfix: x\n\nbody\n"), "fix: x")


if __name__ == "__main__":
    unittest.main()
