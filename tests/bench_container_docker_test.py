"""bench/launch.py container mode against a real Docker daemon, with a stub claude in a test image.

These tests build an image and start containers, so they run only with GADFLY_DOCKER_TESTS=1 and a
Docker daemon that answers. `mise run check` skips them. Run them by hand:

    GADFLY_DOCKER_TESTS=1 python3 -m unittest tests.bench_container_docker_test -v
"""
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
LAUNCH = REPO / "bench" / "launch.py"
IMAGE_DIR = REPO / "bench" / "image"
TEST_IMAGE = "gadfly-bench-test:stub"

# The stub stands in for claude inside the container. It reports what the container can see as
# the structured answer, or sleeps when the prompt asks it to.
STUB = r'''#!/usr/bin/env python3
import json, os, subprocess, sys, time
prompt = sys.argv[-1]
model = sys.argv[sys.argv.index("--model") + 1]
print(json.dumps({"type": "system", "subtype": "init", "apiKeySource": "none", "model": model}), flush=True)
if "SLEEP" in prompt:
    time.sleep(600)
cwd = os.getcwd()
config = os.environ["CLAUDE_CONFIG_DIR"]
plugins = json.load(open(os.path.join(config, "settings.json")))["permissions"]["additionalDirectories"]
mounts = []
for line in open("/proc/self/mountinfo"):
    fields = line.split()
    mounts.append({"point": fields[4], "options": fields[5]})
def writable(path):
    try:
        with open(os.path.join(path, ".probe"), "w") as f:
            f.write("x")
        os.remove(os.path.join(path, ".probe"))
        return True
    except OSError:
        return False
observed = {"mounts": mounts, "env": sorted(os.environ), "uid": os.getuid(), "cwd": cwd,
            "writable": {p: writable(p) for p in [cwd, *plugins, config]},
            "listings": {os.path.dirname(p): sorted(os.listdir(os.path.dirname(p))) for p in (cwd, config)},
            "safe": subprocess.run(["git", "config", "--global", "--get-all", "safe.directory"],
                                   capture_output=True, text=True).stdout.split()}
print(json.dumps({"type": "result", "subtype": "success", "is_error": False, "result": "ok",
                  "structured_output": {"findings": [], "observed": observed}}), flush=True)
'''

SCHEMA = {"type": "object", "required": ["findings"], "properties": {"findings": {"type": "array"}}}


def docker_ready():
    if os.environ.get("GADFLY_DOCKER_TESTS") != "1" or shutil.which("docker") is None:
        return False
    return subprocess.run(["docker", "info"], capture_output=True, timeout=60).returncode == 0


