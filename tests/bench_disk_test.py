"""Tests for bench/disk.py, the free-space check that bench/run.sh makes before a gate."""
import importlib.util
import io
import os
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest import mock

REPO = Path(__file__).resolve().parents[1]

spec = importlib.util.spec_from_file_location("disk", REPO / "bench" / "disk.py")
disk = importlib.util.module_from_spec(spec)
spec.loader.exec_module(disk)

GB = 10**9


def blocks(*paths):
    return sum(os.stat(p).st_blocks * 512 for p in paths)


class BenchCopy(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.bench = Path(tmp.name)
        harness = self.bench / "evals" / "harness"
        harness.mkdir(parents=True)
        # The real harness counts a run as done by its own rule. This stand-in counts a .json file.
        (harness / "run_variance.py").write_text(
            "def completed_run(subject_id, case_id, arm, run_no, root=None):\n"
            "    return (root / subject_id / case_id / arm / f'run-{run_no}.json').is_file() or None\n")
        self.variance = self.bench / "evals" / ".workspace" / "variance"
        self.variance.mkdir(parents=True)
        self.cases = self.bench / "cases.txt"
        self.cases.write_text("case-a\ncase-b")
        self.files = {}
        for case, size in (("case-a", 40_000), ("case-b", 90_000)):
            co = self.bench / "evals" / "corpus" / "checkouts" / case
            (co / ".git" / "objects" / "pack").mkdir(parents=True)
            (co / "src.txt").write_bytes(b"x" * size)
            (co / ".git" / "HEAD").write_text("ref: refs/heads/eval-case\n")
            (co / ".git" / "objects" / "pack" / "p.pack").write_bytes(b"y" * 300_000)
            self.files[case] = co

    def run_dir(self, subject, case, n, sandbox=False, record=False):
        d = self.variance / subject / case / "delegated"
        d.mkdir(parents=True, exist_ok=True)
        if sandbox:
            (d / f"sandbox-{n}").mkdir()
        if record:
            (d / f"run-{n}.json").write_text("{}")


class TestSandboxBytes(BenchCopy):
    def test_a_local_clone_shares_the_object_store(self):
        co = self.files["case-a"]
        got = disk.sandbox_bytes(co, same_volume=True)
        self.assertEqual(got, blocks(co, co / "src.txt", co / ".git", co / ".git" / "HEAD",
                                     co / ".git" / "objects", co / ".git" / "objects" / "pack"))

    def test_another_volume_copies_the_object_store_too(self):
        co = self.files["case-a"]
        self.assertEqual(disk.sandbox_bytes(co, same_volume=False),
                         disk.sandbox_bytes(co, same_volume=True) + blocks(co / ".git" / "objects" / "pack" / "p.pack"))

    def test_a_hardlinked_file_counts_once(self):
        co = self.files["case-a"]
        before = disk.sandbox_bytes(co, same_volume=True)
        os.link(co / "src.txt", co / "again.txt")
        self.assertEqual(disk.sandbox_bytes(co, same_volume=True), before)


class TestSlots(BenchCopy):
    def test_counts_each_run_skip_complete_would_clone(self):
        self.run_dir("cand", "case-a", 1, record=True)
        slots = disk.slots(self.bench, ["case-a", "case-b"], arms={"cand": 2}, dry_arms=[])
        self.assertEqual(slots, {("cand", "case-a", 2), ("cand", "case-b", 1), ("cand", "case-b", 2)})

    def test_a_dry_run_reclones_run_1_of_the_first_case(self):
        self.run_dir("cand", "case-a", 1, record=True)
        slots = disk.slots(self.bench, ["case-a", "case-b"], arms={"cand": 1}, dry_arms=["base-dryrun", "cand"])
        self.assertEqual(slots, {("base-dryrun", "case-a", 1), ("cand", "case-a", 1), ("cand", "case-b", 1)})

    def test_a_sandbox_left_by_an_unfinished_run_counts_as_a_new_clone(self):
        # The left sandbox can be a partial clone, and the rerun deletes it and clones it whole.
        self.run_dir("cand", "case-a", 1, sandbox=True)
        slots = disk.slots(self.bench, ["case-a"], arms={"cand": 2}, dry_arms=[])
        self.assertEqual(slots, {("cand", "case-a", 1), ("cand", "case-a", 2)})


class TestCheck(BenchCopy):
    def check(self, *extra, free=100 * GB):
        out = io.StringIO()
        with redirect_stdout(out), mock.patch.object(disk, "free_bytes", return_value=free):
            code = disk.main(["check", "--bench-dir", str(self.bench), "--cases-file", str(self.cases),
                              "--arm", "base=3", "--arm", "cand=3", "--dry-arm", "base-dryrun", *extra])
        return code, out.getvalue()

    def test_need_is_the_sandboxes_plus_the_margin(self):
        per_run = {c: disk.sandbox_bytes(co, same_volume=True) for c, co in self.files.items()}
        need = disk.need_bytes(self.bench, ["case-a", "case-b"], arms={"base": 3, "cand": 3},
                               dry_arms=["base-dryrun"])
        self.assertEqual(need, 7 * per_run["case-a"] + 6 * per_run["case-b"] + disk.MARGIN_BYTES)

    def test_enough_space_passes_and_says_so(self):
        code, out = self.check()
        self.assertEqual(code, 0)
        self.assertIn("13 sandboxes", out)
        self.assertIn("100.0 GB free", out)

    def test_too_little_space_names_the_need_the_free_space_and_the_cleanup(self):
        code, out = self.check(free=1 * GB)
        self.assertEqual(code, 1)
        self.assertIn("1.0 GB free", out)
        self.assertIn("needs 2.0 GB", out)
        self.assertIn(str(self.variance), out)
        self.assertIn("mise run bench:clean", out)
        self.assertIn("BENCH_MIN_FREE_GB", out)

    def test_a_set_threshold_replaces_the_estimate(self):
        self.assertEqual(self.check("--min-free-gb", "0.5", free=1 * GB)[0], 0)
        code, out = self.check("--min-free-gb", "40", free=39 * GB)
        self.assertEqual(code, 1)
        self.assertIn("needs 40.0 GB", out)
        self.assertIn("BENCH_MIN_FREE_GB", out)

    def test_zero_skips_the_check(self):
        with mock.patch.object(disk, "need_bytes", side_effect=AssertionError("estimated")):
            code, out = self.check("--min-free-gb", "0", free=0)
        self.assertEqual(code, 0)
        self.assertIn("skipped", out)

    def test_a_workspace_not_made_yet_reads_its_nearest_folder(self):
        self.variance.rmdir()
        # disk_usage is mocked and its call checked: two live readings of the free space differ when anything
        # else writes to the disk.
        usage = mock.Mock(return_value=mock.Mock(free=7 * GB))
        with mock.patch.object(disk.shutil, "disk_usage", usage):
            self.assertEqual(disk.free_bytes(self.variance), 7 * GB)
        usage.assert_called_once_with(self.variance.parent)


if __name__ == "__main__":
    unittest.main()
