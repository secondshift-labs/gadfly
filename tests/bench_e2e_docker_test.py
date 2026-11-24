"""bench/run.sh --judge end to end, in containers, with a stub claude in place of the model.

Every other bench test stubs the seams on both sides of the call it checks. This one drives the
real chain once: run.sh, fetch.py, config.py, the harness's run_variance.py, launch.py in Docker,
skill_call.py, export.py with load_golden, crb_judge.py through `launch.py ask`, pass_rule.py and
usage.py. Only the model is a stub, so it spends no quota. It needs a prepared bench copy (the
harness, the CRB clone and the case checkouts) and builds its own scratch copy from it.

It builds images and starts containers, so it runs only with GADFLY_DOCKER_TESTS=1 and a Docker
daemon that answers. `mise run check` skips it. Run it by hand:

    GADFLY_DOCKER_TESTS=1 python3 -m unittest tests.bench_e2e_docker_test -v

GADFLY_BENCH_TEST_SOURCE names the prepared bench copy to read, by default the copy that
bench/source.json pins. GADFLY_BENCH_TEST_HARNESS names a checkout of the bench data repository
whose HEAD replaces the pinned harness commit, so a new pin can be tried before it lands.
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(REPO / "bench"))
import subjects as resolver  # noqa: E402

IMAGE_DIR = REPO / "bench" / "image"
BASE_IMAGE = "gadfly-bench-test:e2e-base"
TEST_IMAGE = "gadfly-bench-test:e2e"
CASES = ("keycloak-33832", "keycloak-36880")
JUDGE_MODEL = "claude-opus-4-5-20251101"
STUB_VERSION = "0.0.0-stub"

# The stub answers as the model would. A review returns findings chosen per arm and run, so the
# scores below are known. STUB-G<k> names the k-th golden comment of the case, which the judge
# stub matches. STUB-F<k> matches nothing.
STUB = r'''#!/usr/bin/env python3
import json, os, re, sys
from pathlib import Path

PLAN = {"baseline": {1: ["G1", "G2", "F1"], 2: ["G1", "G2", "G3"], 3: ["G1"]},
        "candidate": {1: ["G1"], 2: ["G1"], 3: ["G1"]}}
VERSION = "0.0.0-stub"


def emit(event):
    print(json.dumps(event), flush=True)


def result(model, cost, **extra):
    emit({"type": "result", "subtype": "success", "is_error": False, "num_turns": 1,
          "duration_ms": 10, "duration_api_ms": 5, "total_cost_usd": cost,
          "modelUsage": {model: {"inputTokens": 10, "outputTokens": 5, "cacheReadInputTokens": 0,
                                 "cacheCreationInputTokens": 0, "costUSD": cost}}, **extra})


def review(model):
    config = Path(os.environ["CLAUDE_CONFIG_DIR"])
    settings = json.loads((config / "settings.json").read_text())
    root = settings["extraKnownMarketplaces"]["gadfly"]["source"]["path"]
    parts = Path.cwd().parts
    case, sandbox = parts[parts.index("variance") + 2], parts[-1]
    arm, run = config.name, int(sandbox.removeprefix("sandbox-"))
    emit({"type": "system", "subtype": "init", "apiKeySource": "none", "model": model,
          "cwd": os.getcwd(), "claude_code_version": VERSION,
          "plugins": [{"name": "gadfly", "path": root, "version": "stub"}]})
    emit({"type": "assistant", "message": {"id": "msg_1", "role": "assistant", "model": model,
          "usage": {"input_tokens": 10, "output_tokens": 5},
          "content": [{"type": "tool_use", "id": "toolu_1", "name": "Skill",
                       "input": {"skill": "gadfly:gadfly-review-local"}}]}})
    findings = [{"file": "Stub.java", "line": 10 + i, "label": "issue (blocking)",
                 "title": f"STUB-{tag} {arm} run {run} on {case}"}
                for i, tag in enumerate(PLAN[arm][run])]
    coverage = "Coverage: gadfly:gadfly-review-local ran on the stub. overlay: none."
    cost = 1.0 + 0.5 * (run - 1) if arm == "baseline" else 0.5
    result(model, cost, result="done", structured_output={"coverage": coverage, "findings": findings})


def numbered(text, start):
    return [(int(m.group(1)), m.group(2)) for m in re.finditer(r"(?m)^(\d+)\. (.*)$", text[start:])]


def judge(model, prompt):
    if "GOLDEN COMMENTS:" in prompt and "CANDIDATE ISSUES:" in prompt:
        matches, seen = [], set()
        for n, text in numbered(prompt, prompt.index("CANDIDATE ISSUES:")):
            m = re.search(r"STUB-G(\d+)\b", text)
            if m and int(m.group(1)) not in seen:
                seen.add(int(m.group(1)))
                matches.append({"golden": int(m.group(1)), "candidate": n, "confidence": 0.9,
                                "reasoning": "stub"})
        answer = {"matches": matches}
    elif "identifying duplicate code review comments" in prompt:
        answer = {"groups": [[n] for n, _ in numbered(prompt, prompt.index("Candidates:"))]}
    elif "extract individual issues" in prompt:
        answer = {"issues": re.findall(r"STUB-[GF]\d+[^\n]*", prompt)}
    else:
        print("stub claude: an unknown judge prompt", file=sys.stderr)
        sys.exit(3)
    emit({"type": "system", "subtype": "init", "apiKeySource": "none", "model": model,
          "cwd": os.getcwd(), "claude_code_version": VERSION, "plugins": []})
    result(model, 0.01, result=json.dumps(answer))


def plugin(args):
    # Writes the records that bench/login.sh reads back after `claude plugin` commands.
    plugins = Path(os.environ["CLAUDE_CONFIG_DIR"]) / "plugins"
    plugins.mkdir(exist_ok=True)
    if args[:2] == ["marketplace", "add"]:
        (plugins / "known_marketplaces.json").write_text(json.dumps(
            {"gadfly": {"source": {"source": "directory", "path": args[2]}, "installLocation": args[2]}}))
    elif args[:2] == ["install", "gadfly@gadfly"]:
        (plugins / "installed_plugins.json").write_text(json.dumps(
            {"version": 2, "plugins": {"gadfly@gadfly": [{"scope": "user", "version": "stub"}]}}))
    else:
        print(f"stub claude: unknown plugin command {args}", file=sys.stderr)
        sys.exit(3)


args = sys.argv[1:]
if args[:1] == ["plugin"]:
    plugin(args[1:])
    sys.exit(0)
if "-p" not in args:
    print(VERSION)
    sys.exit(0)
model = args[args.index("--model") + 1]
if "--json-schema" in args:
    review(model)
else:
    judge(model, sys.stdin.read())
'''


def docker_ready():
    if os.environ.get("GADFLY_DOCKER_TESTS") != "1" or shutil.which("docker") is None:
        return False
    return subprocess.run(["docker", "info"], capture_output=True, timeout=60).returncode == 0


def git(*args, cwd=None):
    return subprocess.run(["git", *(["-C", str(cwd)] if cwd else []), "-c", "core.hooksPath=/dev/null", *args],
                          capture_output=True, text=True, check=True).stdout.strip()


def pinned_commit():
    return json.loads((REPO / "bench" / "source.json").read_text())["commit"]


def source_copy():
    """The prepared bench copy that supplies the CRB clone and the case checkouts."""
    named = os.environ.get("GADFLY_BENCH_TEST_SOURCE")
    if named:
        return Path(named)
    data = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local/share")
    return data / "gadfly-bench-src" / pinned_commit()[:12]


def scrubbed_env():
    # An inherited config folder or bench variable would point a run at the real bench state.
    return {k: v for k, v in os.environ.items()
            if not (k.startswith(("BENCH_", "GADFLY_BENCH_", "XDG_")) or k.endswith("_CONFIG_DIR"))}


@unittest.skipUnless(docker_ready(), "set GADFLY_DOCKER_TESTS=1 with a running Docker daemon")
class BenchEndToEndTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = source_copy()
        missing = [p for p in (cls.source / ".git", cls.source / "bench/evals/.workspace/crb/.git",
                               *(cls.source / "bench/evals/corpus/checkouts" / c / ".git" for c in CASES))
                   if not p.exists()]
        if missing:
            raise unittest.SkipTest(f"no prepared bench copy: {missing[0]} is missing. Run mise run bench:fetch "
                                    "and mise run bench:prepare, or set GADFLY_BENCH_TEST_SOURCE")
        harness = os.environ.get("GADFLY_BENCH_TEST_HARNESS")
        cls.harness_repo = Path(harness) if harness else cls.source
        cls.harness_commit = git("rev-parse", "HEAD", cwd=harness) if harness else pinned_commit()
        cls.build_images()
        cls.tmp = Path(tempfile.mkdtemp(prefix="gadfly-bench-e2e-"))
        try:
            cls.build_scratch()
            cls.run_bench()
        except BaseException:
            shutil.rmtree(cls.tmp, ignore_errors=True)
            raise

    @classmethod
    def tearDownClass(cls):
        shutil.rmtree(cls.tmp, ignore_errors=True)

    @classmethod
    def build_images(cls):
        # The base is this checkout's bench/image, so the test runs the entrypoint and user a gate runs.
        subprocess.run(["docker", "build", "-q", "-t", BASE_IMAGE, str(IMAGE_DIR)], check=True,
                       capture_output=True, timeout=900)
        ctx = Path(tempfile.mkdtemp())
        try:
            (ctx / "claude").write_text(STUB)
            (ctx / "Dockerfile").write_text(
                f"FROM {BASE_IMAGE}\n"
                "USER root\n"
                "COPY --chmod=755 claude /usr/local/bin/claude\n"
                "USER bench\n")
            subprocess.run(["docker", "build", "-q", "-t", TEST_IMAGE, str(ctx)], check=True,
                           capture_output=True, timeout=900)
        finally:
            shutil.rmtree(ctx)
        cls.image_id = subprocess.run(["docker", "image", "inspect", "--format", "{{.Id}}", TEST_IMAGE],
                                      capture_output=True, text=True, check=True).stdout.strip()

    @classmethod
    def build_scratch(cls):
        tmp = cls.tmp
        tmp.chmod(0o755)
        # run.sh refuses a dirty checkout, so the scratch gadfly repo commits this working tree on
        # top of a clone, which keeps the release tag that the baseline loads from for config.py export-rev.
        cls.gadfly = tmp / "gadfly"
        git("clone", "-q", str(REPO), str(cls.gadfly))
        for name in git("ls-files", "-z", cwd=cls.gadfly).split("\0"):
            if name:
                (cls.gadfly / name).unlink()
        for name in git("ls-files", "-z", "-co", "--exclude-standard", cwd=REPO).split("\0"):
            src = REPO / name
            if name and os.path.lexists(src):
                (cls.gadfly / name).parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(src, cls.gadfly / name, follow_symlinks=False)
        (cls.gadfly / "bench" / "source.json").write_text(
            json.dumps({"repo": str(cls.harness_repo), "commit": cls.harness_commit}, indent=2) + "\n")
        git("add", "-A", cwd=cls.gadfly)
        git("-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "scratch",
            cwd=cls.gadfly)
        cls.commit = git("rev-parse", "HEAD", cwd=cls.gadfly)

        cls.state = tmp / "state"
        cls.runs = tmp / "runs"
        cls.env = {**scrubbed_env(), "XDG_STATE_HOME": str(cls.state), "XDG_DATA_HOME": str(tmp / "data"),
                   "GADFLY_BENCH_RUNS": str(cls.runs), "BENCH_IMAGE": TEST_IMAGE,
                   "BENCH_CASES": str(tmp / "cases.txt"), "BENCH_WORKERS": "2"}
        (tmp / "cases.txt").write_text("".join(f"{c}\n" for c in CASES))
        fetched = subprocess.run([sys.executable, str(cls.gadfly / "bench" / "fetch.py")], env=cls.env,
                                 capture_output=True, text=True, timeout=600)
        if fetched.returncode != 0:
            raise AssertionError(f"fetch.py failed: {fetched.stderr}")
        cls.bench = Path(fetched.stdout.strip()) / "bench"

        # Local clones only: the copy is read, never written, and nothing reaches the network.
        src_crb = cls.source / "bench/evals/.workspace/crb"
        crb = cls.bench / "evals/.workspace/crb"
        git("clone", "-q", "--no-checkout", str(src_crb), str(crb))
        git("checkout", "-q", "--detach", git("rev-parse", "HEAD", cwd=src_crb), cwd=crb)
        for case in CASES:
            src = cls.source / "bench/evals/corpus/checkouts" / case
            dest = cls.bench / "evals/corpus/checkouts" / case
            git("clone", "-q", "--branch", "eval-case", str(src), str(dest))
            git("branch", "base", "origin/base", cwd=dest)
            stamp = src / ".git" / "crb-case.json"
            if stamp.is_file():
                shutil.copy2(stamp, dest / ".git" / "crb-case.json")

        for role in ("baseline", "candidate", "judge"):
            folder = cls.state / "gadfly-bench" / role
            folder.mkdir(parents=True)
            # config.py only checks that a login exists; the stub never reads it.
            (folder / ".credentials.json").write_text("{}\n")

    @classmethod
    def run_bench(cls):
        cls.proc = subprocess.run(["bash", str(cls.gadfly / "bench" / "run.sh"), "--judge"], cwd=cls.tmp,
                                  env=cls.env, capture_output=True, text=True, timeout=2400)
        rows = sorted((cls.bench / "evals/.workspace/crb-run").glob("*/results-row.json"))
        cls.row = json.loads(rows[-1].read_text()) if rows else None

    def setUp(self):
        self.assertEqual(self.proc.returncode, 0, self.proc.stderr[-4000:] + self.proc.stdout[-2000:])
        self.assertIsNotNone(self.row, "run.sh wrote no results-row.json")
        # Resolved in the scratch clone, which holds the release tags and passes.txt of this checkout.
        self.baseline = resolver.pointer(resolver.load(self.gadfly / "bench" / "subjects.json"), self.gadfly)
        self.candidate = f"gadfly-candidate-{self.commit[:12]}"

    def test_the_dry_run_finds_each_arm_loaded_from_its_own_folder(self):
        self.assertIn(f"DRY RUN OK: {self.baseline}-dryrun", self.proc.stderr)
        self.assertIn(f"DRY RUN OK: {self.candidate}", self.proc.stderr)

    def test_the_row_scores_the_known_findings_by_d5(self):
        row = self.row
        self.assertEqual(row["verdict"], "PASS", self.proc.stdout[-3000:])
        self.assertEqual(row["case_count"], len(CASES))
        self.assertEqual(sorted(row["cases"]), sorted(CASES))
        self.assertEqual(row["lost_findings"], [])
        self.assertEqual(row["gadfly_commit"], self.commit)
        self.assertEqual(row["judge"], {"model": JUDGE_MODEL, "transport": "cli"})
        base, cand = row["arms"]["baseline"], row["arms"]["candidate"]
        self.assertEqual((base["subject"], cand["subject"]), (self.baseline, self.candidate))
        # The pinned CRB holds 4 golden comments for keycloak-33832 and 5 for keycloak-36880, and
        # F1 = tp / (tp + (fp + fn) / 2). Baseline runs find G1 G2 F1, G1 G2 G3 and G1.
        for got, want in zip(base["per_run_f1"], (15 / 28, 45 / 56, 11 / 30)):
            self.assertAlmostEqual(got, want, places=9)
        self.assertAlmostEqual(base["mean_f1"], 0.5686507937, places=9)
        self.assertAlmostEqual(base["sd_f1"], 0.2203067246, places=9)
        # Every candidate run finds G1 only: below the baseline mean, but inside one SD of it.
        for got in cand["per_run_f1"]:
            self.assertAlmostEqual(got, 11 / 30, places=9)
        self.assertAlmostEqual(row["threshold"], 0.3483440690, places=9)
        self.assertAlmostEqual(row["delta_f1"], -0.2019841270, places=9)
        self.assertAlmostEqual(base["precision"], 12 / 14, places=9)
        self.assertAlmostEqual(base["recall"], 12 / 27, places=9)
        self.assertAlmostEqual(cand["recall"], 6 / 27, places=9)
        self.assertEqual(row["cases"]["keycloak-33832"]["baseline"][0], {"tp": 2, "fp": 1, "fn": 2, "cost": 1.0})
        self.assertEqual(row["cases"]["keycloak-36880"]["candidate"][2], {"tp": 1, "fp": 0, "fn": 4, "cost": 0.5})

    def test_the_row_carries_the_cost_versions_and_image_from_the_launcher_events(self):
        row = self.row
        base, cand = row["arms"]["baseline"], row["arms"]["candidate"]
        # A baseline review costs $1.00, $1.50 and $2.00 in runs 1 to 3, a candidate review $0.50.
        self.assertEqual(base["cost"], {"total": 9.0, "mean_per_run": 3.0, "sd_per_run": 1.0})
        self.assertEqual(cand["cost"], {"total": 3.0, "mean_per_run": 1.0, "sd_per_run": 0.0})
        self.assertEqual(row["delta_cost"], -2.0)
        self.assertEqual(base["versions"], [STUB_VERSION])
        self.assertEqual(cand["versions"], [STUB_VERSION])
        self.assertEqual(row["image_id"], self.image_id)
        self.assertEqual(base["images"], [TEST_IMAGE])
        self.assertEqual(cand["images"], [TEST_IMAGE])

    def test_every_judge_call_ran_as_the_pinned_model_in_the_image(self):
        records = [json.loads(p.read_text()) for p in self.runs.glob("*.json")]
        asks = [r for r in records if r["command"] == "ask"]
        self.assertTrue(asks, "the judge made no launcher call")
        self.assertEqual({(r["model"], r["image"], r["exitCode"]) for r in asks},
                         {(f"anthropic/{JUDGE_MODEL}", TEST_IMAGE, 0)})
        reviews = [r for r in records if r["command"] == "run"]
        # Two dry runs, then three runs per arm and case, less the candidate run the dry run made.
        self.assertEqual(len(reviews), 2 + 2 * 3 * len(CASES) - 1)
        self.assertTrue(all(r["image"] == TEST_IMAGE and r["exitCode"] == 0 for r in reviews))


if __name__ == "__main__":
    unittest.main()