@unittest.skipUnless(docker_ready(), "set GADFLY_DOCKER_TESTS=1 with a running Docker daemon")
class ContainerDockerTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        base = re.search(r"^FROM (\S+)", (IMAGE_DIR / "Dockerfile").read_text(), re.M).group(1)
        ctx = Path(tempfile.mkdtemp())
        try:
            shutil.copy(IMAGE_DIR / "entrypoint.sh", ctx / "entrypoint.sh")
            (ctx / "claude").write_text(STUB)
            (ctx / "Dockerfile").write_text(
                f"FROM {base}\n"
                "RUN apt-get update && apt-get install -y --no-install-recommends git && rm -rf /var/lib/apt/lists/*\n"
                "RUN useradd --create-home --uid 1000 bench\n"
                "COPY --chmod=755 claude /usr/local/bin/claude\n"
                "COPY --chmod=755 entrypoint.sh /usr/local/bin/bench-entrypoint\n"
                "USER bench\n"
                'ENTRYPOINT ["/usr/local/bin/bench-entrypoint"]\n')
            subprocess.run(["docker", "build", "-q", "-t", TEST_IMAGE, str(ctx)], check=True,
                           capture_output=True, timeout=900)
        finally:
            shutil.rmtree(ctx)

    def setUp(self):
        # Unresolved on purpose: on macOS the temp folder sits behind the /var link.
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.work = self.tmp / "sandbox"
        self.plugin = self.tmp / "gadfly"
        self.config = self.tmp / "cfg"
        self.decoy = self.tmp / "other-worktree"
        for d in (self.work, self.plugin, self.config, self.decoy):
            d.mkdir()
            d.chmod(0o777)
        subprocess.run(["git", "init", "-q", str(self.work)], check=True)
        (self.config / "settings.json").write_text(json.dumps(
            {"permissions": {"additionalDirectories": [str(self.plugin)]}}))
        self.schema = self.tmp / "schema.json"
        self.schema.write_text(json.dumps(SCHEMA))

    def env(self, **extra):
        return {**os.environ, "BENCH_IMAGE": TEST_IMAGE, "CLAUDE_CONFIG_DIR": str(self.config),
                "BENCH_PLUGIN_ROOT": str(self.plugin),
                "GADFLY_BENCH_RUNS": str(self.tmp / "runs"), "HOST_ONLY": "1", **extra}

    def argv(self, prompt, timeout):
        return [sys.executable, str(LAUNCH), "run", "--harness", "claude", "--model", "anthropic/claude-test-1",
                "--cwd", str(self.work), "--prompt", prompt, "--schema", str(self.schema),
                "--timeout", timeout, "--json"]

    def containers(self, run_id):
        out = subprocess.run(["docker", "ps", "-aq", "--filter", f"name=^/gadfly-bench-{run_id}$"],
                             capture_output=True, text=True, check=True)
        return out.stdout.split()

    def assert_gone(self, run_id):
        deadline = time.time() + 30
        while self.containers(run_id) and time.time() < deadline:
            time.sleep(0.5)
        self.assertEqual(self.containers(run_id), [])

    def test_the_container_sees_only_its_three_mounts(self):
        p = subprocess.run(self.argv("review it", "120s"), env=self.env(), capture_output=True, text=True,
                           timeout=180)
        self.assertEqual(p.returncode, 0, p.stderr)
        envelope = json.loads(p.stdout)
        seen = envelope["structured"]["observed"]
        # The launcher resolves the working folder, and mounts the others at the paths the settings hold.
        work = self.work.resolve()
        roots = (str(self.tmp), str(self.tmp.resolve()))
        host = [m for m in seen["mounts"] if m["point"].startswith(roots)]
        self.assertEqual(sorted(m["point"] for m in host), sorted(map(str, (work, self.plugin, self.config))))
        options = {m["point"]: m["options"].split(",") for m in host}
        self.assertIn("ro", options[str(self.plugin)])
        self.assertIn("rw", options[str(work)])
        self.assertIn("rw", options[str(self.config)])
        other = [m["point"] for m in seen["mounts"]
                 if not m["point"].startswith(("/proc", "/dev", "/sys", *roots))
                 and m["point"] not in ("/", "/etc/hosts", "/etc/hostname", "/etc/resolv.conf",
                                        "/usr/sbin/docker-init")]
        self.assertEqual(other, [])
        self.assertIn("CLAUDE_CONFIG_DIR", seen["env"])
        self.assertNotIn("HOST_ONLY", seen["env"])
        self.assertEqual(seen["writable"], {str(work): True, str(self.plugin): False, str(self.config): True})
        # Each parent holds only mount points: the sibling worktree and the run store stay hidden.
        expected = {str(self.tmp): ["cfg", "gadfly"]}
        expected[str(work.parent)] = sorted(expected.get(str(work.parent), []) + ["sandbox"])
        self.assertEqual(seen["listings"], expected)
        self.assertEqual(seen["uid"], 1000)
        self.assertEqual(seen["cwd"], str(work))
        self.assertIn(str(work), seen["safe"])
        self.assert_gone(envelope["id"])

    def test_a_timed_out_container_is_gone(self):
        p = subprocess.run(self.argv("SLEEP", "5s"), env=self.env(), capture_output=True, text=True, timeout=180)
        self.assertEqual(p.returncode, 7, p.stderr)
        envelope = json.loads(p.stdout)
        self.assertEqual(envelope["error"], "timeout")
        self.assert_gone(envelope["id"])

    def test_a_signaled_container_is_gone(self):
        proc = subprocess.Popen(self.argv("SLEEP", "300s"), env=self.env(), stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, text=True)
        runs = self.tmp / "runs"
        deadline = time.time() + 60
        events = []
        while time.time() < deadline:
            events = [p for p in runs.glob("*.events.jsonl") if p.read_text().strip()] if runs.is_dir() else []
            if events:
                break
            time.sleep(0.5)
        self.assertTrue(events, "the container never started")
        run_id = events[0].name.removesuffix(".events.jsonl")
        self.assertEqual(len(self.containers(run_id)), 1)
        proc.send_signal(signal.SIGTERM)
        proc.communicate(timeout=60)
        self.assertEqual(proc.returncode, 128 + signal.SIGTERM)
        self.assert_gone(run_id)


if __name__ == "__main__":
    unittest.main()
