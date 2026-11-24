"""bench/login.sh: log in one config folder in the image, and install the plugin by command."""
import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
import sys

# The image runs as uid 1000. On Linux a bind mount keeps the host's owner, so bench/launch.py and bench/login.sh
# refuse a host user with any other uid, and a test that drives them through a container can only pass as that
# user. A GitHub runner is uid 1001. Docker Desktop on macOS maps the owner, so there every user passes.
OTHER_LINUX_USER = sys.platform.startswith("linux") and os.getuid() != 1000
NEEDS_THE_IMAGE_USER = unittest.skipIf(OTHER_LINUX_USER, "on Linux the bench runs only as uid 1000, the image's user")

REPO = Path(__file__).resolve().parents[1]

FAKE_DOCKER = REPO / "tests" / "fake_docker.py"
MANIFEST = ".release-please-manifest.json"


@NEEDS_THE_IMAGE_USER
class LoginTest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.repo = self.tmp / "gadfly"
        shutil.copytree(REPO / "bench", self.repo / "bench", ignore=lambda *_: ["__pycache__"])
        registry = json.loads((self.repo / "bench" / "subjects.json").read_text())
        # The fixtures test the benched baseline, so they point at it even when the registry pins another.
        registry["baseline"] = "latest-benched-release"
        for entry in registry["subjects"]:
            if entry.get("kind") == "plugin-at-rev":
                entry["rev"] = "HEAD"
        (self.repo / "bench" / "subjects.json").write_text(json.dumps(registry))
        # The pointer reads the manifest, the release tag and bench/passes.txt, matched as the release gate does.
        shutil.copy(REPO / MANIFEST, self.repo / MANIFEST)
        (self.repo / "scripts").mkdir()
        shutil.copy(REPO / "scripts" / "release_gate.py", self.repo / "scripts" / "release_gate.py")
        self.tag = "v" + json.loads((REPO / MANIFEST).read_text())["."]
        git = ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        self.git = git
        subprocess.run(["git", "init", "-q", str(self.repo)], check=True)
        subprocess.run(git + ["add", "-A"], check=True)
        subprocess.run(git + ["commit", "-q", "-m", "x"], check=True)
        # The first commit was benchmarked, and the release commit after it records that pass.
        self.benched = subprocess.run(git + ["rev-parse", "HEAD"], capture_output=True, text=True,
                                      check=True).stdout.strip()
        with open(self.repo / "bench" / "passes.txt", "a") as f:
            f.write(f"{self.benched} 2026-01-01 gadfly-bench-20260101-000000 PASS fixture\n")
        subprocess.run(git + ["commit", "-q", "-am", "release"], check=True)
        subprocess.run(git + ["-c", "tag.gpgSign=false", "tag", self.tag], check=True)
        self.sha = subprocess.run(git + ["rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
        self.docker = FAKE_DOCKER
        self.log = self.tmp / "docker.jsonl"
        self.home = self.tmp / "home"
        self.home.mkdir()

    def login(self, *args, **env):
        return subprocess.run(["/bin/bash", str(self.repo / "bench" / "login.sh"), *args], capture_output=True,
                              text=True, timeout=60,
                              env={"PATH": os.environ["PATH"], "HOME": str(self.home),
                                   "XDG_STATE_HOME": str(self.tmp / "state"), "BENCH_IMAGE": "gadfly-bench:test",
                                   "GADFLY_BENCH_DOCKER": str(self.docker), "DOCKER_LOG": str(self.log), **env})

    def runs(self):
        calls = [json.loads(line)["argv"] for line in self.log.read_text().splitlines()] if self.log.exists() else []
        return [c for c in calls if c[0] == "run"]

    def command(self, call):
        return call[call.index("gadfly-bench:test") + 1:]

    def mounts(self, call):
        return [call[i + 1] for i, a in enumerate(call) if a == "--mount"]

    def test_the_candidate_logs_in_then_installs_the_plugin_from_the_checkout(self):
        p = self.login("candidate")
        self.assertEqual(p.returncode, 0, p.stderr)
        cfg = (self.tmp / "state" / "gadfly-bench" / "candidate").resolve()
        login, add, install = self.runs()
        self.assertEqual(self.command(login), ["claude", "auth", "login", "--claudeai"])
        self.assertIn("-it", login)
        self.assertEqual(self.command(add), ["claude", "plugin", "marketplace", "add", str(self.repo)])
        self.assertEqual(self.command(install), ["claude", "plugin", "install", "gadfly@gadfly"])
        self.assertEqual(self.mounts(add), [f"type=bind,src={cfg},dst={cfg}",
                                            f"type=bind,src={self.repo},dst={self.repo},readonly"])
        self.assertIn(f"CLAUDE_CONFIG_DIR={cfg}", login)

    def point_at_the_skill_folder(self):
        registry = json.loads((self.repo / "bench" / "subjects.json").read_text())
        registry["baseline"] = "gadfly-baseline-68c6c35"
        (self.repo / "bench" / "subjects.json").write_text(json.dumps(registry))

    def test_the_baseline_installs_the_entry_that_bench_baseline_id_names(self):
        self.point_at_the_skill_folder()
        p = self.login("baseline", BENCH_BASELINE_ID="gadfly-candidate-d53295ef1d4d")
        self.assertEqual(p.returncode, 0, p.stderr)
        rev_root = self.tmp / "state" / "gadfly-bench" / "rev-src" / self.sha[:12]
        _, add, _ = self.runs()
        self.assertEqual(self.command(add), ["claude", "plugin", "marketplace", "add", str(rev_root)])

    def test_an_unknown_baseline_id_is_refused_before_the_login(self):
        p = self.login("baseline", BENCH_BASELINE_ID="gadfly-baseline-missing")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("gadfly-baseline-missing", p.stderr)
        self.assertEqual(self.runs(), [])

    def test_the_candidate_installs_from_bench_candidate_rev(self):
        p = self.login("candidate", BENCH_CANDIDATE_REV="HEAD")
        self.assertEqual(p.returncode, 0, p.stderr)
        rev_root = self.tmp / "state" / "gadfly-bench" / "rev-src" / self.sha[:12]
        _, add, _ = self.runs()
        self.assertEqual(self.command(add), ["claude", "plugin", "marketplace", "add", str(rev_root)])

    def test_the_judge_gets_a_login_and_no_plugin(self):
        p = self.login("judge")
        self.assertEqual(p.returncode, 0, p.stderr)
        (login,) = self.runs()
        self.assertEqual(len(self.mounts(login)), 1)

    def test_the_benched_baseline_installs_from_its_pass_commit(self):
        p = self.login("baseline")
        self.assertEqual(p.returncode, 0, p.stderr)
        root = self.tmp / "state" / "gadfly-bench" / "rev-src" / self.benched[:12]
        _, add, _ = self.runs()
        self.assertEqual(self.command(add)[-1], str(root))
        self.assertTrue((root / "bench" / "login.sh").is_file())

    def test_a_release_baseline_without_its_tag_is_a_named_error(self):
        subprocess.run(self.git + ["tag", "-d", self.tag], check=True, capture_output=True)
        p = self.login("baseline")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn(f"has no tag {self.tag}", p.stderr)
        self.assertIn("git fetch --tags", p.stderr)
        self.assertEqual(self.runs(), [])

    def rev_root(self):
        return self.tmp / "state" / "gadfly-bench" / "rev-src" / self.sha[:12]

    def candidate_cfg(self):
        return self.tmp / "state" / "gadfly-bench" / "candidate"

    def write_record(self, root):
        plugins = self.candidate_cfg() / "plugins"
        plugins.mkdir(parents=True)
        (plugins / "known_marketplaces.json").write_text(json.dumps(
            {"gadfly": {"source": {"source": "directory", "path": str(root)}, "installLocation": str(root)}}))
        (plugins / "installed_plugins.json").write_text(json.dumps({"version": 2, "plugins": {"gadfly@gadfly": [{}]}}))

    def test_plugin_only_installs_with_no_login_and_no_tty_and_prints_the_root(self):
        for args in (("candidate", "--plugin-only"), ("--plugin-only", "candidate")):
            with self.subTest(args=args):
                self.log.unlink(missing_ok=True)
                shutil.rmtree(self.candidate_cfg() / "plugins", ignore_errors=True)
                p = self.login(*args, BENCH_CANDIDATE_REV="HEAD")
                self.assertEqual(p.returncode, 0, p.stderr)
                add, install = self.runs()
                self.assertEqual(self.command(add), ["claude", "plugin", "marketplace", "add", str(self.rev_root())])
                self.assertEqual(self.command(install), ["claude", "plugin", "install", "gadfly@gadfly"])
                self.assertNotIn("-it", add + install)
                self.assertEqual(p.stdout, f"{self.rev_root()}\n")

    def test_plugin_only_skips_a_folder_whose_record_names_the_arm_folder(self):
        self.write_record(self.rev_root())
        p = self.login("candidate", "--plugin-only", BENCH_CANDIDATE_REV="HEAD")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(self.runs(), [])
        self.assertEqual(p.stdout, f"{self.rev_root()}\n")

    def test_plugin_only_replaces_a_record_that_names_another_rev(self):
        self.write_record(self.tmp / "state" / "gadfly-bench" / "rev-src" / "0e2fd3801e41")
        p = self.login("candidate", "--plugin-only", BENCH_CANDIDATE_REV="HEAD")
        self.assertEqual(p.returncode, 0, p.stderr)
        add, _ = self.runs()
        self.assertEqual(self.command(add)[-1], str(self.rev_root()))
        record = json.loads((self.candidate_cfg() / "plugins" / "known_marketplaces.json").read_text())
        self.assertEqual(record["gadfly"]["installLocation"], str(self.rev_root()))

    def test_a_record_that_still_names_another_folder_is_a_named_error(self):
        stale = self.tmp / "state" / "gadfly-bench" / "rev-src" / "0e2fd3801e41"
        self.write_record(stale)
        p = self.login("candidate", "--plugin-only", BENCH_CANDIDATE_REV="HEAD", FAKE_DOCKER_NO_RECORD="1")
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("known_marketplaces.json", p.stderr)
        self.assertIn(str(stale), p.stderr)
        self.assertIn(str(self.rev_root()), p.stderr)
        self.assertEqual(p.stdout, "")

    def test_the_full_login_also_checks_the_record(self):
        p = self.login("candidate", BENCH_CANDIDATE_REV="HEAD", FAKE_DOCKER_NO_RECORD="1")
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("known_marketplaces.json", p.stderr)

    def test_plugin_only_does_nothing_for_an_arm_without_the_plugin(self):
        p = self.login("judge", "--plugin-only")
        self.assertEqual((p.returncode, p.stdout), (0, ""), p.stderr)
        self.point_at_the_skill_folder()
        p = self.login("baseline", "--plugin-only")
        self.assertEqual((p.returncode, p.stdout), (0, ""), p.stderr)
        self.assertEqual(self.runs(), [])

    def test_refusals(self):
        p = self.login("reviewer")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("usage", p.stderr)
        p = self.login("judge", BENCH_IMAGE="gadfly-bench:absent")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("mise run bench:image", p.stderr)
        (self.home / ".claude").mkdir()
        p = self.login("judge", JUDGE_CONFIG_DIR=str(self.home / ".claude"))
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("primary Claude config folder", p.stderr)
        self.assertEqual(self.runs(), [])


if __name__ == "__main__":
    unittest.main()
