"""Tests for bench/clean.py, which frees the disk that finished gates leave behind."""
import importlib.util
import io
import json
import os
import subprocess
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

REPO = Path(__file__).resolve().parents[1]
FAKE_DOCKER = REPO / "tests" / "fake_docker.py"

spec = importlib.util.spec_from_file_location("clean", REPO / "bench" / "clean.py")
clean = importlib.util.module_from_spec(spec)
spec.loader.exec_module(clean)

BASE = "gadfly-baseline-aaa"
GATED = "gadfly-candidate-bbb"
LOOSE = "gadfly-candidate-ccc"


class StateFolder(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.gadfly = self.tmp / "gadfly"
        (self.gadfly / "bench").mkdir(parents=True)
        row = {"label": "gadfly-bench-1", "arms": {"baseline": {"subject": BASE}, "candidate": {"subject": GATED}}}
        (self.gadfly / "bench" / "results.jsonl").write_text(json.dumps(row) + "\n")
        git = ["git", "-C", str(self.gadfly), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(self.gadfly)], check=True)
        subprocess.run(git + ["add", "-A"], check=True)
        subprocess.run(git + ["commit", "-q", "-m", "x"], check=True)
        self.head = subprocess.run(git + ["rev-parse", "--short=12", "HEAD"], capture_output=True, text=True,
                                   check=True).stdout.strip()
        self.bench = self.tmp / "bench"
        self.workspace = self.bench / "evals" / ".workspace"
        self.variance = self.workspace / "variance"
        (self.workspace / "crb-run" / "gadfly-bench-1").mkdir(parents=True)
        (self.workspace / "crb-run" / "gadfly-bench-1" / "results-row.json").write_text("{}")
        self.docker_log = self.tmp / "docker.jsonl"
        self.lock = self.tmp / "state" / "gadfly-bench" / "bench.lock"
        env = {"GADFLY_BENCH_DOCKER": str(FAKE_DOCKER), "DOCKER_LOG": str(self.docker_log),
               "FAKE_DOCKER_IMAGES": "", "XDG_STATE_HOME": str(self.tmp / "state")}
        patcher = mock.patch.dict(os.environ, env)
        patcher.start()
        self.addCleanup(patcher.stop)
        ps = mock.patch.object(clean, "processes", return_value=[(1, "/sbin/launchd"), (2, "zsh")])
        self.ps = ps.start()
        self.addCleanup(ps.stop)

    def run_of(self, subject, case, n, record=True, size=5000):
        d = self.variance / subject / case / "delegated"
        sandbox = d / f"sandbox-{n}"
        (sandbox / ".git").mkdir(parents=True)
        (sandbox / "src.txt").write_bytes(b"x" * size)
        if record:
            (d / f"run-{n}.json").write_text("{}")
            (d / f"run-{n}.md").write_text("findings\n")
        return sandbox

    def clean(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = clean.main(["--bench-dir", str(self.bench), "--gadfly-dir", str(self.gadfly), *args])
        return code, out.getvalue(), err.getvalue()

    def docker_calls(self):
        if not self.docker_log.exists():
            return []
        return [json.loads(line)["argv"] for line in self.docker_log.read_text().splitlines()]


class TestSandboxes(StateFolder):
    def test_the_default_is_a_dry_run(self):
        sandbox = self.run_of(GATED, "case-a", 1)
        code, out, _ = self.clean()
        self.assertEqual(code, 0)
        self.assertTrue(sandbox.is_dir())
        self.assertIn(f"Would remove 1 sandbox of {GATED}", out)
        self.assertIn("--apply", out)
        self.assertNotIn(["image", "rm"], [c[:2] for c in self.docker_calls()])

    def test_apply_removes_a_gated_candidates_sandboxes_and_keeps_the_records(self):
        one = self.run_of(GATED, "case-a", 1)
        two = self.run_of(GATED, "case-b", 2)
        code, out, _ = self.clean("--apply")
        self.assertEqual(code, 0, out)
        self.assertFalse(one.exists())
        self.assertFalse(two.exists())
        d = self.variance / GATED / "case-a" / "delegated"
        self.assertTrue((d / "run-1.json").is_file())
        self.assertTrue((d / "run-1.md").is_file())
        self.assertTrue((self.workspace / "crb-run" / "gadfly-bench-1" / "results-row.json").is_file())
        self.assertIn(f"Removed 2 sandboxes of {GATED}", out)

    def test_a_sandbox_without_its_record_is_kept(self):
        kept = self.run_of(GATED, "case-a", 2, record=False)
        self.clean("--apply")
        self.assertTrue(kept.is_dir())

    def test_a_subject_no_gate_records_is_kept(self):
        kept = self.run_of(LOOSE, "case-a", 1)
        _, out, _ = self.clean("--apply")
        self.assertTrue(kept.is_dir())
        self.assertIn(f"Keeps 1 sandbox of {LOOSE}", out)

    def test_the_baseline_goes_only_when_asked(self):
        base = self.run_of(BASE, "case-a", 1)
        _, out, _ = self.clean("--apply")
        self.assertTrue(base.is_dir())
        self.assertIn("--baseline", out)
        self.clean("--apply", "--baseline")
        self.assertFalse(base.exists())

    def test_the_baselines_dry_run_scratch_goes_by_default(self):
        scratch = self.run_of(f"{BASE}-dryrun", "case-a", 1)
        self.clean("--apply")
        self.assertFalse(scratch.exists())

    def test_the_bytes_count_only_what_the_removal_frees(self):
        sandbox = self.run_of(GATED, "case-a", 1, size=40_000)
        shared = self.tmp / "checkout-object"
        shared.write_bytes(b"y" * 80_000)
        os.link(shared, sandbox / ".git" / "pack")
        freed = clean.freed_bytes([sandbox])
        self.assertEqual(freed, sum(os.lstat(p).st_blocks * 512 for p in (sandbox, sandbox / ".git",
                                                                           sandbox / "src.txt")))

    def test_a_link_in_place_of_a_sandbox_is_left_alone(self):
        target = self.tmp / "elsewhere"
        target.mkdir()
        (target / "keep.txt").write_text("keep\n")
        d = self.variance / GATED / "case-a" / "delegated"
        d.mkdir(parents=True)
        (d / "run-1.json").write_text("{}")
        (d / "sandbox-1").symlink_to(target)
        self.clean("--apply")
        self.assertTrue((target / "keep.txt").is_file())


class TestGateRunning(StateFolder):
    def test_refuses_while_a_gate_runs(self):
        sandbox = self.run_of(GATED, "case-a", 1)
        self.ps.return_value = [(41, "bash /x/gadfly/bench/run.sh --dry-run")]
        code, out, err = self.clean("--apply")
        self.assertEqual(code, 2)
        self.assertTrue(sandbox.is_dir())
        self.assertIn("41", err)
        self.assertIn("bench/run.sh", err)
        self.assertEqual(self.docker_calls(), [])

    def test_refuses_while_a_gate_holds_the_lock(self):
        import fcntl
        sandbox = self.run_of(GATED, "case-a", 1)
        self.lock.parent.mkdir(parents=True)
        with open(self.lock, "a") as f:
            fcntl.flock(f, fcntl.LOCK_SH)
            code, _, err = self.clean("--apply")
        self.assertEqual(code, 2)
        self.assertTrue(sandbox.is_dir())
        self.assertIn("gate", err)
        self.assertEqual(self.docker_calls(), [])

    def test_holds_the_lock_while_it_removes(self):
        import fcntl
        self.run_of(GATED, "case-a", 1)
        seen = []
        real = clean.shutil.rmtree

        def probe(path, *a, **k):
            with open(self.lock, "a") as f:
                try:
                    fcntl.flock(f, fcntl.LOCK_SH | fcntl.LOCK_NB)
                    seen.append("free")
                except BlockingIOError:
                    seen.append("held")
            return real(path, *a, **k)

        with mock.patch.object(clean.shutil, "rmtree", side_effect=probe):
            self.assertEqual(self.clean("--apply")[0], 0)
        self.assertEqual(seen, ["held"])

    def test_a_harness_or_judge_alone_counts_as_a_gate(self):
        for cmd in ("python3 /b/evals/harness/run_variance.py --subject s",
                    "/x/Python.app/Contents/MacOS/Python -u /b/evals/harness/crb_judge.py --label l",
                    "/g/bench/run.sh --judge",
                    "bash /Users/x/Application Support/gadfly/bench/run.sh --dry-run",
                    "/Library/Application Support/py/Python.app/Contents/MacOS/Python "
                    "/Users/x/My Bench/evals/harness/run_variance.py --subject s",
                    "/Users/x/my repo/bench/run.sh",
                    "./My Bench/evals/harness/run_variance.py --subject s",
                    "python3 ./My Bench/evals/harness/crb_judge.py --label l"):
            with self.subTest(cmd=cmd):
                self.ps.return_value = [(7, cmd)]
                self.assertEqual(self.clean()[0], 2)

    def test_a_viewer_that_names_a_gate_script_is_no_gate(self):
        sandbox = self.run_of(GATED, "case-a", 1)
        self.ps.return_value = [(8, "grep -n x bench/run.sh"), (9, "less /g/bench/run.sh"),
                                (10, "vim run_variance.py"), (11, "/usr/bin/tail -f /x/My Bench/crb_judge.py"),
                                (12, "sed -n 30,60p crb_judge.py")]
        code, out, err = self.clean("--apply")
        self.assertEqual(code, 0, err)
        self.assertFalse(sandbox.exists())

    def test_any_other_process_that_names_a_gate_script_is_a_gate(self):
        sandbox = self.run_of(GATED, "case-a", 1)
        self.ps.return_value = [(8, "zsh -c sed -n 30,60p crb_judge.py; grep x bench/run.sh")]
        code, _, err = self.clean("--apply")
        self.assertEqual(code, 2)
        self.assertTrue(sandbox.is_dir())
        self.assertIn("PID 8: zsh -c sed -n 30,60p crb_judge.py", err)


class TestImages(StateFolder):
    def images(self, *lines):
        os.environ["FAKE_DOCKER_IMAGES"] = "\n".join(lines)

    def test_removes_old_bench_images_and_test_images_and_keeps_head(self):
        self.images(f"gadfly-bench:{self.head} 3GB", "gadfly-bench:0123456789ab 3GB",
                    "gadfly-bench-test:e2e 1GB", "postgres:16 400MB", "gadfly-bench:<none> 1GB")
        code, out, _ = self.clean()
        self.assertEqual(code, 0, out)
        self.assertIn("Would remove image gadfly-bench:0123456789ab (3GB)", out)
        self.assertNotIn(["image", "rm"], [c[:2] for c in self.docker_calls()])
        code, out, _ = self.clean("--apply")
        self.assertEqual(code, 0, out)
        removed = [c[2:] for c in self.docker_calls() if c[:2] == ["image", "rm"]]
        self.assertEqual(sorted(removed), [["gadfly-bench-test:e2e"], ["gadfly-bench:0123456789ab"]])

    def test_a_hung_docker_is_reported_and_the_sandboxes_still_go(self):
        sandbox = self.run_of(GATED, "case-a", 1)
        os.environ["FAKE_DOCKER_HANG"] = "1"
        self.addCleanup(os.environ.pop, "FAKE_DOCKER_HANG", None)
        with mock.patch.object(clean, "DOCKER_TIMEOUT", 0.5):
            code, out, err = self.clean("--apply")
        self.assertEqual(code, 1)
        self.assertFalse(sandbox.exists())
        self.assertIn("did not answer", err)

    def test_no_docker_on_the_machine_leaves_no_image_to_remove(self):
        os.environ["GADFLY_BENCH_DOCKER"] = str(self.tmp / "no-docker")
        code, out, _ = self.clean()
        self.assertEqual(code, 0, out)
        self.assertIn("no docker", out)


if __name__ == "__main__":
    unittest.main()
