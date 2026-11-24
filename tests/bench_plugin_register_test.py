"""bench/run.sh registers each plugin arm's folder in its config folder before any review."""
import importlib.util
import json
import unittest
from pathlib import Path
import os
import sys

# The image runs as uid 1000. On Linux a bind mount keeps the host's owner, so bench/launch.py and bench/login.sh
# refuse a host user with any other uid, and a test that drives them through a container can only pass as that
# user. A GitHub runner is uid 1001. Docker Desktop on macOS maps the owner, so there every user passes.
OTHER_LINUX_USER = sys.platform.startswith("linux") and os.getuid() != 1000
NEEDS_THE_IMAGE_USER = unittest.skipIf(OTHER_LINUX_USER, "on Linux the bench runs only as uid 1000, the image's user")

REPO = Path(__file__).resolve().parents[1]
FAKE_DOCKER = str(REPO / "tests" / "fake_docker.py")

_spec = importlib.util.spec_from_file_location("bench_test_harness", REPO / "tests" / "bench_test.py")
_harness = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_harness)


class PluginRegisterTest(unittest.TestCase):
    shell = None
    _run = _harness.TestArmSelection._run

    def docker_calls(self):
        log = self.bench / "docker.jsonl"
        return [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []

    def plugin_commands(self):
        out = []
        for call in self.docker_calls():
            argv = call["argv"]
            if argv[:1] == ["run"]:
                cfg = next(a.split("=", 1)[1] for a in argv if a.startswith("CLAUDE_CONFIG_DIR="))
                out.append((Path(cfg).name, argv[argv.index("gadfly-bench:test") + 1:], call["reviews_before"]))
        return out

    def rev_root(self):
        sha = _harness.subprocess.run(["git", "-C", str(self.tmp / "gadfly"), "rev-parse", "--short=12", "HEAD"],
                                      capture_output=True, text=True, check=True).stdout.strip()
        return str(self.tmp / "state" / "gadfly-bench" / "rev-src" / sha)

    @NEEDS_THE_IMAGE_USER
    def test_each_plugin_arm_is_registered_before_the_first_review(self):
        arms, _ = self._run(BENCH_IMAGE="gadfly-bench:test", GADFLY_BENCH_DOCKER=FAKE_DOCKER, BENCH_CANDIDATE_REV="HEAD")
        self.assertTrue(arms)
        adds = [(cfg, cmd[-1], before) for cfg, cmd, before in self.plugin_commands()
                if cmd[:4] == ["claude", "plugin", "marketplace", "add"]]
        expected = [("cand-cfg", self.rev_root(), 0)]
        if _harness.BASE_KIND == "plugin-at-rev":
            # The benched baseline loads from the commit that its PASS line names, not from HEAD.
            benched = str(self.tmp / "state" / "gadfly-bench" / "rev-src" / self.benched[:12])
            expected.insert(0, ("base-cfg", benched, 0))
        self.assertEqual(adds, expected)
        self.assertNotIn("judge-cfg", [cfg for cfg, _, _ in self.plugin_commands()])

    @NEEDS_THE_IMAGE_USER
    def test_a_record_that_names_another_folder_stops_before_any_review(self):
        arms, _ = self._run(expect_ok=False, BENCH_ARMS="candidate", BENCH_IMAGE="gadfly-bench:test",
                            GADFLY_BENCH_DOCKER=FAKE_DOCKER, FAKE_DOCKER_NO_RECORD="1")
        self.assertEqual(self.result.returncode, 1, self.result.stderr)
        self.assertIn("known_marketplaces.json", self.result.stderr)
        self.assertEqual(arms, [])

    def test_a_host_run_registers_nothing(self):
        self._run(BENCH_ARMS="candidate")
        self.assertEqual(self.plugin_commands(), [])


if __name__ == "__main__":
    unittest.main()
