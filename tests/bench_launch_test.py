"""Tests for bench/launch.py, the Claude Code launcher that answers the bench harness's run call."""
import json
import os
import stat
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
LAUNCH = REPO / "bench" / "launch.py"

# A stand-in for `claude`. It records its argv, cwd, environment names and stdin,
# then prints the stream-json lines named by STUB_EVENTS and exits with STUB_EXIT.
STUB = """#!/usr/bin/env python3
import json, os, sys, time
out = os.environ["STUB_LOG"]
json.dump({"argv": sys.argv[1:], "cwd": os.getcwd(), "env": sorted(os.environ),
           "path0": os.environ.get("PATH", "").split(os.pathsep)[0],
           "pid": os.getpid(), "stdin": sys.stdin.read()}, open(out, "w"))
time.sleep(float(os.environ.get("STUB_SLEEP", "0")))
sys.stdout.write(os.environ.get("STUB_EVENTS", ""))
sys.stdout.flush()
time.sleep(float(os.environ.get("STUB_SLEEP_AFTER", "0")))
sys.exit(int(os.environ.get("STUB_EXIT", "0")))
"""

SCHEMA = {"type": "object", "required": ["findings"],
          "properties": {"findings": {"type": "array"}, "coverage": {"type": "string"}}}


INIT = {"type": "system", "subtype": "init", "apiKeySource": "none"}


def events(*items, init=INIT):
    return "".join(json.dumps(i) + "\n" for i in ([init] if init else []) + list(items))


