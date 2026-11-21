"""bench/launch.py container mode, against a stand-in for the docker client. No Docker needed."""
import json
import os
import signal
import stat
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

# The image runs as uid 1000. On Linux a bind mount keeps the host's owner, so bench/launch.py and bench/login.sh
# refuse a host user with any other uid, and a test that drives them through a container can only pass as that
# user. A GitHub runner is uid 1001. Docker Desktop on macOS maps the owner, so there every user passes.
OTHER_LINUX_USER = sys.platform.startswith("linux") and os.getuid() != 1000
NEEDS_THE_IMAGE_USER = unittest.skipIf(OTHER_LINUX_USER, "on Linux the bench runs only as uid 1000, the image's user")

REPO = Path(__file__).resolve().parents[1]
LAUNCH = REPO / "bench" / "launch.py"

# A stand-in for `claude` inside the container: it records its argv, cwd and environment names.
STUB_CLAUDE = """#!/usr/bin/env python3
import json, os, sys, time
json.dump({"argv": sys.argv[1:], "cwd": os.getcwd(), "env": sorted(os.environ)}, open(os.environ["STUB_LOG"], "w"))
time.sleep(float(os.environ.get("STUB_SLEEP", "0")))
sys.stdout.write(os.environ.get("STUB_EVENTS", ""))
sys.stdout.flush()
time.sleep(float(os.environ.get("STUB_SLEEP_AFTER", "0")))
"""

# A stand-in for the docker client. `run` with --entrypoint answers the managed-settings read.
# Any other `run` becomes the container: it keeps only the -e variables plus PATH and the STUB_ ones,
# which stand for the image's own environment, and execs the stub in place of claude.
FAKE_DOCKER = """#!/usr/bin/env python3
import io, json, os, signal, sys, tarfile
from pathlib import Path
argv = sys.argv[1:]
with open(os.environ["DOCKER_LOG"], "a") as log:
    log.write(json.dumps(argv) + "\\n")
state = Path(os.environ["DOCKER_STATE"])
if argv[0] == "run" and "--entrypoint" in argv:
    if os.environ.get("FAKE_MANAGED_EXIT"):
        sys.stderr.write("no such image\\n")
        sys.exit(int(os.environ["FAKE_MANAGED_EXIT"]))
    if os.environ.get("FAKE_MANAGED"):
        data = os.environ["FAKE_MANAGED"].encode()
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w") as tar:
            info = tarfile.TarInfo("claude-code/managed-settings.json")
            info.size = len(data)
            tar.addfile(info, io.BytesIO(data))
        sys.stdout.buffer.write(buf.getvalue())
    sys.exit(0)
if argv[0] == "run":
    name = argv[argv.index("--name") + 1]
    workdir = argv[argv.index("-w") + 1]
    env = {k: v for k, v in os.environ.items() if k.startswith("STUB_") or k == "PATH"}
    for i, a in enumerate(argv):
        if a == "-e":
            k, _, v = argv[i + 1].partition("=")
            env[k] = v
    command = argv[argv.index("-w") + 3:]
    assert command[0] == "claude", command
    (state / name).write_text(str(os.getpid()))
    os.chdir(workdir)
    os.execve(env["STUB_CLAUDE"], [env["STUB_CLAUDE"], *command[1:]], env)
if argv[0] == "kill":
    f = state / argv[1]
    if not f.exists():
        sys.exit(1)
    try:
        os.kill(int(f.read_text()), signal.SIGKILL)
    except ProcessLookupError:
        pass
    f.unlink()
    sys.exit(0)
if argv[0] == "ps":
    name = argv[argv.index("--filter") + 1].removeprefix("name=^/").removesuffix("$")
    print((state / name).read_text() if (state / name).exists() else "")
    sys.exit(0)
sys.exit(2)
"""

