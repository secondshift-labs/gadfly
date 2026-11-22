"""Tests for scripts/release_gate.py against throwaway git repositories."""

import importlib.util
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("release_gate", REPO / "scripts" / "release_gate.py")
MOD = importlib.util.module_from_spec(spec)
spec.loader.exec_module(MOD)

SKILL = "---\nname: alpha\nversion: {v} # x-release-please-version\n---\n\n# alpha\n\n{body}\n"


class Repo:
    def __init__(self):
        self.root = Path(tempfile.mkdtemp())
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.email", "test@example.com")
        self.git("config", "user.name", "test")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "tag.gpgsign", "false")

    def git(self, *args):
        return subprocess.run(["git", "-C", str(self.root), *args], check=True,
                              capture_output=True, text=True).stdout.strip()

    def write(self, rel, text):
        p = self.root / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text)

    def commit(self, message):
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)
        return self.git("rev-parse", "HEAD")

    def release_files(self, version, body="Review the code."):
        self.write(".release-please-manifest.json", f'{{\n  ".": "{version}"\n}}\n')
        self.write("package.json", f'{{\n  "name": "gadfly",\n  "version": "{version}"\n}}\n')
        self.write("skills/alpha/SKILL.md", SKILL.format(v=version, body=body))

    def record(self, sha, label="gadfly-bench-20261107-120000"):
        path = self.root / "bench" / "passes.txt"
        old = path.read_text() if path.exists() else "# sha date label PASS notes\n"
        self.write("bench/passes.txt", old + f"{sha} 2026-11-07 {label} PASS F1 0.35 >= 0.33\n")

    def gate(self, ref="HEAD"):
        return MOD.gate(str(self.root), ref)


def released_repo():
    """A repo whose 1.0.0 is tagged, with one method commit after it."""
    r = Repo()
    r.release_files("1.0.0")
    r.commit("chore: release 1.0.0")
    r.git("tag", "v1.0.0")
    r.write("skills/alpha/SKILL.md", SKILL.format(v="1.0.0", body="Review the code twice."))
    benched = r.commit("feat: review twice")
    return r, benched


def release(r, version="1.1.0", body="Review the code twice."):
    r.release_files(version, body=body)
    return r.commit(f"chore(main): release {version}")


class TestGate(unittest.TestCase):
    def test_no_pending_release_passes(self):
        r, _ = released_repo()
        code, msg = r.gate()
        self.assertEqual(code, 0, msg)
        self.assertIn("no release pending", msg)

    def test_pending_without_passes_file_refuses(self):
        r, _ = released_repo()
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("bench/passes.txt", msg)

    def test_pass_on_benched_commit_covers_version_bump(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 0, msg)
        self.assertIn(benched[:12], msg)

    def test_record_added_after_release_commit_counts(self):
        r, benched = released_repo()
        release(r)
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        code, msg = r.gate()
        self.assertEqual(code, 0, msg)
        self.assertIn(benched[:12], msg)

    def test_method_change_after_benched_commit_refuses(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        release(r, body="Review the code three times.")
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("three times", msg)

    def test_version_line_outside_release_metadata_refuses(self):
        r, benched = released_repo()
        r.write("core/checklists/json.md", '---\napplies-to: ["*.json"]\n---\n\n```json\n{\n  "version": "1.0.0"\n}\n```\n')
        benched = r.commit("feat: add a checklist")
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        r.write("core/checklists/json.md", '---\napplies-to: ["*.json"]\n---\n\n```json\n{\n  "version": "2.0.0"\n}\n```\n')
        r.commit("feat: change the checklist example")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("core/checklists/json.md", msg)

    def test_batch_skill_change_reuses_the_pass(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        r.write("skills/gadfly-review-batch/SKILL.md", SKILL.format(v="1.0.0", body="Close the tab."))
        r.write("skills/gadfly-review-batch/scripts/lib/closer.js", "module.exports = {};\n")
        r.commit("feat(batch): close the sweep's tab")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 0, msg)

    def test_a_change_to_a_skills_guide_refuses(self):
        """A skill's text is its guide, so a guide is part of the method."""
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        r.write("skill-guides/alpha.md", "---\nname: alpha\n---\n\n# alpha\n\nReview the code three times.\n")
        r.commit("feat: review three times")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("skill-guides/alpha.md", msg)

    def test_a_change_to_the_batch_skills_guide_reuses_the_pass(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        r.write("skill-guides/gadfly-review-batch.md", "---\nname: gadfly-review-batch\n---\n\n# Batch\n\nClose the tab.\n")
        r.commit("feat(batch): close the sweep's tab")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 0, msg)

    def test_contract_file_change_reuses_the_pass(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        r.write("core/EGM.md", "# core\n")
        r.write("core/scripts/EGM.md", "# scripts\n")
        r.write("harnesses/codex/EGM.md", "# codex\n")
        r.commit("docs: add egm contract files")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 0, msg)

    def test_new_method_file_refuses(self):
        r, benched = released_repo()
        r.record(benched)
        r.write("core/lenses/new.md", "x\n")
        r.commit("feat: add a lens")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("core/lenses/new.md", msg)

    def test_removed_frontmatter_delimiter_refuses(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        r.release_files("1.1.0", body="Review the code twice.")
        text = (r.root / "skills/alpha/SKILL.md").read_text().replace("---\n\n# alpha", "\n# alpha")
        r.write("skills/alpha/SKILL.md", text)
        r.commit("chore(main): release 1.1.0")
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)

    def test_non_method_change_after_benched_commit_passes(self):
        r, benched = released_repo()
        r.record(benched)
        r.write("README.md", "docs\n")
        r.write("bench/run.sh", "echo\n")
        r.commit("docs: add a readme")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 0, msg)

    def test_record_on_unrelated_commit_refuses(self):
        r, _ = released_repo()
        r.git("checkout", "-q", "-b", "side", "v1.0.0")
        r.write("notes.txt", "x\n")
        side = r.commit("chore: side")
        r.git("checkout", "-q", "main")
        r.record(side)
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("not an ancestor", msg)

    def test_malformed_record_refuses(self):
        r, _ = released_repo()
        r.write("bench/passes.txt", "abc 2026-11-07 label PASS\n")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("bench/passes.txt:1", msg)

    def test_fail_line_is_not_a_pass(self):
        r, benched = released_repo()
        r.write("bench/passes.txt", f"{benched} 2026-11-07 label FAIL\n")
        release(r)
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)

    def test_method_change_after_manifest_bump_refuses(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        release(r)
        r.write("skills/alpha/SKILL.md", SKILL.format(v="1.1.0", body="Unbenched."))
        r.commit("feat: change the method on the release branch")
        code, msg = r.gate()
        self.assertEqual(code, 1, msg)
        self.assertIn("Unbenched", msg)

    def test_ref_on_release_branch(self):
        r, benched = released_repo()
        r.record(benched)
        r.commit("chore(bench): record regression pass")
        r.git("checkout", "-q", "-b", "release-please--branches--main")
        release(r)
        r.git("checkout", "-q", "main")
        code, msg = r.gate("release-please--branches--main")
        self.assertEqual(code, 0, msg)
        self.assertEqual(r.gate("main")[0], 0)


if __name__ == "__main__":
    unittest.main()