class LaunchCase(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.stub = self.tmp / "claude"
        self.stub.write_text(STUB)
        self.stub.chmod(self.stub.stat().st_mode | stat.S_IEXEC)
        self.schema = self.tmp / "schema.json"
        self.schema.write_text(json.dumps(SCHEMA))
        self.runs = self.tmp / "runs"
        self.work = self.tmp / "work"
        self.work.mkdir()
        self.log = self.tmp / "stub.json"

    def launch(self, *extra, events_text="", exit_code=0, sleep="0", env_extra=None, argv=None):
        env = {"PATH": os.environ["PATH"], "HOME": str(self.tmp),
               "GADFLY_BENCH_CLAUDE": str(self.stub), "GADFLY_BENCH_RUNS": str(self.runs),
               "STUB_LOG": str(self.log), "STUB_EVENTS": events_text,
               "STUB_EXIT": str(exit_code), "STUB_SLEEP": sleep, **(env_extra or {})}
        args = argv if argv is not None else [
            "run", "--harness", "claude", "--model", "anthropic/claude-test-1",
            "--cwd", str(self.work), "--prompt", "review it", "--schema", str(self.schema),
            "--timeout", "60s", "--json", *extra]
        proc = subprocess.run([sys.executable, str(LAUNCH), *args], env=env,
                              capture_output=True, text=True, timeout=60)
        return proc

    def envelope(self, proc):
        return json.loads(proc.stdout)


class TestLaunchSuccess(LaunchCase):
    def test_the_arms_gadfly_comes_first_on_the_reviews_path(self):
        folder = self.tmp / "gadfly-bin"
        folder.mkdir()
        (folder / "gadfly").write_text("#!/bin/sh\n")
        (folder / "gadfly").chmod(0o755)
        result = {"type": "result", "is_error": False, "result": "x",
                  "structured_output": {"findings": [{"text": "a"}], "coverage": "c"}}
        proc = self.launch(events_text=events({"type": "system"}, result), env_extra={"BENCH_GADFLY_BIN": str(folder)})
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(json.loads(self.log.read_text())["path0"], str(folder))
        # Without the variable the review's PATH is the launcher's own.
        proc = self.launch(events_text=events({"type": "system"}, result))
        self.assertEqual(json.loads(self.log.read_text())["path0"], os.environ["PATH"].split(os.pathsep)[0])

    def test_structured_answer_from_last_result_that_has_one(self):
        first = {"type": "result", "is_error": False, "result": "x",
                 "structured_output": {"findings": [{"text": "a"}], "coverage": "c"}}
        last = {"type": "result", "is_error": False, "result": "done"}
        proc = self.launch(events_text=events({"type": "system"}, first, last))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        env = self.envelope(proc)
        self.assertEqual(env["exitCode"], 0)
        self.assertEqual(env["route"], "claude-code")
        self.assertEqual(env["structured"], first["structured_output"])

    def test_claude_argv_and_cwd(self):
        ok = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        self.launch(events_text=events(ok))
        seen = json.loads(self.log.read_text())
        argv = seen["argv"]
        self.assertEqual(argv[0], "-p")
        self.assertEqual(argv[argv.index("--model") + 1], "claude-test-1")
        self.assertEqual(argv[argv.index("--output-format") + 1], "stream-json")
        self.assertEqual(argv[argv.index("--permission-prompts") + 1], "none")
        self.assertEqual(json.loads(argv[argv.index("--json-schema") + 1]), SCHEMA)
        self.assertEqual(argv[-1], "review it")
        self.assertEqual(Path(seen["cwd"]).resolve(), self.work.resolve())

    def test_scrubs_metered_credentials(self):
        ok = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        self.launch(events_text=events(ok), env_extra={
            "ANTHROPIC_API_KEY": "x", "ANTHROPIC_BASE_URL": "x", "CLAUDE_CODE_USE_BEDROCK": "1",
            "CLAUDE_CODE_OAUTH_TOKEN": "x", "CLAUDE_CONFIG_DIR": "/keep/this"})
        names = set(json.loads(self.log.read_text())["env"])
        for gone in ("ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK",
                     "CLAUDE_CODE_OAUTH_TOKEN"):
            self.assertNotIn(gone, names)
        self.assertIn("CLAUDE_CONFIG_DIR", names)

    def test_writes_a_run_record_and_its_events(self):
        ok = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        text = events({"type": "system"}, ok)
        self.launch(events_text=text)
        records = list(self.runs.glob("*.json"))
        self.assertEqual(len(records), 1)
        record = json.loads(records[0].read_text())
        self.assertEqual(record["harness"], "claude")
        self.assertEqual(record["prompt"], "review it")
        self.assertEqual(record["model"], "anthropic/claude-test-1")
        self.assertIsInstance(record["startedAt"], int)
        self.assertEqual(record["id"], records[0].stem)
        self.assertEqual(records[0].with_suffix(".events.jsonl").read_text(), text)

    def test_prompt_file(self):
        ok = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        pf = self.tmp / "p.txt"
        pf.write_text("from a file")
        argv = ["run", "--harness", "claude", "--model", "anthropic/claude-test-1",
                "--cwd", str(self.work), "--prompt-file", str(pf), "--json"]
        self.launch(events_text=events(ok), argv=argv)
        self.assertEqual(json.loads(self.log.read_text())["argv"][-1], "from a file")


class TestLaunchFailures(LaunchCase):
    def test_error_result_fails_the_run(self):
        bad = {"type": "result", "is_error": True, "result": "usage limit",
               "structured_output": {"findings": []}}
        proc = self.launch(events_text=events(bad))
        env = self.envelope(proc)
        self.assertNotEqual(env["exitCode"], 0)
        self.assertNotIn("structured", env)

    def test_later_error_fails_despite_earlier_answer(self):
        good = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        bad = {"type": "result", "is_error": True, "result": "aborted"}
        env = self.envelope(self.launch(events_text=events(good, bad)))
        self.assertNotEqual(env["exitCode"], 0)
        self.assertNotIn("structured", env)

    def test_missing_structured_output(self):
        plain = {"type": "result", "is_error": False, "result": "no schema answer"}
        env = self.envelope(self.launch(events_text=events(plain)))
        self.assertEqual(env["exitCode"], 6)
        self.assertNotIn("structured", env)

    def test_structured_output_missing_a_required_field(self):
        wrong = {"type": "result", "is_error": False, "structured_output": {"coverage": "c"}}
        env = self.envelope(self.launch(events_text=events(wrong)))
        self.assertEqual(env["exitCode"], 6)

    def test_nonzero_exit(self):
        ok = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        env = self.envelope(self.launch(events_text=events(ok), exit_code=3))
        self.assertNotEqual(env["exitCode"], 0)
        self.assertNotIn("structured", env)

    def test_timeout(self):
        argv = ["run", "--harness", "claude", "--model", "anthropic/claude-test-1",
                "--cwd", str(self.work), "--prompt", "p", "--timeout", "1s", "--json"]
        env = self.envelope(self.launch(sleep="5", argv=argv))
        self.assertEqual(env["exitCode"], 7)
        self.assertEqual(env["error"], "timeout")


class TestKeySource(LaunchCase):
    """The run's own init event names its key source, which covers settings the launcher cannot read."""

    def test_metered_key_source_stops_the_run_at_init(self):
        ok = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        init = {"type": "system", "subtype": "init", "apiKeySource": "apiKeyHelper"}
        start = __import__("time").monotonic()
        proc = self.launch(events_text=events(ok, init=init),
                           env_extra={"STUB_SLEEP_AFTER": "30"})
        self.assertLess(__import__("time").monotonic() - start, 20, "the run must stop at init")
        env = self.envelope(proc)
        self.assertEqual(env["exitCode"], 2)
        self.assertIn("apiKeyHelper", env["error"])
        self.assertNotIn("structured", env)

    def test_missing_init_event_fails_closed(self):
        ok = {"type": "result", "is_error": False, "structured_output": {"findings": []}}
        env = self.envelope(self.launch(events_text=events(ok, init=None)))
        self.assertEqual(env["exitCode"], 2)
        self.assertNotIn("structured", env)


ASK_INIT = {**INIT, "model": "claude-test-1"}


class TestAsk(LaunchCase):
    """`ask` answers one judge prompt with the same credential checks as a review."""

    def ask(self, events_text, *extra, prompt="judge this", env_extra=None):
        pf = self.tmp / "ask.txt"
        pf.write_text(prompt)
        argv = ["ask", "--model", "anthropic/claude-test-1", "--prompt-file", str(pf),
                "--system-prompt", "be precise", "--timeout", "60s", "--json", *extra]
        return self.launch(events_text=events_text, argv=argv, env_extra=env_extra)

    def ok(self, text="{\"matches\": []}", usage=None):
        return {"type": "result", "is_error": False, "result": text,
                "modelUsage": usage if usage is not None else {"claude-test-1": {}}}

    def test_reply_text_in_the_envelope(self):
        proc = self.ask(events(self.ok(), init=ASK_INIT))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(self.envelope(proc)["result"], '{"matches": []}')

    def test_isolated_tool_less_argv_with_the_prompt_on_stdin(self):
        # Past the 128 KiB limit on one argument.
        big = "x" * 200_000
        self.ask(events(self.ok(), init=ASK_INIT), prompt=big)
        seen = json.loads(self.log.read_text())
        argv = seen["argv"]
        self.assertEqual(argv[argv.index("--model") + 1], "claude-test-1")
        self.assertEqual(argv[argv.index("--tools") + 1], "")
        self.assertEqual(argv[argv.index("--setting-sources") + 1], "")
        self.assertEqual(argv[argv.index("--system-prompt") + 1], "be precise")
        for flag in ("--strict-mcp-config", "--disable-slash-commands", "--no-session-persistence"):
            self.assertIn(flag, argv)
        self.assertNotIn("--fallback-model", argv)
        self.assertNotIn(big, argv)
        self.assertEqual(seen["stdin"], big)

    def test_runs_in_an_empty_folder_that_is_removed(self):
        self.ask(events(self.ok(), init=ASK_INIT))
        cwd = Path(json.loads(self.log.read_text())["cwd"])
        self.assertNotEqual(cwd.resolve(), Path.cwd().resolve())
        self.assertFalse(cwd.exists())

    def test_scrubs_metered_credentials(self):
        self.ask(events(self.ok(), init=ASK_INIT), env_extra={"ANTHROPIC_API_KEY": "x"})
        self.assertNotIn("ANTHROPIC_API_KEY", json.loads(self.log.read_text())["env"])

    def test_writes_a_run_record_marked_ask(self):
        self.ask(events(self.ok(), init=ASK_INIT))
        record = json.loads(next(self.runs.glob("*.json")).read_text())
        self.assertEqual(record["command"], "ask")
        self.assertEqual(record["exitCode"], 0)

    def test_run_record_lists_the_loaded_plugins(self):
        init = {**ASK_INIT, "plugins": [{"name": "orca-agent-view", "path": "/x"}, {"name": "builtin-a"}]}
        self.ask(events(self.ok(), init=init))
        record = json.loads(next(self.runs.glob("*.json")).read_text())
        self.assertEqual(record["plugins"], ["orca-agent-view", "builtin-a"])

    def test_metered_key_source_stops_the_call(self):
        init = {**ASK_INIT, "apiKeySource": "ANTHROPIC_API_KEY"}
        env = self.envelope(self.ask(events(self.ok(), init=init)))
        self.assertEqual(env["exitCode"], 2)
        self.assertNotIn("result", env)

    def test_settings_credential_refuses_before_the_call(self):
        config = self.tmp / "config"
        config.mkdir()
        (config / "settings.json").write_text(json.dumps({"apiKeyHelper": "echo k"}))
        proc = self.ask(events(self.ok(), init=ASK_INIT), env_extra={"CLAUDE_CONFIG_DIR": str(config)})
        self.assertEqual(proc.returncode, 2)
        self.assertIn("apiKeyHelper", proc.stderr)
        self.assertFalse(self.log.exists(), "claude must not start")

    def test_another_model_at_init_stops_the_call(self):
        init = {**ASK_INIT, "model": "claude-other-2"}
        start = __import__("time").monotonic()
        proc = self.ask(events(self.ok(), init=init), env_extra={"STUB_SLEEP_AFTER": "30"})
        self.assertLess(__import__("time").monotonic() - start, 20, "the call must stop at init")
        env = self.envelope(proc)
        self.assertEqual(env["exitCode"], 8)
        self.assertIn("claude-other-2", env["error"])
        self.assertNotIn("result", env)

    def test_a_fallback_model_in_usage_fails_the_call(self):
        usage = {"claude-test-1": {}, "claude-fallback-3": {}}
        env = self.envelope(self.ask(events(self.ok(usage=usage), init=ASK_INIT)))
        self.assertEqual(env["exitCode"], 8)
        self.assertIn("claude-fallback-3", env["error"])
        self.assertNotIn("result", env)

    def test_error_result_fails_the_call(self):
        bad = {"type": "result", "is_error": True, "result": "overloaded"}
        env = self.envelope(self.ask(events(bad, init=ASK_INIT)))
        self.assertEqual(env["exitCode"], 1)
        self.assertNotIn("result", env)

    def test_refusals(self):
        pf = self.tmp / "ask.txt"
        pf.write_text("p")
        for argv in (["ask", "--model", "anthropic/claude-test-1", "--json"],
                     ["ask", "--model", "anthropic/claude-test-1", "--prompt-file", str(pf),
                      "--cwd", str(self.work), "--json"],
                     ["ask", "--model", "anthropic/claude-test-1", "--prompt-file", str(pf),
                      "--schema", str(self.schema), "--json"],
                     ["ask", "--model", "claude-test-1", "--prompt-file", str(pf), "--json"]):
            proc = self.launch(argv=argv)
            self.assertEqual(proc.returncode, 2, argv)
            self.assertIn("refused", proc.stderr)


class TestCancel(LaunchCase):
    def test_sigterm_stops_the_review(self):
        import signal, time
        env = {"PATH": os.environ["PATH"], "HOME": str(self.tmp),
               "GADFLY_BENCH_CLAUDE": str(self.stub), "GADFLY_BENCH_RUNS": str(self.runs),
               "STUB_LOG": str(self.log), "STUB_EVENTS": events(), "STUB_SLEEP_AFTER": "60"}
        proc = subprocess.Popen([sys.executable, str(LAUNCH), "run", "--harness", "claude",
                                 "--model", "anthropic/claude-test-1", "--cwd", str(self.work),
                                 "--prompt", "p", "--json"], env=env,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        deadline = time.monotonic() + 20
        # The stub creates the log before json.dump fills it, so wait for whole JSON.
        child = None
        while child is None and time.monotonic() < deadline:
            try:
                child = json.loads(self.log.read_text())["pid"]
            except (FileNotFoundError, json.JSONDecodeError):
                time.sleep(0.1)
        self.assertIsNotNone(child, "the stub never wrote its pid")
        proc.send_signal(signal.SIGTERM)
        proc.wait(timeout=20)
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            try:
                os.kill(child, 0)
            except ProcessLookupError:
                return
            time.sleep(0.1)
        os.kill(child, signal.SIGKILL)
        self.fail("the review kept running after the launcher was stopped")


class TestEventStoreFailure(LaunchCase):
    def test_an_unwritable_store_stops_the_run_before_the_review_starts(self):
        self.runs.mkdir()
        self.runs.chmod(0o500)
        self.addCleanup(self.runs.chmod, 0o700)
        proc = self.launch(events_text=events())
        self.assertNotEqual(proc.returncode, 0)
        # A review started before the failure would write its log a moment later.
        __import__("time").sleep(2)
        self.assertFalse(self.log.exists(), "the review started")


class TestLiveEvents(LaunchCase):
    # bench/quota.py reads the weekly quota from a running review's events, so they MUST reach
    # the run store before the review ends.
    def test_events_reach_the_store_while_the_review_runs(self):
        import time
        text = events({"type": "rate_limit_event"})
        env = {"PATH": os.environ["PATH"], "HOME": str(self.tmp),
               "GADFLY_BENCH_CLAUDE": str(self.stub), "GADFLY_BENCH_RUNS": str(self.runs),
               "STUB_LOG": str(self.log), "STUB_EVENTS": text, "STUB_SLEEP_AFTER": "60"}
        proc = subprocess.Popen([sys.executable, str(LAUNCH), "run", "--harness", "claude",
                                 "--model", "anthropic/claude-test-1", "--cwd", str(self.work),
                                 "--prompt", "p", "--json"], env=env,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.addCleanup(proc.wait, 20)
        self.addCleanup(proc.terminate)
        deadline = time.monotonic() + 20
        seen = ""
        while time.monotonic() < deadline and seen != text:
            found = list(self.runs.glob("*.events.jsonl"))
            seen = found[0].read_text() if found else ""
            time.sleep(0.1)
        self.assertEqual(seen, text)
        self.assertIsNone(proc.poll())


class TestLaunchRefusals(LaunchCase):
    def refused(self, argv):
        proc = self.launch(argv=argv)
        self.assertNotEqual(proc.returncode, 0)
        self.assertFalse(self.log.exists(), "claude must not start on a refused call")
        return proc

    def base(self, **over):
        a = {"--harness": "claude", "--model": "anthropic/claude-test-1",
             "--cwd": str(self.work), "--prompt": "p"}
        a.update(over)
        out = ["run"]
        for k, v in a.items():
            if v is not None:
                out += [k, v]
        return out + ["--json"]

    def test_other_harness(self):
        self.refused(self.base(**{"--harness": "pi"}))

    def test_other_vendor(self):
        self.refused(self.base(**{"--model": "openai/gpt-x"}))

    def test_unknown_option(self):
        self.refused(self.base() + ["--dangerously-skip-permissions"])

    def test_unknown_subcommand(self):
        self.refused(["review"])

    def test_both_prompt_forms(self):
        pf = self.tmp / "p.txt"
        pf.write_text("x")
        self.refused(self.base() + ["--prompt-file", str(pf)])


class TestSettingsCredentials(LaunchCase):
    """Claude Code loads `apiKeyHelper` and `env` from settings, which the env scrub cannot reach."""

    def ok_events(self):
        return events({"type": "result", "is_error": False, "structured_output": {"findings": []}})

    def assert_refused(self, settings_path, settings, env_extra=None):
        settings_path.parent.mkdir(parents=True, exist_ok=True)
        settings_path.write_text(settings if isinstance(settings, str) else json.dumps(settings))
        proc = self.launch(events_text=self.ok_events(), env_extra=env_extra)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn(str(settings_path), proc.stderr)
        self.assertFalse(self.log.exists(), "claude must not start")

    def test_api_key_helper_in_the_config_dir(self):
        cfg = self.tmp / "cfg"
        self.assert_refused(cfg / "settings.json", {"apiKeyHelper": "/bin/echo k"},
                            env_extra={"CLAUDE_CONFIG_DIR": str(cfg)})

    def test_metered_env_in_project_settings_above_cwd(self):
        # HOME moves away, so only the walk up from cwd reaches this folder.
        home = self.tmp / "home"
        home.mkdir()
        self.assert_refused(self.tmp / ".claude" / "settings.local.json",
                            {"env": {"ANTHROPIC_API_KEY": "k"}}, env_extra={"HOME": str(home)})

    def test_provider_switch_newer_than_the_list(self):
        self.assert_refused(self.tmp / ".claude" / "settings.json",
                            {"env": {"CLAUDE_CODE_USE_MANTLE": "1"}})

    def test_metered_env_in_home_settings(self):
        self.assert_refused(self.tmp / ".claude" / "settings.json",
                            {"env": {"CLAUDE_CODE_USE_BEDROCK": "1"}})

    def test_unreadable_settings_fail_closed(self):
        self.assert_refused(self.tmp / ".claude" / "settings.json", "{not json")

    def test_clean_settings_run(self):
        cfg = self.tmp / "cfg"
        cfg.mkdir()
        (cfg / "settings.json").write_text(json.dumps(
            {"env": {"FOO": "1", "ANTHROPIC_MODEL": "opus"}, "theme": "dark"}))
        proc = self.launch(events_text=self.ok_events(), env_extra={"CLAUDE_CONFIG_DIR": str(cfg)})
        self.assertEqual(proc.returncode, 0, proc.stderr)


def _load_launch():
    import importlib.util
    spec = importlib.util.spec_from_file_location("launch", LAUNCH)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class TestSettingsPaths(unittest.TestCase):
    """settings_refusal over the files Claude Code loads beyond the user and project ones."""

    def setUp(self):
        self.launch = _load_launch()
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.managed = self.tmp / "etc"
        self.env = {"HOME": str(self.tmp / "home")}

    def write(self, path, settings):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(settings))
        return path

    def test_managed_settings_file(self):
        f = self.write(self.managed / "managed-settings.json", {"apiKeyHelper": "x"})
        work = self.tmp / "w"
        work.mkdir()
        self.assertIn(str(f), self.launch.settings_refusal(self.env, work, self.managed))

    def test_managed_settings_drop_in(self):
        f = self.write(self.managed / "managed-settings.d" / "10-key.json", {"env": {"ANTHROPIC_API_KEY": "k"}})
        work = self.tmp / "w"
        work.mkdir()
        self.assertIn(str(f), self.launch.settings_refusal(self.env, work, self.managed))

    def test_worktree_main_checkout_local_settings(self):
        main = self.tmp / "main"
        git = ["git", "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        subprocess.run(git + ["init", "-q", str(main)], check=True)
        subprocess.run(git + ["-C", str(main), "commit", "-q", "--allow-empty", "-m", "x"], check=True)
        wt = self.tmp / "elsewhere" / "wt"
        subprocess.run(git + ["-C", str(main), "worktree", "add", "-q", str(wt)], check=True)
        f = self.write(main / ".claude" / "settings.local.json", {"env": {"ANTHROPIC_API_KEY": "k"}})
        self.assertIn(str(f), self.launch.settings_refusal(self.env, wt, self.managed))

    def test_sandbox_under_home_ignores_home_settings_when_config_dir_is_set(self):
        self.write(self.tmp / "home" / ".claude" / "settings.json", {"apiKeyHelper": "x"})
        cfg = self.tmp / "cfg"
        cfg.mkdir()
        work = self.tmp / "home" / "bench" / "sandbox-1"
        work.mkdir(parents=True)
        env = {**self.env, "CLAUDE_CONFIG_DIR": str(cfg)}
        self.assertIsNone(self.launch.settings_refusal(env, work, self.managed))

    def test_home_settings_ignored_when_config_dir_is_set(self):
        self.write(self.tmp / "home" / ".claude" / "settings.json", {"apiKeyHelper": "x"})
        cfg = self.tmp / "cfg"
        cfg.mkdir()
        work = self.tmp / "w"
        work.mkdir()
        env = {**self.env, "CLAUDE_CONFIG_DIR": str(cfg)}
        self.assertIsNone(self.launch.settings_refusal(env, work, self.managed))
        self.assertIsNotNone(self.launch.settings_refusal(self.env, work, self.managed))


class TestDirectLaunch(unittest.TestCase):
    # The harness runs BENCH_LAUNCHER as the program itself, with no interpreter in front.
    def test_launcher_runs_as_a_program(self):
        self.assertTrue(os.access(LAUNCH, os.X_OK))
        proc = subprocess.run([str(LAUNCH), "review"], capture_output=True, text=True, timeout=30)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("launch.py", proc.stderr)


if __name__ == "__main__":
    unittest.main()