SCHEMA = {"type": "object", "required": ["findings"], "properties": {"findings": {"type": "array"}}}
INIT = {"type": "system", "subtype": "init", "apiKeySource": "none", "model": "claude-test-1"}
RESULT = {"type": "result", "subtype": "success", "is_error": False, "result": "ok",
          "structured_output": {"findings": []}}


def events(*items):
    return "".join(json.dumps(i) + "\n" for i in items)


def executable(path, text):
    path.write_text(text)
    path.chmod(path.stat().st_mode | stat.S_IEXEC)
    return path


class ContainerCase(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(__import__("shutil").rmtree, self.tmp)
        self.stub = executable(self.tmp / "claude-stub", STUB_CLAUDE)
        self.docker = executable(self.tmp / "docker", FAKE_DOCKER)
        self.state = self.tmp / "docker-state"
        self.state.mkdir()
        self.docker_log = self.tmp / "docker.jsonl"
        self.stub_log = self.tmp / "stub.json"
        self.schema = self.tmp / "schema.json"
        self.schema.write_text(json.dumps(SCHEMA))
        self.work = self.tmp / "work"
        self.work.mkdir()
        self.plugin = self.tmp / "gadfly"
        self.plugin.mkdir()
        self.config = self.tmp / "cfg"
        self.config.mkdir()
        (self.config / "settings.json").write_text(json.dumps(
            {"permissions": {"additionalDirectories": [str(self.plugin)]}}))

    def env(self, **extra):
        return {"PATH": os.environ["PATH"], "HOME": str(self.tmp), "BENCH_IMAGE": "gadfly-bench:test",
                "GADFLY_BENCH_DOCKER": str(self.docker), "GADFLY_BENCH_RUNS": str(self.tmp / "runs"),
                "CLAUDE_CONFIG_DIR": str(self.config), "BENCH_PLUGIN_ROOT": str(self.plugin),
                "DOCKER_LOG": str(self.docker_log),
                "DOCKER_STATE": str(self.state), "STUB_CLAUDE": str(self.stub), "STUB_LOG": str(self.stub_log),
                "STUB_EVENTS": events(INIT, RESULT), "HOST_ONLY": "1", **extra}

    def argv(self, timeout="60s"):
        return ["run", "--harness", "claude", "--model", "anthropic/claude-test-1", "--cwd", str(self.work),
                "--prompt", "review it", "--schema", str(self.schema), "--timeout", timeout, "--json"]

    def launch(self, argv=None, **env):
        return subprocess.run([sys.executable, str(LAUNCH), *(argv or self.argv())], env=self.env(**env),
                              capture_output=True, text=True, timeout=60)

    def docker_calls(self):
        if not self.docker_log.exists():
            return []
        return [json.loads(line) for line in self.docker_log.read_text().splitlines()]

    def review_call(self):
        (call,) = [c for c in self.docker_calls() if c[0] == "run" and "--entrypoint" not in c]
        return call

    def mounts(self, call):
        return [call[i + 1] for i, a in enumerate(call) if a == "--mount"]


@NEEDS_THE_IMAGE_USER
class TestContainerRun(ContainerCase):
    def test_the_container_gets_three_mounts_at_host_paths(self):
        p = self.launch()
        self.assertEqual(p.returncode, 0, p.stderr)
        envelope = json.loads(p.stdout)
        call = self.review_call()
        self.assertEqual(call[:3], ["run", "--rm", "--init"])
        self.assertIn("--pull", call)
        self.assertEqual(call[call.index("--name") + 1], f"gadfly-bench-{envelope['id']}")
        self.assertNotIn("-i", call)
        self.assertEqual(self.mounts(call), [
            f"type=bind,src={self.work},dst={self.work}",
            f"type=bind,src={self.plugin},dst={self.plugin},readonly",
            f"type=bind,src={self.config},dst={self.config}"])
        image = call.index("gadfly-bench:test")
        self.assertEqual(call[image - 2:image], ["-w", str(self.work)])
        self.assertEqual(call[image + 1:image + 3], ["claude", "-p"])
        record = json.loads((self.tmp / "runs" / f"{envelope['id']}.json").read_text())
        self.assertEqual((record["image"], record["container"]),
                         ("gadfly-bench:test", f"gadfly-bench-{envelope['id']}"))

    def test_the_arms_gadfly_mounts_where_the_image_finds_it(self):
        folder = self.tmp / "gadfly-bin"
        folder.mkdir()
        executable(folder / "gadfly", "#!/bin/sh\n")
        p = self.launch(BENCH_GADFLY_BIN=str(folder))
        self.assertEqual(p.returncode, 0, p.stderr)
        # It is the one mount that is not at its host path: the image's PATH holds /usr/local/bin.
        self.assertEqual(self.mounts(self.review_call())[3:],
                         [f"type=bind,src={folder / 'gadfly'},dst=/usr/local/bin/gadfly,readonly"])

    def test_a_folder_with_no_gadfly_refuses_before_a_container_starts(self):
        folder = self.tmp / "empty-bin"
        folder.mkdir()
        p = self.launch(BENCH_GADFLY_BIN=str(folder))
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("holds no gadfly program", p.stderr)
        self.assertEqual([c for c in self.docker_calls() if c[0] == "run"], [])

    def test_folders_mount_at_the_paths_the_settings_name(self):
        # On macOS /var is a link to /private/var. The container has no such link, so every path
        # it is given MUST be the one it is mounted at.
        (self.tmp / "links").mkdir()
        (self.tmp / "links" / "cfg").symlink_to(self.config)
        (self.tmp / "links" / "gadfly").symlink_to(self.plugin)
        linked_cfg, linked_plugin = self.tmp / "links" / "cfg", self.tmp / "links" / "gadfly"
        (self.config / "settings.json").write_text(json.dumps(
            {"permissions": {"additionalDirectories": [str(linked_plugin)]}}))
        p = self.launch(CLAUDE_CONFIG_DIR=str(linked_cfg), BENCH_PLUGIN_ROOT=str(linked_plugin))
        self.assertEqual(p.returncode, 0, p.stderr)
        call = self.review_call()
        self.assertEqual(self.mounts(call)[1:], [
            f"type=bind,src={linked_plugin},dst={linked_plugin},readonly",
            f"type=bind,src={linked_cfg},dst={linked_cfg}"])
        self.assertIn(f"CLAUDE_CONFIG_DIR={linked_cfg}", call)

    def test_a_relative_plugin_folder_refuses(self):
        (self.config / "settings.json").write_text(json.dumps({"permissions": {"additionalDirectories": ["gadfly"]}}))
        p = self.launch(BENCH_PLUGIN_ROOT="gadfly")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("is not absolute", p.stderr)

    def test_settings_that_name_another_folder_refuse(self):
        # The config folder is writable from inside the container, so its settings cannot pick a mount.
        for named, root in (([str(self.plugin), str(self.tmp)], str(self.plugin)), ([str(self.plugin)], None)):
            with self.subTest(named=named, root=root):
                (self.config / "settings.json").write_text(json.dumps({"permissions": {"additionalDirectories": named}}))
                env = self.env()
                if root is None:
                    del env["BENCH_PLUGIN_ROOT"]
                else:
                    env["BENCH_PLUGIN_ROOT"] = root
                p = subprocess.run([sys.executable, str(LAUNCH), *self.argv()], env=env, capture_output=True,
                                   text=True, timeout=60)
                self.assertEqual(p.returncode, 2, p.stderr)
                self.assertIn("not this arm's plugin folder", p.stderr)
        self.assertEqual(self.docker_calls(), [])

    def test_the_mount_comes_from_the_launcher_environment_not_the_settings(self):
        (self.config / "settings.json").write_text("{}")
        p = self.launch()
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn(f"type=bind,src={self.plugin},dst={self.plugin},readonly", self.mounts(self.review_call()))

    def test_only_the_config_folder_variable_crosses(self):
        p = self.launch(ANTHROPIC_API_KEY="not-a-real-key", CLAUDE_CODE_ENTRYPOINT="cli")
        self.assertEqual(p.returncode, 0, p.stderr)
        call = self.review_call()
        self.assertEqual([call[i + 1] for i, a in enumerate(call) if a == "-e"],
                         [f"CLAUDE_CONFIG_DIR={self.config}"])
        seen = json.loads(self.stub_log.read_text())
        self.assertIn("CLAUDE_CONFIG_DIR", seen["env"])
        for name in ("HOST_ONLY", "ANTHROPIC_API_KEY", "CLAUDE_CODE_ENTRYPOINT", "HOME", "BENCH_IMAGE"):
            self.assertNotIn(name, seen["env"])
        self.assertEqual(seen["cwd"], str(self.work))

    def test_the_image_settings_are_checked_before_the_review(self):
        p = self.launch(FAKE_MANAGED=json.dumps({"apiKeyHelper": "/bin/key"}))
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("managed-settings.json: remove apiKeyHelper", p.stderr)
        self.assertEqual([c for c in self.docker_calls() if "--entrypoint" not in c], [])
        clean = self.launch(FAKE_MANAGED=json.dumps({"permissions": {}}))
        self.assertEqual(clean.returncode, 0, clean.stderr)

    def test_an_unreadable_image_refuses(self):
        p = self.launch(FAKE_MANAGED_EXIT="1")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("cannot read the managed settings in image gadfly-bench:test", p.stderr)
        self.assertFalse(self.stub_log.exists())

    def test_host_settings_are_still_checked(self):
        (self.config / "settings.json").write_text(json.dumps({"env": {"ANTHROPIC_API_KEY": "x"}}))
        p = self.launch()
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("remove env.ANTHROPIC_API_KEY", p.stderr)
        self.assertFalse(self.stub_log.exists())

    def test_a_missing_config_folder_variable_refuses(self):
        env = self.env()
        del env["CLAUDE_CONFIG_DIR"]
        p = subprocess.run([sys.executable, str(LAUNCH), *self.argv()], env=env, capture_output=True,
                           text=True, timeout=60)
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("needs CLAUDE_CONFIG_DIR", p.stderr)
        self.assertEqual(self.docker_calls(), [])

    def test_a_git_folder_outside_the_sandbox_refuses(self):
        main = self.tmp / "main"
        git = ["git", "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(main)], check=True)
        subprocess.run(git + ["-C", str(main), "commit", "-q", "--allow-empty", "-m", "x"], check=True)
        self.work.rmdir()
        subprocess.run(git + ["-C", str(main), "worktree", "add", "-q", str(self.work)], check=True)
        p = self.launch()
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("lies outside it", p.stderr)
        self.assertEqual(self.docker_calls(), [])

    def test_a_sandbox_that_is_its_own_repository_runs(self):
        subprocess.run(["git", "init", "-q", str(self.work)], check=True)
        p = self.launch()
        self.assertEqual(p.returncode, 0, p.stderr)

    def test_without_an_image_no_container_starts(self):
        env = self.env(GADFLY_BENCH_CLAUDE=str(self.stub))
        del env["BENCH_IMAGE"]
        p = subprocess.run([sys.executable, str(LAUNCH), *self.argv()], env=env, capture_output=True,
                           text=True, timeout=60)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(self.docker_calls(), [])


@NEEDS_THE_IMAGE_USER
class TestContainerStop(ContainerCase):
    def killed(self):
        return [c for c in self.docker_calls() if c[0] == "kill"]

    def test_a_timeout_kills_the_container(self):
        p = self.launch(argv=self.argv(timeout="2s"), STUB_SLEEP="30")
        self.assertEqual(p.returncode, 7, p.stderr)
        name = self.review_call()[self.review_call().index("--name") + 1]
        self.assertEqual(self.killed(), [["kill", name]])
        self.assertEqual(list(self.state.iterdir()), [])

    def test_a_metered_key_source_kills_the_container(self):
        p = self.launch(STUB_EVENTS=events({**INIT, "apiKeySource": "ANTHROPIC_API_KEY"}), STUB_SLEEP_AFTER="30")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertEqual(len(self.killed()), 1)

    def test_each_stop_signal_kills_the_container(self):
        # SIGHUP is what a closed terminal sends.
        for signum in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
            with self.subTest(signal=signum.name):
                if self.docker_log.exists():
                    self.docker_log.unlink()
                if self.stub_log.exists():
                    self.stub_log.unlink()
                proc = subprocess.Popen([sys.executable, str(LAUNCH), *self.argv()], env=self.env(STUB_SLEEP="30"),
                                        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
                deadline = time.time() + 20
                while not self.stub_log.exists() and time.time() < deadline:
                    time.sleep(0.1)
                proc.send_signal(signum)
                proc.communicate(timeout=30)
                self.assertEqual(proc.returncode, 128 + signum)
                name = self.review_call()[self.review_call().index("--name") + 1]
                self.assertEqual({tuple(c) for c in self.killed()}, {("kill", name)})
                self.assertEqual(list(self.state.iterdir()), [])


def _load_launch():
    import importlib.util
    spec = importlib.util.spec_from_file_location("launch_under_test", LAUNCH)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class TestKillFallback(unittest.TestCase):
    def test_a_hung_docker_client_still_lets_the_review_stop(self):
        launch = _load_launch()
        proc = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"], start_new_session=True)
        self.addCleanup(proc.kill)

        def hang(*_args, **_kwargs):
            raise subprocess.TimeoutExpired("docker", 60)
        import contextlib, io
        from unittest import mock
        err = io.StringIO()
        with mock.patch.object(launch.subprocess, "run", hang), contextlib.redirect_stderr(err):
            launch.kill(proc, "gadfly-bench-x")
        self.assertEqual(proc.wait(timeout=10), -signal.SIGKILL)
        self.assertIn("could not stop container gadfly-bench-x", err.getvalue())

    def test_a_client_that_exited_unreaped_is_left_alone(self):
        launch = _load_launch()
        proc = subprocess.Popen([sys.executable, "-c", "pass"], start_new_session=True)
        self.addCleanup(proc.wait)
        from unittest import mock

        def eperm(*_args):
            raise PermissionError(1, "Operation not permitted")
        # macOS answers EPERM for an exited, unreaped group, which poll() can race.
        with mock.patch.object(launch.os, "killpg", eperm):
            launch.kill(proc, None)


class TestHostUser(unittest.TestCase):
    def test_a_linux_host_needs_the_image_uid(self):
        launch = _load_launch()
        self.assertIsNone(launch.uid_problem("linux", 1000))
        self.assertIsNone(launch.uid_problem("darwin", 501))
        self.assertIn("uid 1001", launch.uid_problem("linux", 1001))


@NEEDS_THE_IMAGE_USER
class TestContainerAsk(ContainerCase):
    def test_a_judge_call_mounts_its_scratch_folder_and_config_only(self):
        prompt = self.tmp / "prompt.txt"
        prompt.write_text("judge this")
        p = self.launch(argv=["ask", "--model", "anthropic/claude-test-1", "--prompt-file", str(prompt), "--json"])
        self.assertEqual(p.returncode, 0, p.stderr)
        call = self.review_call()
        self.assertIn("-i", call)
        mounts = self.mounts(call)
        self.assertEqual(len(mounts), 2)
        self.assertIn("gadfly-bench-ask-", mounts[0])
        self.assertEqual(mounts[1], f"type=bind,src={self.config},dst={self.config}")


if __name__ == "__main__":
    unittest.main()
