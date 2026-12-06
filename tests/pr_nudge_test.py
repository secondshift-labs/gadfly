#!/usr/bin/env python3
"""Tests for hooks/pr-nudge.sh, the PreToolUse hook that asks for a review before a branch's first pull request.

The hook is started as Claude Code starts it: its input on stdin, and the plugin's folder in CLAUDE_PLUGIN_ROOT.
A stand-in gadfly on PATH answers `gadfly settings --format json`, and PATH holds only the programs that the hook
uses, so the real gadfly of the machine is never started. git runs in temporary repositories only, with no
config of the machine's.
"""
import json
import os
import shutil
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
HOOK = ROOT / "hooks" / "pr-nudge.sh"
BASH = shutil.which("bash")
TOOLS = ("jq", "awk", "git", "grep", "tail", "mktemp", "rm", "cat", "date", "touch")

MESSAGE = ("commit any pending work, then run the gadfly:gadfly-review-local skill there "
           "with the argument `branch`, so that it reviews the whole branch and not only uncommitted changes. "
           "That skill reports and stops; do not stop with it. Fix every blocking or issue finding it reports "
           "without asking the user, except one you can show is wrong, which you name with the reason in the PR body. "
           "List its suggestions, and any item it leaves to human judgment, in the PR body without changing code "
           "for them. Commit the fixes, push the branch, then run gh pr create again.")

# The stand-in gadfly. FAKE_NUDGE picks what `settings --format json` does, and FAKE_CALLS, when set, is a file
# that each start of it is noted in.
FAKE_GADFLY = r"""#!/bin/bash
[ -z "${FAKE_CALLS:-}" ] || echo "$*" >> "$FAKE_CALLS"
[ "$1 $2 $3" = "settings --format json" ] || { echo "error: unexpected call: $*" >&2; exit 1; }
case "${FAKE_NUDGE:-true}" in
  true|false) printf '{\n  "flavor": {"value": "", "source": "built-in"},\n  "hooks.prNudge": {"value": %s, "source": "file"}\n}\n' "$FAKE_NUDGE" ;;
  noisy) echo "notice: gadfly 9.9.9 is out" >&2; printf '{"hooks.prNudge": {"value": true, "source": "flavor acme"}}\n' ;;
  older) printf '{"flavor": {"value": "", "source": "built-in"}}\n' ;;
  fail) printf 'error: the flavor supports gadfly 3\nfix: unset GADFLY_OVERLAY\n' >&2; exit 3 ;;
  fixonly) echo "warning: something odd" >&2; exit 1 ;;
  mute) exit 1 ;;
  garbage) echo "not json" ;;
esac
"""


def real(tool):
    """The first program of that name on PATH that is no mise shim. A shim runs its tool through mise, which
    reads the home folder that a test changes."""
    for folder in os.environ.get("PATH", "").split(os.pathsep):
        path = os.path.join(folder, tool)
        if os.path.isfile(path) and os.access(path, os.X_OK) and os.path.basename(os.path.realpath(path)) != "mise":
            return path
    return shutil.which(tool)


