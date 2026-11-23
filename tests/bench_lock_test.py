"""Tests for bench/lock.py, the lock that keeps bench:clean from running beside bench work."""
import fcntl
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
LOCK = REPO / "bench" / "lock.py"
# The child opens the lock file afresh, so its exclusive try conflicts with any shared holder.
PROBE = ("import fcntl, sys\n"
         "f = open(sys.argv[1], 'a')\n"
         "try:\n"
         "    fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)\n"
         "    print('free')\n"
         "except BlockingIOError:\n"
         "    print('held')\n")


class TestShared(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.state = Path(tmp.name) / "gadfly-bench"
        self.lock = self.state / "bench.lock"

    def shared(self, *command, env=None):
        return subprocess.run([sys.executable, str(LOCK), "shared", "--state-dir", str(self.state), "--", *command],
                              capture_output=True, text=True, check=False, timeout=30,
                              env={**os.environ, **(env or {})})

    def test_the_command_runs_holding_the_lock(self):
        p = self.shared(sys.executable, "-c", PROBE, str(self.lock))
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(p.stdout.strip(), "held")

    def test_the_command_gets_the_environment_and_its_exit_code_comes_back(self):
        p = self.shared(sys.executable, "-c", "import os, sys; sys.exit(int(os.environ['RC']))", env={"RC": "5"})
        self.assertEqual(p.returncode, 5, p.stderr)

    def test_a_second_holder_can_share_it(self):
        self.state.mkdir(parents=True)
        with open(self.lock, "a") as f:
            fcntl.flock(f, fcntl.LOCK_SH)
            p = self.shared(sys.executable, "-c", "print('ran')")
        self.assertEqual(p.stdout.strip(), "ran", p.stderr)

    def test_refuses_while_the_cleanup_holds_it(self):
        self.state.mkdir(parents=True)
        with open(self.lock, "a") as f:
            fcntl.flock(f, fcntl.LOCK_EX)
            p = self.shared(sys.executable, "-c", "print('ran')")
        self.assertEqual(p.returncode, 2)
        self.assertEqual(p.stdout, "")
        self.assertIn("bench:clean", p.stderr)

    def test_an_inherited_descriptor_stays_locked_after_the_call(self):
        self.state.mkdir(parents=True)
        script = (f'exec 9>>"{self.lock}"\n'
                  f'"{sys.executable}" "{LOCK}" shared --fd 9 || exit $?\n'
                  f'"{sys.executable}" -c "$1" "{self.lock}"\n')
        p = subprocess.run(["bash", "-c", script, "probe", PROBE], capture_output=True, text=True, check=False,
                           timeout=30)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(p.stdout.strip(), "held")

    def test_an_inherited_descriptor_reports_a_held_lock(self):
        self.state.mkdir(parents=True)
        with open(self.lock, "a") as f:
            fcntl.flock(f, fcntl.LOCK_EX)
            p = subprocess.run(["bash", "-c", f'exec 9>>"{self.lock}"; "{sys.executable}" "{LOCK}" shared --fd 9'],
                               capture_output=True, text=True, check=False, timeout=30)
        self.assertEqual(p.returncode, 3, p.stderr)


if __name__ == "__main__":
    unittest.main()
