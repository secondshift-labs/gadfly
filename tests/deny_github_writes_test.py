#!/usr/bin/env python3
"""Tests for hooks/deny-github-writes.sh.

Each case in tests/fixtures/deny_github_writes_cases.json is a Bash command a review agent
might send, labeled `deny` or `allow`. Every case runs under each bash on the machine,
because macOS ships bash 3.2 and the hook runs under whichever bash is first on PATH.
"""
import json
import shutil
import subprocess
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
HOOK = REPO / "hooks" / "deny-github-writes.sh"
CASES = REPO / "tests" / "fixtures" / "deny_github_writes_cases.json"


def shells():
    found = []
    for candidate in ("/bin/bash", shutil.which("bash")):
        if candidate and Path(candidate).exists() and candidate not in found:
            found.append(candidate)
    return found


def run_hook(bash, payload):
    return subprocess.run(
        [bash, str(HOOK)],
        input=json.dumps(payload),
        capture_output=True,
        text=True,
        env={"PATH": "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "CLAUDE_PLUGIN_ROOT": str(REPO)},
        check=False,
    )


def decision(result):
    if not result.stdout.strip():
        return "allow"
    return json.loads(result.stdout).get("hookSpecificOutput", {}).get("permissionDecision", "allow")


class DenyGithubWritesTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if shutil.which("jq") is None:
            raise RuntimeError("jq is required: without it the hook disables itself and every case would read as allow")
        cls.cases = json.loads(CASES.read_text())

    def test_cases(self):
        for bash in shells():
            for case in self.cases:
                with self.subTest(bash=bash, command=case["command"]):
                    payload = {"agent_type": "gadfly:reviewer", "tool_input": {"command": case["command"]}}
                    result = run_hook(bash, payload)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(decision(result), case["want"])

    def test_main_thread_is_exempt(self):
        for bash in shells():
            with self.subTest(bash=bash):
                result = run_hook(bash, {"tool_input": {"command": "gh pr comment 3 -b hi"}})
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(decision(result), "allow")

    def test_other_plugin_agents_are_exempt(self):
        for bash in shells():
            with self.subTest(bash=bash):
                result = run_hook(bash, {"agent_type": "other:reviewer", "tool_input": {"command": "git push"}})
                self.assertEqual(decision(result), "allow")

    def test_edge_inputs_exit_zero(self):
        edges = ["", ";;", "# x", "timeout", "timeout -s", "sudo -n", "env", "gh", "gh -R", "gh pr -R",
                 "git -C", "gh api -X", "curl https://api.github.com -X", "wget -T", "xargs -I", "find . -exec"]
        for bash in shells():
            for command in edges:
                with self.subTest(bash=bash, command=command):
                    payload = {"agent_type": "gadfly:verifier", "tool_input": {"command": command}}
                    self.assertEqual(run_hook(bash, payload).returncode, 0)

    def test_unreadable_manifest_warns_and_allows(self):
        payload = {"agent_type": "gadfly:reviewer", "tool_input": {"command": "gh pr comment 3"}}
        result = subprocess.run(
            ["bash", str(HOOK)], input=json.dumps(payload), capture_output=True, text=True,
            env={"PATH": "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "CLAUDE_PLUGIN_ROOT": "/nonexistent"},
            check=False,
        )
        self.assertEqual(result.returncode, 0)
        self.assertIn("systemMessage", json.loads(result.stdout))


if __name__ == "__main__":
    unittest.main()