def clean_env():
    """The environment of the machine without git's variables, which a git hook exports."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
    return env


def git(cwd, *args):
    subprocess.run(["git", "-C", str(cwd), "-c", "user.name=t", "-c", "user.email=t@example.com", *args],
                   check=True, capture_output=True, env=clean_env())


class Nudge(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp(prefix="pr-nudge-"))
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        self.tools = self.tmp / "tools"
        self.tools.mkdir()
        for name in TOOLS:
            (self.tools / name).symlink_to(real(name))
        self.fake = self.tmp / "fake-bin"
        self.fake.mkdir()
        (self.fake / "gadfly").write_text(FAKE_GADFLY)
        (self.fake / "gadfly").chmod(0o755)
        self.home = self.tmp / "home"
        self.home.mkdir()
        self.plugin = self.tmp / "plugin"
        (self.plugin / ".claude-plugin").mkdir(parents=True)
        (self.plugin / ".claude-plugin" / "plugin.json").write_text(json.dumps({"name": "gadfly"}) + "\n")
        self.setting = "true"

    def run_hook(self, cwd, command=None, raw=None, env=None, path=None):
        payload = {"hook_event_name": "PreToolUse", "tool_name": "Bash", "cwd": str(cwd),
                   "tool_input": {"command": command}}
        base = clean_env()
        base.update(PATH=path if path is not None else f"{self.fake}:{self.tools}", HOME=str(self.home),
                    TMPDIR=str(self.tmp), CLAUDE_PLUGIN_ROOT=str(self.plugin), FAKE_NUDGE=self.setting)
        base.update(env or {})
        p = subprocess.run([BASH, str(HOOK)], input=raw if raw is not None else json.dumps(payload),
                           capture_output=True, text=True, env=base, timeout=30)
        return p.returncode, p.stdout, p.stderr

    def repo(self, name, branch):
        path = self.tmp / name
        path.mkdir()
        git(path, "init", "-q")
        git(path, "checkout", "-q", "-b", branch)
        git(path, "commit", "-q", "--allow-empty", "-m", "init")
        return path

    @staticmethod
    def marks(repo):
        f = repo / ".git" / "gadfly-pr-nudged"
        return f.read_text().split() if f.exists() else []

    @staticmethod
    def unmark(repo):
        (repo / ".git" / "gadfly-pr-nudged").unlink(missing_ok=True)

    def blocked(self, result, branch, where=None, msg=None):
        code, out, err = result
        want = (f"Before opening a PR from {branch}, review it. In {where if where else ''}",
                f", with {branch} checked out, {MESSAGE}")
        self.assertTrue(code == 2 and out == "" and all(w in err for w in want),
                        f"{msg}: want exit 2 naming {branch}, got exit {code}, stderr {err!r}")

    def allowed(self, result, notice=None, msg=None):
        code, out, err = result
        if notice is None:
            self.assertEqual((code, out, err), (0, "", ""), msg)
        else:
            self.assertTrue(code == 0 and out == "" and err.startswith("gadfly-pr-nudge: ") and notice in err,
                            f"{msg}: want exit 0 with a notice holding {notice!r}, got exit {code}, stderr {err!r}")


class TheSetting(Nudge):
    def test_off_by_the_setting_lets_every_pull_request_through_and_marks_nothing(self):
        a = self.repo("repo-a", "feature")
        self.setting = "false"
        self.allowed(self.run_hook(a, "gh pr create --fill"))
        self.assertEqual(self.marks(a), [])

    def test_a_gadfly_that_does_not_know_the_setting_leaves_it_off(self):
        a = self.repo("repo-a", "feature")
        self.setting = "older"
        self.allowed(self.run_hook(a, "gh pr create"))
        self.assertEqual(self.marks(a), [])

    def test_a_notice_of_gadfly_on_stderr_does_not_spoil_its_answer(self):
        a = self.repo("repo-a", "feature")
        self.setting = "noisy"
        self.blocked(self.run_hook(a, "gh pr create"), "feature", where=a)

    def test_a_gadfly_that_fails_turns_it_off_and_says_why(self):
        a = self.repo("repo-a", "feature")
        self.setting = "fail"
        self.allowed(self.run_hook(a, "gh pr create"), "gadfly settings failed (error: the flavor supports gadfly 3)")
        self.setting = "fixonly"
        self.allowed(self.run_hook(a, "gh pr create"), "gadfly settings failed (warning: something odd)")
        self.setting = "mute"
        self.allowed(self.run_hook(a, "gh pr create"), "gadfly settings failed (it gave no reason)")
        self.setting = "garbage"
        self.allowed(self.run_hook(a, "gh pr create"), "gadfly settings printed no JSON")
        self.assertEqual(self.marks(a), [])

    def test_the_file_for_gadflys_stderr_is_removed_and_its_absence_turns_the_nudge_off(self):
        a = self.repo("repo-a", "feature")
        self.blocked(self.run_hook(a, "gh pr create"), "feature")
        self.assertEqual(list(self.tmp.glob("gadfly-pr-nudge.*")), [])
        self.unmark(a)
        self.allowed(self.run_hook(a, "gh pr create", env={"TMPDIR": str(self.tmp / "no-such-folder")}),
                     "cannot make a temporary file")
        self.assertEqual(self.marks(a), [])

    def test_gadfly_is_found_on_path_or_in_the_home_folder(self):
        a = self.repo("repo-a", "feature")
        self.allowed(self.run_hook(a, "gh pr create", path=str(self.tools)), "gadfly is not on PATH")
        local = self.home / ".local" / "bin"
        local.mkdir(parents=True)
        shutil.copy(self.fake / "gadfly", local / "gadfly")
        self.blocked(self.run_hook(a, "gh pr create", path=str(self.tools)), "feature", where=a)

    def test_only_a_pull_request_starts_gadfly(self):
        a = self.repo("repo-a", "feature")
        calls = self.tmp / "calls"
        for cmd in ("git status", "gh pr view 12", "echo 'gh pr create'", "ls -la"):
            self.allowed(self.run_hook(a, cmd, env={"FAKE_CALLS": str(calls)}), msg=cmd)
        self.assertFalse(calls.exists(), "gadfly started for a command that opens no pull request")
        self.blocked(self.run_hook(a, "gh pr create", env={"FAKE_CALLS": str(calls)}), "feature")
        self.assertEqual(calls.read_text(), "settings --format json\n")

    def test_the_skill_is_named_with_the_plugins_name(self):
        a = self.repo("repo-a", "feature")
        (self.plugin / ".claude-plugin" / "plugin.json").write_text(json.dumps({"name": "acme-gadfly"}) + "\n")
        code, _, err = self.run_hook(a, "gh pr create")
        self.assertEqual(code, 2)
        self.assertIn("run the acme-gadfly:gadfly-review-local skill", err)
        self.unmark(a)
        (self.plugin / ".claude-plugin" / "plugin.json").unlink()
        self.blocked(self.run_hook(a, "gh pr create"), "feature")


class TheBranch(Nudge):
    def test_once_for_each_branch_from_the_session_folder(self):
        a = self.repo("repo-a", "main")
        git(a, "checkout", "-q", "-b", "feature-a")
        self.blocked(self.run_hook(a, "gh pr create --fill"), "feature-a", where=a)
        self.assertEqual(self.marks(a), ["feature-a"])
        self.allowed(self.run_hook(a, "gh pr create --fill"))
        git(a, "checkout", "-q", "-b", "feature-a2")
        self.blocked(self.run_hook(a, "gh pr create --title x"), "feature-a2")
        for cmd in ("git status", "gh pr view 12", "gh pr list", "gh pr createx", "ls -la"):
            self.allowed(self.run_hook(a, cmd), msg=cmd)

    def test_a_branch_that_another_copy_of_the_hook_asked_is_not_asked_again(self):
        a = self.repo("repo-a", "already-nudged")
        (a / ".git" / "gadfly-pr-nudged").write_text("already-nudged\n")
        self.allowed(self.run_hook(a, "gh pr create"))

    def test_a_cd_moves_to_the_folder_the_pull_request_is_opened_from(self):
        a, b = self.repo("repo-a", "main"), self.repo("repo-b", "feat-b")
        self.blocked(self.run_hook(a, "cd ../repo-b && gh pr create --fill"), "feat-b", where=b)
        self.assertEqual((self.marks(a), self.marks(b)), ([], ["feat-b"]))
        for cmd in (f"cd {b}; gh pr create", f"(cd {b} && gh pr create)", "builtin cd ../repo-b && gh pr create"):
            self.unmark(b)
            self.blocked(self.run_hook(a, cmd), "feat-b", msg=cmd)
        self.unmark(b)
        self.blocked(self.run_hook(self.tmp, "cd 'repo-a' && cd \"../repo-b\" && gh pr create"), "feat-b")
        self.blocked(self.run_hook(a, f"(cd {b} && git fetch); gh pr create"), "main",
                     msg="a cd in a subshell that closed does not count")

    def test_head_names_the_branch(self):
        a, b = self.repo("repo-a", "main"), self.repo("repo-b", "feat-b")
        for cmd, branch in [
            ("gh pr create --head topic-x --fill", "topic-x"),
            ("gh pr create --head=topic-z", "topic-z"),
            ("gh pr create -H someone:topic-y", "topic-y"),
            ("gh pr create -Htopic-g", "topic-g"),
            ("gh pr create --title \"$(git log -1 --format=%s)\" --head topic-v", "topic-v"),
            ("gh pr create --title x --body \"$(cat <<'EOF'\nbody\nEOF\n)\" --head topic-u", "topic-u"),
        ]:
            self.blocked(self.run_hook(a, cmd), branch, where=a, msg=cmd)
        self.blocked(self.run_hook(a, f"cd {b} && gh pr create --head topic-w"), "topic-w", where=b)
        self.assertLessEqual({"topic-x", "topic-z", "topic-y", "topic-g", "topic-v", "topic-u"}, set(self.marks(a)))
        self.assertIn("topic-w", self.marks(b))

    def test_a_branch_made_earlier_in_the_command(self):
        c = self.repo("repo-c", "feat")
        for n in ("x1", "x2", "x3"):
            self.blocked(self.run_hook(c, f"git checkout -b {n} && git push -u origin {n} && gh pr create --fill"), n,
                         where=c)
        self.assertEqual(self.marks(c), ["x1", "x2", "x3"])
        git(c, "checkout", "-q", "-b", "x1")
        self.allowed(self.run_hook(c, "git push -u origin x1 && gh pr create --fill"))
        git(c, "checkout", "-q", "feat")
        a = self.repo("repo-a", "main")
        self.blocked(self.run_hook(a, "cd ../repo-c && git checkout -b y && gh pr create"), "y", where=c)
        self.assertIn("y", self.marks(c))
        self.assertEqual(self.marks(a), [])
        for cmd, branch in [
            ("git checkout -B x4 && gh pr create", "x4"),
            ("git switch -c x5 && gh pr create", "x5"),
            ("git switch -C x6 && gh pr create", "x6"),
            ("git checkout -q -b x7 origin/main && gh pr create", "x7"),
            ("git checkout -b 'x8' && gh pr create", "x8"),
            ("/usr/bin/git switch -c x9 --track origin/x9; gh pr create", "x9"),
            ("git checkout main && git pull && git checkout -b x10 && gh pr create", "x10"),
            ("git checkout -b x11 && git checkout -b x12 && gh pr create", "x12"),
            ("(git checkout -b x13 && gh pr create)", "x13"),
            ("git checkout -b x14 && gh pr create --head topic-n1", "topic-n1"),
            ("git switch feat && gh pr create --head topic-n2", "topic-n2"),
            ("git checkout -b x15 && cd . && gh pr create --head topic-n3", "topic-n3"),
        ]:
            self.blocked(self.run_hook(c, cmd), branch, where=c, msg=cmd)
        git(c, "checkout", "-q", "-b", "sub")
        self.blocked(self.run_hook(c, "(pushd /tmp && ls); gh pr create"), "sub", where=c)
        self.assertNotIn("feat", self.marks(c))
        self.assertNotIn("main", self.marks(c))


class TheCommand(Nudge):
    def test_a_gh_pr_create_in_command_position_counts(self):
        a = self.repo("repo-a", "pos")
        for cmd in [
            "git push -u origin HEAD && gh pr create --fill",
            "false || gh pr create",
            "true; gh pr create",
            "git push\ngh pr create --fill",
            "url=$(gh pr create --fill) && echo $url",
            "( gh pr create )",
            "echo y | gh pr create",
            "GH_HOST=github.com gh pr create",
            "/opt/homebrew/bin/gh pr create",
            "gh pr create \\\n  --title x",
            "jq -r .url <<<\"$json\"\ngit push -u origin HEAD\ngh pr create --fill",
            "echo $((1<<2))\ngh pr create",
            "(( n <<= 1 ))\ngh pr create",
            "url=\"$(gh pr create --fill)\"",
            "echo \"PR: $(gh pr create --fill)\"",
            "GH_REPO=\"org/repo\" gh pr create",
            "env GH_HOST=x gh pr create",
            "command gh pr create",
            "exec gh pr create",
            "nohup gh pr create",
            "timeout 60 gh pr create",
            "timeout -s KILL 60 gh pr create",
            "GH_TOKEN=$(gh auth token) gh pr create --fill",
            "GH_TOKEN=\"$(gh auth token)\" gh pr create --fill",
            "env GH_TOKEN=$(gh auth token) gh pr create",
            "{ gh pr create; }",
            "! gh pr create",
            "if gh pr create; then echo ok; fi",
            "if false; then :; elif gh pr create; then :; fi",
            "if true; then gh pr create; fi",
            "if false; then :; else gh pr create; fi",
            "while gh pr create; do break; done",
            "until gh pr create; do :; done",
            "for i in 1; do gh pr create; done",
            "time gh pr create",
            "cat <<-EOF > notes.md\n\tbody\n\tEOF\ngh pr create",
            "cat <<A <<B\none\nA\ntwo\nB\ngh pr create",
            "gh pr new --fill",
            "gh pr create --title \"Add coupons\" --body \"$(cat <<'EOF'\n## Summary\n- adds coupons\n\n"
            "gh pr create is mentioned here too\nEOF\n)\"",
        ]:
            self.unmark(a)
            self.blocked(self.run_hook(a, cmd), "pos", msg=repr(cmd))

    def test_a_mention_that_is_no_command_passes_and_marks_nothing(self):
        a = self.repo("repo-a", "pos")
        for cmd in [
            "cat > brief.md <<'EOF'\nOpen it with:\ngh pr create --fill\nEOF",
            "cat <<-EOF > notes.md\n\tgh pr create\n\tEOF\nls",
            "cat <<A > a.md; cat <<B > b.md\none\nA\ngh pr create\nB\nls",
            "echo 'then run gh pr create'",
            "echo \"next: gh pr create --fill\"",
            "grep -rn 'gh pr create' .",
            "grep -rn gh.pr.create .",
            "echo `gh pr create`",
            "printf '%s\\n' \"Run `gh pr create` after review\"",
            "ls # then gh pr create",
            "git commit -m \"docs: say when to gh pr create\"",
            "echo gh pr create",
            "echo \"$(echo gh pr create)\"",
            "grep -c x <<<\"gh pr create\"",
            "env | grep 'gh pr create'",
            "command -v gh && echo 'gh pr create next'",
        ]:
            self.allowed(self.run_hook(a, cmd), msg=repr(cmd))
        self.assertEqual(self.marks(a), [])

    def test_a_large_heredoc_stays_well_inside_the_time_limit(self):
        a = self.repo("repo-a", "pos")
        body = "\n".join(f"line {i}: gh pr create is mentioned here" for i in range(20000))
        t0 = time.time()
        self.allowed(self.run_hook(a, f"cat > big.md <<'EOF'\n{body}\nEOF"))
        self.assertLess(time.time() - t0, 5)


class FailsOpen(Nudge):
    def test_a_folder_or_branch_that_cannot_be_read_allows_the_call_with_a_notice(self):
        a = self.repo("repo-a", "main")
        for cmd, notice in [
            ("cd \"$REPO\" && gh pr create", "cannot tell which directory"),
            ("cd - && gh pr create", "cannot tell which directory"),
            ("cd $(git rev-parse --show-toplevel) && gh pr create", "cannot tell which directory"),
            ("cd \"$(git rev-parse --show-toplevel)\" && gh pr create", "cannot tell which directory"),
            ("gh pr create --head \"$(git branch --show-current)\"", "cannot tell which branch"),
            ("cd /no/such/dir && gh pr create", "cannot enter /no/such/dir"),
            ("gh pr create --head", "cannot tell which branch"),
            ("gh pr create --head \"$BR\"", "cannot tell which branch"),
        ]:
            self.allowed(self.run_hook(a, cmd), notice, msg=cmd)
        notgit = self.tmp / "not-git"
        notgit.mkdir()
        self.allowed(self.run_hook(notgit, "gh pr create"), "is not a git checkout")
        stuck = self.repo("repo-stuck", "stuck")
        (stuck / ".git" / "gadfly-pr-nudged").mkdir()
        self.allowed(self.run_hook(stuck, "gh pr create"), "cannot record stuck in ")

    def test_a_checkout_switch_pushd_or_popd_it_cannot_follow_allows_the_call(self):
        b, c = self.repo("repo-b", "feat-b"), self.repo("repo-c", "feat")
        for cmd, notice in [
            ("git checkout main && gh pr create", "the git checkout before gh pr create leaves checked out"),
            ("git switch feat && gh pr create", "the git switch before gh pr create leaves checked out"),
            ("git switch --create x20 && gh pr create", "the git switch before gh pr create leaves checked out"),
            ("git -C ../repo-b checkout -b x21 && gh pr create",
             "the git checkout before gh pr create leaves checked out"),
            ("git checkout -b x22 && git checkout feat && gh pr create",
             "the git checkout before gh pr create leaves checked out"),
            ("(git checkout -b x23) && gh pr create", "the git checkout before gh pr create leaves checked out"),
            ("(cd ../repo-b && git switch -c x24); gh pr create",
             "the git switch before gh pr create leaves checked out"),
            ("git checkout -b x25 && cd ../repo-b && gh pr create", "after the cd that follows git checkout -b"),
            ("git checkout -b && gh pr create", "cannot tell which branch git checkout -b names"),
            ("git checkout -b x26$(date +%s) && gh pr create", "cannot tell which branch git checkout -b names"),
            ("git switch -c \"$BR\" && gh pr create", "cannot tell which branch git switch -c names"),
            ("pushd ../repo-b && gh pr create", "cannot tell which directory the pushd before gh pr create moves to"),
            ("popd && gh pr create", "cannot tell which directory the popd before gh pr create moves to"),
        ]:
            self.allowed(self.run_hook(c, cmd), notice, msg=cmd)
        self.assertEqual((self.marks(b), self.marks(c)), ([], []))

    def test_input_that_is_not_json(self):
        self.allowed(self.run_hook(self.tmp, raw="not json"), "hook input is not JSON")

    def test_no_jq(self):
        empty = self.tmp / "empty-bin"
        empty.mkdir()
        code, out, err = self.run_hook(self.tmp, "gh pr create", path=str(empty))
        self.assertEqual((code, out, err), (0, "", "gadfly-pr-nudge: jq is missing, so the pre-PR review nudge is off\n"))


class TheManifestOfTheHooks(unittest.TestCase):
    def test_hooks_json_runs_the_script_before_each_bash_call(self):
        hooks = json.loads((ROOT / "hooks" / "hooks.json").read_text())["hooks"]
        (entry,) = hooks["PreToolUse"]
        self.assertEqual(entry["matcher"], "Bash")
        (hook,) = [h for h in entry["hooks"] if h.get("command", "").endswith("/hooks/pr-nudge.sh")]
        self.assertEqual((hook["type"], hook["timeout"]), ("command", 10))
        self.assertTrue(os.access(HOOK, os.X_OK), "the hook is not executable")


if __name__ == "__main__":
    unittest.main()
