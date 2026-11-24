"""bench/subjects.py: the baseline pointer, and the benched release it resolves from bench/passes.txt."""
import importlib.util
import json
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("subjects", REPO / "bench" / "subjects.py")
subjects = importlib.util.module_from_spec(spec)
spec.loader.exec_module(subjects)

TEMPLATE = {"id": "latest-benched-release", "kind": "plugin-at-rev",
            "dry_run": {"skill": "gadfly:gadfly-review-local", "overlay_check": 1}, "note": "template"}
WRITTEN = {"id": "gadfly-baseline-0e2fd3801e41-20261121", "kind": "plugin-at-rev", "rev": "0e2fd3801e41"}
SKILL = "skills/demo/SKILL.md"


class SubjectsTest(unittest.TestCase):
    """Each test builds its own history: method commits, release commits with tags, and PASS lines."""

    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.dir)
        (self.dir / "bench").mkdir()
        (self.dir / "bench" / "passes.txt").write_text("# passes\n")
        (self.dir / SKILL).parent.mkdir(parents=True)
        self.version = "1.0.0"
        self.method("first")
        self.git("init", "-q")
        self.commit("start")
        self.data = {"baseline": "latest-benched-release", "subjects": [WRITTEN, TEMPLATE]}

    def git(self, *args):
        return subprocess.run(["git", "-C", str(self.dir), "-c", "user.name=t", "-c", "user.email=t@t",
                               "-c", "core.hooksPath=/dev/null", "-c", "tag.gpgSign=false", *args],
                              capture_output=True, text=True, check=True).stdout.strip()

    def method(self, body):
        (self.dir / SKILL).write_text(f"---\nversion: {self.version} # x-release-please-version\n---\n{body}\n")

    def commit(self, message):
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)
        return self.git("rev-parse", "HEAD")

    def commit_docs(self, message):
        with open(self.dir / "README.md", "a") as f:
            f.write(f"{message}\n")
        return self.commit(message)

    def change_method(self, body):
        self.method(body)
        return self.commit(f"feat: {body}")

    def record_pass(self, sha, label):
        with open(self.dir / "bench" / "passes.txt", "a") as f:
            f.write(f"{sha} 2026-01-01 {label} PASS fixture\n")
        return self.commit(f"chore(bench): record regression pass for {sha[:7]}")

    def release(self, version):
        """A release commit, as release-please writes it: the manifest and the version lines."""
        self.version = version
        text = (self.dir / SKILL).read_text().split("\n")
        text[1] = f"version: {version} # x-release-please-version"
        (self.dir / SKILL).write_text("\n".join(text))
        (self.dir / subjects.MANIFEST).write_text(json.dumps({".": version}) + "\n")
        sha = self.commit(f"chore(main): release {version}")
        self.git("tag", f"v{version}")
        return sha

    def resolved(self):
        return subjects.pointer(self.data, self.dir), subjects.entry(self.data, subjects.LATEST, self.dir)

    def test_the_baseline_is_the_commit_that_benchmarked_the_release(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        sid, entry = self.resolved()
        self.assertEqual(sid, f"gadfly-baseline-{benched[:12]}")
        self.assertEqual(entry, {**TEMPLATE, "id": sid, "rev": benched[:12],
                                 "benched": {"release": "v1.1.0", "commit": benched, "date": "2026-01-01",
                                             "label": "bench-a"}})
        self.assertEqual(subjects.entry(self.data, sid, self.dir), entry)
        # The template itself is not changed, so a second read gives the same entry.
        self.assertEqual(self.data["subjects"][1], TEMPLATE)

    def test_a_release_with_no_method_change_keeps_the_baseline(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        (self.dir / "README.md").write_text("docs only\n")
        self.commit("fix: a change outside the method")
        self.release("1.1.1")
        sid, entry = self.resolved()
        self.assertEqual(sid, f"gadfly-baseline-{benched[:12]}")
        self.assertEqual(entry["benched"]["release"], "v1.1.1")

    def test_a_later_pass_of_the_same_method_keeps_the_baseline(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        released = self.release("1.1.0")
        self.record_pass(released, "bench-a-again")
        self.assertEqual(subjects.pointer(self.data, self.dir), f"gadfly-baseline-{benched[:12]}")
        # A fresh pass of the same method, then a release that leaves the method alone.
        again = self.commit_docs("docs: a change outside the method")
        self.record_pass(again, "bench-a-third")
        self.release("1.1.1")
        sid, entry = self.resolved()
        self.assertEqual(sid, f"gadfly-baseline-{benched[:12]}")
        self.assertEqual((entry["benched"]["label"], entry["benched"]["release"]), ("bench-a", "v1.1.1"))

    def test_the_gate_beside_the_resolver_is_used_over_the_checkout_s(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        # An older checkout's gate, without covering_pass, never stands in for this one.
        (self.dir / "scripts").mkdir()
        (self.dir / "scripts" / "release_gate.py").write_text("def parse_records(text):\n    return [], []\n")
        self.assertEqual(subjects.pointer(self.data, self.dir), f"gadfly-baseline-{benched[:12]}")

    def test_a_release_that_no_pass_covers_leaves_the_baseline_where_it_was(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        self.change_method("third, never benchmarked")
        self.release("1.2.0")
        sid, entry = self.resolved()
        self.assertEqual(sid, f"gadfly-baseline-{benched[:12]}")
        self.assertEqual(entry["benched"]["release"], "v1.1.0")

    def test_a_pass_that_no_release_shipped_does_not_move_the_baseline(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        pending = self.change_method("third")
        self.record_pass(pending, "bench-b")
        self.assertEqual(subjects.pointer(self.data, self.dir), f"gadfly-baseline-{benched[:12]}")
        self.release("1.2.0")
        self.assertEqual(subjects.pointer(self.data, self.dir), f"gadfly-baseline-{pending[:12]}")

    def test_no_covering_pass_is_refused(self):
        self.change_method("second")
        self.release("1.1.0")
        with self.assertRaisesRegex(subjects.Refused, "no release up to v1.1.0 has a PASS line"):
            subjects.pointer(self.data, self.dir)

    def test_a_missing_release_tag_is_refused_with_the_fetch_hint(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        self.git("tag", "-d", "v1.1.0")
        with self.assertRaisesRegex(subjects.Refused, r"has no tag v1\.1\.0.*git fetch --tags"):
            subjects.pointer(self.data, self.dir)

    def test_a_shallow_clone_is_refused(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        shallow = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, shallow)
        subprocess.run(["git", "clone", "-q", "--depth", "1", "--no-single-branch", f"file://{self.dir}",
                        str(shallow / "clone")], capture_output=True, check=True)
        with self.assertRaisesRegex(subjects.Refused, r"shallow clone.*git fetch --unshallow"):
            subjects.pointer(self.data, shallow / "clone")

    def test_may_name_checks_without_git(self):
        for want in ("latest-benched-release", "gadfly-baseline-0123456789ab", WRITTEN["id"]):
            self.assertTrue(subjects.may_name(self.data, want), want)
        self.assertFalse(subjects.may_name(self.data, "gadfly-baseline-missing"))

    def test_a_written_pointer_is_used_as_it_is(self):
        self.data["baseline"] = WRITTEN["id"]
        self.assertEqual(subjects.pointer(self.data, self.dir), WRITTEN["id"])
        self.assertEqual(subjects.entry(self.data, WRITTEN["id"], self.dir), WRITTEN)

    def test_an_entry_written_under_a_resolved_id_is_refused(self):
        # Its rev could differ from the commit its ID names, so a pin takes another ID.
        self.data["subjects"].append({**WRITTEN, "id": "gadfly-baseline-0123456789ab"})
        for read in (lambda: subjects.pointer(self.data, self.dir),
                     lambda: subjects.entry(self.data, "gadfly-baseline-0123456789ab", self.dir),
                     lambda: subjects.entry(self.data, subjects.LATEST, self.dir)):
            with self.assertRaisesRegex(subjects.Refused, "gadfly-baseline-0123456789ab, an ID that only"):
                read()

    def test_another_benched_id_names_no_entry(self):
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        self.assertIsNone(subjects.entry(self.data, "gadfly-baseline-0123456789ab", self.dir))

    def test_an_unknown_id_reads_no_git(self):
        self.assertIsNone(subjects.entry(self.data, "gadfly-baseline-missing", Path("/nonexistent")))

    def test_a_bad_manifest_is_refused(self):
        for text in ("{", json.dumps({".": "1.0"}), json.dumps({".": "v1.0.0"})):
            with self.subTest(manifest=text):
                (self.dir / subjects.MANIFEST).write_text(text)
                with self.assertRaisesRegex(subjects.Refused, subjects.MANIFEST):
                    subjects.pointer(self.data, self.dir)

    def test_a_missing_pointer_or_template_is_refused(self):
        with self.assertRaisesRegex(subjects.Refused, "no baseline pointer"):
            subjects.pointer({"subjects": []}, self.dir)
        benched = self.change_method("second")
        self.record_pass(benched, "bench-a")
        self.release("1.1.0")
        with self.assertRaisesRegex(subjects.Refused, "no template entry"):
            subjects.entry({"subjects": [WRITTEN]}, subjects.LATEST, self.dir)

    def test_the_registry_writes_no_resolved_id(self):
        subjects.check_reserved(subjects.load())

    def test_the_registry_holds_the_template_and_a_pointer_it_can_name(self):
        data = subjects.load()
        template = next(s for s in data["subjects"] if s["id"] == subjects.LATEST)
        self.assertEqual(template["kind"], "plugin-at-rev")
        self.assertNotIn("rev", template)
        # The pointer is the alias, or a pin to an entry written out, as the reference allows.
        self.assertTrue(data["baseline"] == subjects.LATEST
                        or any(s["id"] == data["baseline"] for s in data["subjects"]), data["baseline"])


if __name__ == "__main__":
    unittest.main()
