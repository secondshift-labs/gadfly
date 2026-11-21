"""bench/login.sh: log in one config folder in the image, and install the plugin by command."""
import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]

FAKE_DOCKER = """#!/usr/bin/env python3
import json, os, sys
argv = sys.argv[1:]
with open(os.environ["DOCKER_LOG"], "a") as log:
    log.write(json.dumps(argv) + "\\n")
if argv[:2] == ["image", "inspect"]:
    sys.exit(0 if argv[2] == "gadfly-bench:test" else 1)
"""


class LoginTest(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.repo = self.tmp / "gadfly"
        shutil.copytree(REPO / "bench", self.repo / "bench", ignore=lambda *_: ["__pycache__"])
        registry = json.loads((self.repo / "bench" / "subjects.json").read_text())
        for entry in registry["subjects"]:
            if entry.get("kind") == "plugin-at-rev":
                entry["rev"] = "HEAD"
        (self.repo / "bench" / "subjects.json").write_text(json.dumps(registry))
        git = ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(self.repo)], check=True)
        subprocess.run(git + ["add", "-A"], check=True)
        subprocess.run(git + ["commit", "-q", "-m", "x"], check=True)
        self.sha = subprocess.run(git + ["rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
        self.docker = self.tmp / "docker"
        self.docker.write_text(FAKE_DOCKER)
        self.docker.chmod(0o755)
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
        calls = [json.loads(line) for line in self.log.read_text().splitlines()] if self.log.exists() else []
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

    def test_the_judge_gets_a_login_and_no_plugin(self):
        p = self.login("judge")
        self.assertEqual(p.returncode, 0, p.stderr)
        (login,) = self.runs()
        self.assertEqual(len(self.mounts(login)), 1)

    def test_a_baseline_at_a_rev_installs_from_its_export(self):
        p = self.login("baseline")
        self.assertEqual(p.returncode, 0, p.stderr)
        root = self.tmp / "state" / "gadfly-bench" / "rev-src" / self.sha[:12]
        _, add, _ = self.runs()
        self.assertEqual(self.command(add)[-1], str(root))
        self.assertTrue((root / "bench" / "login.sh").is_file())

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
