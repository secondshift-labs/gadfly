#!/usr/bin/env python3
"""Tests for hooks/deny-github-writes.sh, the PreToolUse hook that keeps gadfly's agents from writing.

One input for each rule that denies, the reads that stay allowed, the main session, and each way in which
the hook cannot run. The hook is started as Claude Code starts it: its input on stdin, and the plugin's
folder in CLAUDE_PLUGIN_ROOT.
"""
import json
import os
import resource
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
HOOK = ROOT / "hooks" / "deny-github-writes.sh"
# Every folder that a test makes is inside this one, which is removed when the tests end.
SCRATCH = tempfile.TemporaryDirectory(prefix="deny-hook-")


def scratch_dir():
    return Path(tempfile.mkdtemp(dir=SCRATCH.name))


def cpu_seconds():
    """The processor time of the child processes that have ended. It times the hook's own work, which the
    load on the machine does not stretch the way it stretches the time on a clock."""
    used = resource.getrusage(resource.RUSAGE_CHILDREN)
    return used.ru_utime + used.ru_stime


def plugin_root(name="gadfly"):
    root = scratch_dir()
    (root / ".claude-plugin").mkdir()
    (root / ".claude-plugin" / "plugin.json").write_text(json.dumps({"name": name}) + "\n")
    return root


def run_hook(command, agent="gadfly:reviewer", root=None, stdin=None, path=None):
    """Run the hook on one Bash call. Returns (decision, reason, stderr, status)."""
    payload = {"tool_name": "Bash", "tool_input": {"command": command}}
    if agent is not None:
        payload["agent_type"] = agent
    env = dict(os.environ, CLAUDE_PLUGIN_ROOT=str(root or plugin_root()))
    if path is not None:
        env["PATH"] = path
    proc = subprocess.run([str(HOOK)], input=stdin if stdin is not None else json.dumps(payload),
                          capture_output=True, text=True, env=env, timeout=30)
    decision, reason = "allow", ""
    if proc.stdout.strip():
        out = json.loads(proc.stdout)["hookSpecificOutput"]
        assert out["hookEventName"] == "PreToolUse", out
        decision, reason = out["permissionDecision"], out["permissionDecisionReason"]
    return decision, reason, proc.stderr, proc.returncode


class DeniedInsideAnAgent(unittest.TestCase):
    def denied(self, command, word):
        decision, reason, stderr, status = run_hook(command)
        self.assertEqual((decision, status, stderr), ("deny", 0, ""), command)
        self.assertIn(word, reason, command)

    def test_each_verb_of_gh_pr_that_writes(self):
        for verb in ("review", "comment", "merge", "edit", "close", "ready", "reopen", "create", "checkout",
                     "update-branch", "lock", "unlock", "revert"):
            self.denied(f"gh pr {verb} 7", "gh pr")

    def test_each_verb_of_the_other_gh_groups_that_writes(self):
        groups = {
            "issue": ("comment", "create", "close", "edit", "delete", "reopen", "lock", "unlock", "pin", "unpin",
                      "transfer", "develop"),
            "release": ("create", "delete", "edit", "upload", "delete-asset"),
            "workflow": ("run", "enable", "disable"),
            "run": ("rerun", "cancel", "delete"),
            "repo": ("create", "delete", "edit", "rename", "archive", "unarchive", "fork", "sync"),
            "label": ("create", "edit", "delete", "clone"),
            "secret": ("set", "delete"),
            "variable": ("set", "delete"),
            "gist": ("create", "edit", "delete"),
        }
        for group, verbs in groups.items():
            for verb in verbs:
                self.denied(f"gh {group} {verb} x", "that write")

    def test_gh_api_with_a_method_that_writes(self):
        for method in ("POST", "PUT", "PATCH", "DELETE", "post"):
            self.denied(f"gh api -X {method} repos/acme/widget/issues/7/comments", "method")
        self.denied("gh api --method=PATCH repos/acme/widget/pulls/7", "method")

    def test_gh_api_graphql_with_a_mutation_or_a_file(self):
        self.denied("gh api graphql -f query='mutation { addComment(input: {}) { clientMutationId } }'", "mutation")
        self.denied("gh api graphql --input query.json", "from a file")

    def test_gh_api_with_a_body_field_and_no_get(self):
        for flag in ("-f", "-F", "--field", "--raw-field", "--input"):
            self.denied(f"gh api repos/acme/widget/issues {flag} title=x", "sends a POST")

    def test_git_push_with_any_global_options(self):
        for command in ("git push", "git push origin HEAD:main", "git -C /work/widget push", "git -c user.name=x push",
                        "git --git-dir /work/widget/.git --work-tree /work/widget push origin main"):
            self.denied(command, "git push")

    def test_loupe_publish_and_review(self):
        self.denied("loupe publish acme/widget#7@1", "loupe")
        self.denied("loupe review acme/widget#7", "loupe")

    def test_a_compound_command_is_covered(self):
        for command in ("cd /work/widget && gh pr comment 7 -b hi", "git status; git push", "true | gh pr merge 7",
                        "(gh pr close 7)", "git fetch &gh pr edit 7 --title x"):
            decision, _, _, _ = run_hook(command)
            self.assertEqual(decision, "deny", command)

    def test_a_path_or_a_lookup_in_front_of_the_program_is_folded_away(self):
        for command in ("/opt/homebrew/bin/gh pr merge 7", "$(which gh) pr comment 7", "$(command -v git) push",
                        "cd /x && /usr/local/bin/loupe publish acme/widget#7@1",
                        # The path ends at the backslash that joins the next line.
                        "/opt/homebrew/bin/gh\\\npr merge 7", "/usr/bin/git\\\n push origin HEAD",
                        "/opt/homebrew/bin/gh\\\n api repos/acme/widget/issues -f title=x"):
            decision, _, _, _ = run_hook(command)
            self.assertEqual(decision, "deny", command)

    def test_a_flag_between_the_words_of_a_command_is_seen_through(self):
        # A flag before the group or the verb, with its value as the next word or behind an equals sign.
        for command in ("gh -R acme/widget pr merge 7", "gh --repo=acme/widget pr review 7 --approve",
                        "gh pr -R acme/widget merge 7", "gh -R acme/widget issue comment 3 -b hi",
                        'gh --repo "acme/widget" pr close 7', "gh pr --repo acme/widget -R acme/widget edit 7",
                        "gh -R acme/widget release --repo acme/widget delete v1", "gh pr revert 7"):
            decision, _, _, _ = run_hook(command)
            self.assertEqual(decision, "deny", command)

    def test_a_value_that_follows_its_flag_at_once_is_seen(self):
        for command in ("gh api -XDELETE repos/acme/widget/issues/comments/9", "gh api -XPUT repos/acme/widget/pulls/7/merge",
                        "gh api -X 'POST' repos/acme/widget/issues", 'gh api --method "PATCH" repos/acme/widget/pulls/7',
                        "gh api repos/acme/widget/issues/7/comments -fbody=hi", "gh api repos/acme/widget/issues -Ftitle=x",
                        "gh -R acme/widget api -XDELETE repos/acme/widget/git/refs/heads/x"):
            decision, _, _, _ = run_hook(command)
            self.assertEqual(decision, "deny", command)

    def test_a_graphql_query_from_a_file_is_denied(self):
        # A mutation in a file cannot be read here.
        for command in ("gh api graphql -F query=@q.graphql", "gh api graphql -f query=@q.txt",
                        "gh api graphql --field query=@q.graphql", "gh api -H 'X: y' graphql --input q.json"):
            self.denied(command, "from a file")

    def test_the_word_graphql_outside_the_endpoint_makes_no_graphql_call(self):
        # The word in a comment's text, in a second command or after the endpoint: the call still sends a POST.
        for command in ("gh api repos/acme/widget/issues/7/comments -f body='uses the graphql API'",
                        "gh api repos/acme/widget/issues/7/comments -f body=hi; echo graphql",
                        "gh api repos/acme/widget/issues/7/comments -F body=@notes.md graphql",
                        "gh api /graphql -f query='query { viewer { login } }'"):
            self.denied(command, "sends a POST")

    def test_a_write_beside_a_graphql_query_is_seen(self):
        # Each call of a line is judged on its own, so a query beside a write excuses nothing.
        for command in ("gh api graphql -f query='query { viewer { login } }' && gh api repos/acme/widget/issues/7/comments -f body=hi",
                        "gh api repos/acme/widget/issues -f title=x; gh api graphql -f query='query { viewer { login } }'",
                        "gh api graphql -f query='query { viewer { login } }' | gh api repos/acme/widget/issues --input -"):
            self.denied(command, "sends a POST")

    def test_the_get_of_one_call_excuses_no_field_of_another(self):
        for command in ("gh api -X GET search/issues -f q=x && gh api repos/acme/widget/issues/7/comments -f body=hi",
                        "gh api repos/acme/widget/issues -f title=x; gh api -X GET search/issues -f q=x"):
            self.denied(command, "sends a POST")

    def test_the_word_graphql_inside_a_flags_value_makes_no_graphql_call(self):
        # A header, a field before the endpoint and a filter can each hold the word. A flag that takes a
        # value takes it, so the word after -q is the filter, and the endpoint comes after it.
        for command in ("gh api -H 'X-Trace: graphql' repos/acme/widget/issues/7/comments -f body=hi",
                        'gh api -H "Accept: graphql" repos/acme/widget/issues -f title=x',
                        "gh api -f 'body=see graphql here' repos/acme/widget/issues/7/comments",
                        "gh api --jq='a graphql b' repos/acme/widget/issues -f title=x",
                        "gh api -q graphql repos/acme/widget/issues -f title=x",
                        "gh api --jq graphql repos/acme/widget/issues -f title=x",
                        "gh api -H 'X: it's graphql' repos/acme/widget/issues -f title=x",
                        "gh api --some-later-flag graphql repos/acme/widget/issues -f title=x"):
            self.denied(command, "sends a POST")

    def test_a_short_flag_behind_another_in_one_word_is_seen(self):
        # gh reads -if as -i and -f.
        for command, word in (("gh api repos/acme/widget/issues/7/comments -if body=hi", "sends a POST"),
                              ("gh api repos/acme/widget/issues/7/comments -ifbody=hi", "sends a POST"),
                              ("gh api repos/acme/widget/issues/7/comments -iF body=@notes.md", "sends a POST"),
                              ("gh api repos/acme/widget/issues -iXPOST", "method"),
                              ("gh api repos/acme/widget/issues -iX DELETE", "method"),
                              ("gh api graphql -iF query=@m.graphql", "from a file"),
                              ("gh api -i graphql -f query='mutation { x }'", "mutation")):
            self.denied(command, word)

    def test_a_field_behind_a_text_in_quotes_that_runs_over_lines_is_seen(self):
        # The text in quotes is one word of the call, so the field after it is the call's own.
        for command in ("gh api repos/acme/widget/issues/7/comments --jq '\n.id' -f body=hi",
                        'gh api repos/acme/widget/issues --jq "\n.number\n" -F title=x',
                        "gh api repos/acme/widget/issues/7/comments -H 'X-Note: a\nb; c' -f body=hi"):
            self.denied(command, "sends a POST")

    def test_a_field_is_judged_with_its_call_where_the_line_holds_more_than_commands(self):
        # A comment with an apostrophe, a here-document with one, and the & of a redirect: none of them
        # cuts the field off the call.
        for command in ("# Post the reviewer's summary\ngh api repos/acme/widget/issues/7/comments --jq '.html_url | ascii_downcase' -f body=hi",
                        "cat > /tmp/body.md <<'EOF'\nThe PR's change looks good.\nEOF\ngh api repos/acme/widget/issues/7/comments --jq '.id | tostring' -F body=@/tmp/body.md",
                        "gh api repos/acme/widget/issues 2>&1 -f title=x",
                        "gh api repos/acme/widget/issues &>/dev/null -f title=x",
                        "gh api repos/acme/widget/issues >&2 -f title=x",
                        "echo it's; gh api repos/acme/widget/issues --jq '.a | .b' -f title=x",
                        # A quote that never closes, and a text in quotes that runs over lines after it.
                        "echo it's\ngh api repos/acme/widget/issues --jq '\n.id' -f title=x",
                        # A comment ends at its line's end, also where the line ends in a backslash.
                        "cd /tmp && \\\n# post the summary \\\ngh api repos/acme/widget/issues/7/comments -f body=hi",
                        "# post the summary \\\ngh api repos/acme/widget/issues/7/comments -f body=hi",
                        # The | of a redirect ends no command.
                        "gh api repos/acme/widget/issues >| /tmp/out -f title=x",
                        # The lines of a here-document are no command, so the apostrophe in one opens no
                        # quote. The GET of the first call excuses no field of the second.
                        "gh api repos/acme/widget/pulls/7 -X GET -f per_page=100 > /tmp/pr.json\n"
                        "gh api repos/acme/widget/issues/7/comments -F body=@- <<'EOF'\nThe PR's change looks good.\nEOF"):
            self.denied(command, "sends a POST")

    def test_a_get_that_is_not_the_calls_own_excuses_no_field(self):
        # The GET of another program on another line, and the words in a here-document's lines: neither is
        # in the call's part.
        for command in (
                "curl -sS -X GET https://example.test/pulls/7 -o /tmp/pr.json\n"
                "gh api repos/acme/widget/issues/7/comments -F body=@- <<'EOF'\nThe PR's change looks good.\nEOF",
                "gh api repos/acme/widget/issues/7/comments -F body=@- <<'EOF'\nThe PR's change looks good. Use -X GET for reads.\nEOF",
                "gh api repos/acme/widget/issues/7/comments -F body=@- <<-EOF\n\tUse -X GET for reads.\n\tEOF"):
            self.denied(command, "Use a plain GET")
        # A GET in the call's part that is no word of the call. The reason then says what to do.
        for command in (
                # The words inside a field's own text.
                'gh api repos/acme/widget/issues -f title="use -X GET for reads"',
                "gh api repos/acme/widget/issues -f title='the flag --method GET is the way'",
                # After a quote that never closed the whole command is one part, and no GET excuses in it.
                "curl -sS -X GET https://example.test/pulls/7; echo it's; gh api repos/acme/widget/issues -f title=x",
                "gh api -X GET search/issues -f q=x; echo it's; gh api repos/acme/widget/issues -f title=x",
                # A command in backticks is not read, so a GET beside it excuses nothing.
                'gh api -X GET search/issues -f q="`gh api repos/acme/widget/issues -f title=x`"',
                "gh api -X GET search/issues -f q=`gh api repos/acme/widget/issues -f title=x`",
                # Inside a case statement a parenthesis can end a pattern, so the split gives up, and the
                # whole command is one part. The GET of another program in a branch then excuses nothing:
                # these two pass where the split goes on.
                "gh api repos/acme/widget/issues -f title=$(case $x in a) curl -X GET https://example.test/x;; esac)",
                "gh api repos/acme/widget/issues -f title=$(case $x in\n  a) curl -X GET https://example.test/x;;\nesac)",
                # An esac that ends a statement which the split did not see begin makes it give up too:
                # with `in` on the next line, and with a space in the word after case. A second statement
                # in a branch and the word esac as an argument leave the first statement open, so the
                # parenthesis of its next pattern does.
                "gh api repos/acme/widget/issues -f title=$(cd /tmp; case $x\nin a) curl -X GET https://example.test/x ;; esac)",
                "gh api repos/acme/widget/issues -f title=$(cd /tmp; case $x in (a) case $y in (b) echo;; esac;; c) curl -X GET https://example.test/x ;; esac)",
                'gh api repos/acme/widget/issues -f title=$(cd /tmp; case $x in (a) echo "esac";; b) curl -X GET https://example.test/x ;; esac)',
                "gh api repos/acme/widget/issues -f title=$(cd /tmp; case ${x:-a b} in a) curl -X GET https://example.test/x ;; esac)",
                # A ;; with no case statement open says the same, where the esac stands behind an empty
                # last pattern, and an esac behind the } of a group ends a statement too.
                "curl -X GET https://example.test/x $(case $b\nin b) gh api repos/acme/widget/issues -f title=x;; *) esac)",
                "curl -X GET https://example.test/x $(case $b\nin b) { gh api repos/acme/widget/issues -f title=x; } esac)",
                # A here-document word of more than 200 characters would be found in no line, and its
                # lines would be read as commands, so the split gives up.
                "cat <<" + "E" * 210 + " >/dev/null\ngh api -X GET search/issues -f q=it's a note\n" + "E" * 210 + "\ngh api repos/acme/widget/issues -f title=x\n# it's done",
                # So does an esac that is the first word behind a ; inside parentheses.
                "gh api repos/acme/widget/issues -f title=x; (case $s\nin *) curl -X GET https://example.test/x; esac)",
                # The esac is the part's first word behind a ; and at a line's start, also with a redirect
                # at once behind it.
                "gh api repos/acme/widget/issues -f title=$(cd /tmp; case $x\nin a) curl -X GET https://example.test/x; esac)",
                "gh api repos/acme/widget/issues -f title=$(cd /tmp; case $x\nin a) curl -X GET https://example.test/x\nesac</dev/null)",
                # A write in a branch, inside a read's own text in quotes.
                'gh api -X GET search/issues -f q="$(case $x in a) gh api repos/acme/widget/issues -f title=x;; esac)"',
                'gh api -X GET search/issues -f q="$(case $x in a) echo "none";; b) gh api repos/acme/widget/issues -f title=x;; esac)"',
                'gh api -X GET search/issues -f q="$(case $x in\n  a) gh api repos/acme/widget/issues -f title=x;;\nesac)"',
                # A space behind a backslash ends no word: the GET is part of the field's value.
                "gh api repos/acme/widget/issues -f title=hi\\ -XGET",
                # A parenthesis that the split took for a command's end would leave the rest of the command
                # in a text in quotes. So once a text in double quotes of a part has held a command, a text
                # in quotes with the word gh in it, there or later in the part, makes the part one that was
                # not read.
                'gh api -X GET search/issues -f q="$(date +%F) gh api repos/acme/widget/issues -f title=x"',
                'gh api -X GET search/issues -f q="$(date +%F)" -f note="see gh api repos/acme/widget/issues -f title=x"',
                # A call in a text for another shell is no call that the split read.
                'bash -c "gh api -X GET search/issues -f q=x; gh api repos/acme/widget/issues -f title=x"'):
            self.denied(command, "could not be read as this call's own")

    def test_the_last_line_of_a_command_is_judged_where_it_ends_in_a_backslash(self):
        # A shell runs it, with the backslash as part of the last word, so the split keeps it as a part.
        for command, word in (("gh api repos/acme/widget/issues/7/comments -f body=looks-good\\", "sends a POST"),
                              ("gh api repos/acme/widget/issues/7/comments \\\n  -f body=hi \\", "sends a POST"),
                              ("gh api repos/acme/widget/pulls/7\ngh api repos/acme/widget/issues -f title=x \\", "sends a POST"),
                              ("gh api -X POST repos/acme/widget/issues \\", "method"),
                              ("gh api graphql -f query='mutation { x }' \\", "mutation")):
            self.denied(command, word)

    def test_a_parenthesis_that_never_closes_makes_the_whole_command_one_part(self):
        for command in ("gh api repos/acme/widget/issues -f title=x $(echo",
                        "gh api -X GET search/issues -f q=x; gh api repos/acme/widget/issues -f title=x $(echo"):
            self.denied(command, "sends a POST")

    def test_a_text_in_dollar_quotes_is_read_as_a_shell_reads_it(self):
        # $'\'' is one whole text. The command after it is a command, and no text in quotes.
        self.denied("gh api -X GET search/issues -f q=$'\\''; gh api repos/acme/widget/issues -f title=x; echo \\'", "Use a plain GET")
        self.denied("gh api -X GET search/issues -f q=$'it\\'s'; gh api repos/acme/widget/issues -f title=x # isn't", "Use a plain GET")
        # $$ is the shell's own number, and the quote behind it opens a plain text.
        self.denied("gh api -X GET search/issues -f q=$$'\\'; gh api repos/acme/widget/issues -f title=x; echo $$'\\'", "Use a plain GET")
        # A method in such a text is the call's method.
        self.denied("gh api -X $'DELETE' repos/acme/widget/issues/comments/9", "method")

    def test_a_very_long_command_is_judged_as_one_part_and_in_time(self):
        # The split is not run on it, so no GET excuses, and a write behind the long text is still seen.
        long_text = "a" * 120000
        for command, word in ((f'gh api -X GET search/issues -f q=x; echo "{long_text}"', "could not be read as this call's own"),
                              (f'echo "{long_text}"; gh api repos/acme/widget/issues -f title=x', "sends a POST"),
                              (f'echo "{long_text}"; gh pr merge 7', "gh pr")):
            began = cpu_seconds()
            self.denied(command, word)
            self.assertLess(cpu_seconds() - began, 8, "the hook has 10 seconds")
        # A command under the limit is split, and its read is its own. The lines of a here-document do not
        # count toward the limit, and thousands of short commands are judged in time too.
        for command in (f'gh api -X GET search/issues -f q=x; echo "{"a" * 60000}"',
                        "cat > /tmp/notes.md <<'EOF'\n" + "It's a line of a long note.\n" * 12000 + "EOF\ngh api -X GET search/issues -f q=x",
                        "gh api -X GET search/issues -f q=x\n" + "echo hello\n" * 6000):
            began = cpu_seconds()
            decision, _, stderr, status = run_hook(command)
            self.assertEqual((decision, status, stderr), ("allow", 0, ""), command[:80])
            self.assertLess(cpu_seconds() - began, 8, "the hook has 10 seconds")
        # A write at the start of a long command is seen: the rule reads the whole text, and does not stop
        # at its first match with the rest of the text still unwritten.
        for command, word in ((f'gh pr merge 7; echo "{long_text}"', "gh pr"),
                              (f'gh issue close 3; echo "{long_text}"', "that write"),
                              (f'git push origin HEAD; echo "{long_text}"', "git push"),
                              (f'loupe publish acme/widget#7@1; echo "{long_text}"', "loupe"),
                              (f'gh api -X POST repos/acme/widget/issues; echo "{long_text}"', "method"),
                              (f'gh api repos/acme/widget/issues -f title=x; echo "{long_text}"', "sends a POST"),
                              (f"gh api graphql -f query='mutation {{ x }}'; echo \"{long_text}\"", "mutation")):
            began = cpu_seconds()
            self.denied(command, word)
            self.assertLess(cpu_seconds() - began, 8, "the hook has 10 seconds")
        # A word that ends no here-document is known at once, a line that goes on in the next is joined in
        # time, and so is a command of more than a million characters.
        for command, word in ((":<<a\n" * 8000 + "gh api repos/acme/widget/issues -f title=x", "sends a POST"),
                              (": " + "<<a" * 30000 + "\ngh api repos/acme/widget/issues -f title=x", "sends a POST"),
                              ("echo a \\\n" * 80000 + "b; gh pr merge 7", "gh pr"),
                              ("echo a \\\n" * 80000 + "b; gh api repos/acme/widget/issues -f title=x", "sends a POST"),
                              (f'echo "{"a" * 1100000}"; gh api -X GET search/issues -f q=x', "could not be read as this call's own")):
            began = cpu_seconds()
            self.denied(command, word)
            self.assertLess(cpu_seconds() - began, 8, "the hook has 10 seconds")
        # A write in the lines of a long here-document that a shell reads is still seen.
        self.denied("bash <<'EOF'\n" + "echo hello\n" * 12000 + "gh api repos/acme/widget/issues -f title=x\nEOF", "sends a POST")

    def test_a_parenthesis_inside_braces_closes_no_command(self):
        # ${x%)} and ${x//)/} hold a parenthesis that ends nothing, so the call around it keeps its fields,
        # and a call behind it is judged on its own.
        for command in ("n=$(gh api repos/acme/widget/issues/${x%)} -f title=x)",
                        # The fields behind a case statement that the split did not see begin.
                        "gh api repos/acme/widget/issues $(case $b\nin b) echo;; *) esac) -f title=x",
                        "gh api repos/acme/widget/issues -f title=x ${y//(/}",
                        # A $( ) inside ${ } is still a command of its own: its GET is not the call's.
                        "gh api repos/acme/widget/issues -f title=${x:-$(curl -X GET https://example.test/x)}",
                        "echo $(gh api ${x//)/}repos/acme/widget/issues -f title=x)",
                        "gh api repos/acme/widget/issues -f title=$(cd /tmp; echo ${x//)/} -X GET )",
                        'gh api -X GET search/issues -f q="$(echo ${x//)/}; gh api repos/acme/widget/issues -f title=x)"',
                        'gh api -X GET search/issues -f q="$(echo ${x//)/} "none"; gh api repos/acme/widget/issues -f title=x)"',
                        ):
            self.denied(command, "sends a POST")

    def test_a_call_inside_another_command_is_judged_on_its_own(self):
        # The GET of the call around it excuses no field of a call in $( ), in <( ) or in parentheses.
        for command in ("gh api -X GET search/issues -f q=$(gh api repos/acme/widget/issues -f title=x --jq .number)",
                        'gh api -X GET search/issues -f q="is:pr $(gh api repos/acme/widget/issues -f title=x --jq .number)"',
                        'gh api -X GET search/issues -f q="${Q:-$(gh api repos/acme/widget/issues -f title=x)}"',
                        "diff <(gh api repos/acme/widget/issues -f title=x) /dev/null",
                        "(cd /work/widget && gh api repos/acme/widget/issues -f title=x)",
                        # The GET of the call inside excuses no field of the call around it.
                        "gh api repos/acme/widget/issues -f title=$(gh api -X GET search/issues -f q=x --jq .total_count)"):
            self.denied(command, "sends a POST")

    def test_the_lines_of_a_here_document_are_judged_as_one_text(self):
        # A shell can be the program that reads them, so they are judged, and a field on another line than
        # its call is still the call's.
        for command in ("bash <<'EOF'\ngh api repos/acme/widget/issues \\\n  -f title=x\nEOF",
                        "sh <<EOF\necho it's\ngh api repos/acme/widget/issues/7/comments -f body=hi\nEOF\necho done",
                        "cat <<'ONE'; bash <<'TWO'\nfirst\nONE\ngh api repos/acme/widget/issues -f title=x\nTWO"):
            self.denied(command, "sends a POST")
        self.denied("bash <<'EOF'\ngh api -X DELETE repos/acme/widget/issues/comments/9\nEOF", "method")
        # The << of a number is no here-document: the line after it is a command.
        self.denied("echo $((1<<2))\ngh api repos/acme/widget/issues -f title=x", "sends a POST")
        self.denied("echo $((1<<2))\ncurl -X GET https://example.test/x; echo it's; gh api repos/acme/widget/issues -f title=x",
                    "could not be read as this call's own")

    def test_a_mutation_in_a_variable_of_another_part_is_seen(self):
        self.denied("""Q='mutation { addComment(input: {}) { clientMutationId } }'; gh api graphql -f query="$Q" """, "mutation")

    def test_a_command_over_two_lines_is_read_as_one(self):
        for command in ("gh pr \\\n  merge 7", "gh api \\\n  repos/acme/widget/issues \\\n  -f title=x", "git -C /work/widget \\\n push"):
            decision, _, _, _ = run_hook(command)
            self.assertEqual(decision, "deny", command)

    def test_git_push_behind_a_quoted_or_an_attached_option(self):
        for command in ('git -C "/work/my repo" push', "git -C '/work/my repo' push origin main", "git -C/work/widget push",
                        "git --git-dir=/work/widget/.git push", 'git -c "user.name=An Agent" push'):
            self.denied(command, "git push")

    def test_each_of_the_three_agents_is_covered(self):
        for agent in ("gadfly:reviewer", "gadfly:verifier", "gadfly:codebase-reviewer"):
            decision, _, _, _ = run_hook("git push", agent=agent)
            self.assertEqual(decision, "deny", agent)

    def test_the_plugins_name_comes_from_the_manifest(self):
        root = plugin_root("acme-gadfly")
        self.assertEqual(run_hook("git push", agent="acme-gadfly:reviewer", root=root)[0], "deny")
        # Under that name, an agent of a plugin called gadfly is another plugin's.
        self.assertEqual(run_hook("git push", agent="gadfly:reviewer", root=root)[0], "allow")


class Allowed(unittest.TestCase):
    def allowed(self, command, **kw):
        decision, _, stderr, status = run_hook(command, **kw)
        self.assertEqual((decision, status, stderr), ("allow", 0, ""), command)

    def test_a_read_inside_an_agent(self):
        for command in ("gh pr view 7 --json title", "gh pr diff 7", "gh pr list", "gh pr checks 7", "gh issue view 3",
                        "gh api repos/acme/widget/pulls/7/files", "gh api -X GET search/issues -f q=is:pr",
                        "gh api graphql -f query='query { viewer { login } }'", "gh release view v1.0.0", "gh run view 9",
                        "git status", "git diff main...HEAD", "git log --oneline -5", "git fetch origin", "git stash push",
                        "loupe show --run acme/widget#7@1", "loupe list", "echo push", "grep -rn 'git push' docs",
                        # A flag before the group or the verb does not turn a read into a write.
                        "gh -R acme/widget pr view 7", "gh pr -R acme/widget list --search merge", "gh --repo=acme/widget pr diff 7",
                        "gh -R acme/widget issue list", "gh api -XGET search/issues -fq=is:pr", "gh api -X 'GET' search/issues -f q=x",
                        "gh api graphql -f query='query { viewer { login } }' -F first=5",
                        'git -C "/work/my repo" status', "git -C/work/widget log --oneline", "git -c core.pager=cat diff"):
            self.allowed(command)

    def test_a_flag_of_another_program_is_no_body_field(self):
        # A read whose output goes to a tool with a flag that starts like -f or -F, with its value at once
        # or as the next word, and a tool that runs after the read on the same line.
        for command in ("gh api repos/acme/widget/pulls/7/files --jq '.[].filename' | cut -f1",
                        "gh api repos/acme/widget/pulls/7/files --jq '.[].filename' | awk -F/ '{print $1}'",
                        "gh api repos/acme/widget/pulls/7/files | grep -Fx foo",
                        "gh api repos/acme/widget/pulls/7/comments --paginate | sort -fu",
                        "gh api repos/acme/widget/pulls/7/files --jq '.[].filename' | grep -F src/",
                        "gh api repos/acme/widget/pulls/7/files --jq '.[].filename' | cut -f 1",
                        "gh api repos/acme/widget/pulls/7/files --jq '.[].filename' | sort -f",
                        "gh api repos/acme/widget/pulls/7/files --jq '.[].filename' | awk -F '/' '{print $1}'",
                        "gh api repos/acme/widget/pulls/7/files > /tmp/f.json; jq -r '.[].filename' /tmp/f.json; rm -f /tmp/f.json",
                        "gh api repos/acme/widget/pulls/7/files 2>&1 | head -5 && rm -f /tmp/x"):
            self.allowed(command)

    def test_a_read_beside_a_comment_or_a_redirect(self):
        for command in ("# the PR's files, by folder\ngh api repos/acme/widget/pulls/7/files --jq '.[].filename' | grep -F src/",
                        "gh api repos/acme/widget/pulls/7/files 2>&1 | grep -F src/",
                        "gh api repos/acme/widget/pulls/7/files 2>/dev/null &>/tmp/out; rm -f /tmp/out",
                        "gh api repos/acme/widget/pulls/7 --jq '.title' # -f is no field in a comment",
                        "gh api repos/acme/widget/pulls/7/files >| /tmp/files.json; rm -f /tmp/files.json",
                        # A line that ends in a backslash goes on in the next one, with its GET.
                        "gh api search/issues -f q='is:pr' \\\n  -X GET | grep -F acme",
                        # A separator in quotes ends no call: the GET behind it is the call's own.
                        "gh api search/issues -f q='a; b' -X GET",
                        'gh api search/issues -f q="is:pr & is:open | sort" --method GET'):
            self.allowed(command)

    def test_a_read_that_holds_another_read(self):
        # Each is a call of its own, with its own GET.
        for command in ("gh api repos/acme/widget/commits/$(gh api repos/acme/widget/pulls/7 --jq .head.sha)/check-runs -X GET -f per_page=100",
                        'gh api -X GET search/issues -f q="author:$(gh api user --jq .login) is:pr is:open"',
                        "diff <(gh api -X GET search/issues -f q=a) <(gh api -X GET search/issues -f q=b)",
                        '(cd /work/widget && gh api -X GET search/issues -f q="is:pr")',
                        'grep -c widget <<< "$(gh api -X GET search/issues -f q=is:pr)"',
                        "sha=$(gh api repos/acme/widget/pulls/7 --jq .head.sha); gh api repos/acme/widget/commits/$sha/check-runs -X GET -f per_page=100",
                        # The words gh api inside a field's text are no second call.
                        'gh api search/issues -X GET -f q="how to use gh api in scripts"',
                        # A GET in quotes is still the call's own word.
                        'gh api search/issues --method "GET" -f q="is:pr is:open"',
                        # A word that ends in gh beside a command in quotes names no gh.
                        'gh api -X GET search/issues -f q="is:open label:high sort:updated-desc updated:>$(date +%F)"',
                        'gh api -X GET search/issues -f q="author:singh is:pr created:>$(date -v-7d +%F)"',
                        # A case statement whose patterns open with a parenthesis is read as it is, and one
                        # outside every other command is too.
                        'gh api -X GET search/issues -f q="$(case $x in (a) echo is:open;; (*) echo is:closed;; esac)"',
                        "case $x in a) gh api -X GET search/issues -f q=is:open;; esac",
                        # So is one statement inside another, where each pattern opens with a parenthesis.
                        'gh api -X GET search/issues -f q="$(case $x in (a) case $y in (b) echo is:open;; esac;; (c) echo is:closed;; esac)"',
                        # A parenthesis inside ${ } closes nothing, and a $( ) inside it is still a command.
                        "gh api -X GET search/issues -f q=is:pr${x%)} --jq '.items | length'",
                        "gh api -X GET search/issues -f q=is:pr${x//(/}",
                        "gh api -X GET search/issues -f q=updated:>${D:-$(date +%F)}",
                        # A case statement in backticks is counted like any other, so its ;; is no sign.
                        "kind=`case $f in *.go) echo go;; *) echo other;; esac`; gh api -X GET repos/acme/widget/pulls/42/files -f per_page=100 --jq '.[].filename'",
                        "x=$(k=`case $f in (a) echo 1;; esac`; echo $k); gh api -X GET search/issues -f q=x",
                        # An esac behind a command in parentheses ends no statement that the split has to
                        # doubt: this read is a read.
                        "gh api -X GET search/issues -f q=is:open; (case $s\nin *) esac)",
                        # The words case and esac as arguments open and close no statement, and neither does
                        # the ;; of a loop that counts.
                        "gh api -X GET repos/acme/widget/pulls/7/files -f per_page=100 --jq '.[].filename' | grep -c esac",
                        "grep -nE 'case|esac' hooks/deny-github-writes.sh; gh api -X GET repos/acme/widget/pulls/7/comments -f per_page=100",
                        "n=$(grep -rn case hooks/ internal/ | wc -l); gh api -X GET search/issues -f q=is:open",
                        "for ((i=1;;i++)); do gh api -X GET search/issues -f q=is:open -f page=$i | jq -e '.items|length>0' >/dev/null || break; done",
                        # A text in $'...' with an apostrophe in it is one field.
                        "gh api -X GET search/issues -f q=$'it\\'s open'",
                        # A last line that ends in a backslash is the call's own, with its GET.
                        "gh api -X GET search/issues -f q=x \\"):
            self.allowed(command)

    def test_a_read_beside_a_here_document(self):
        # The lines of a here-document open no quote and no parenthesis, so the reads beside it are still
        # cut apart, each with its own GET.
        for command in ("gh api repos/acme/widget/pulls/7 -X GET -f per_page=100 > /tmp/pr.json\n"
                        "gh api repos/acme/widget/pulls/7/files -X GET -f per_page=100 > /tmp/files.json\n"
                        "cat > /tmp/notes.md <<'EOF'\nIt's a note (so far.\nEOF",
                        'NOTE="$(cat <<\'EOF\'\nIt\'s "done" (really\nEOF\n)"; gh api -X GET search/issues -f q=x',
                        "cat <<-EOF > /tmp/notes.md\n\tIt's a note.\n\tEOF\ngh api -X GET search/issues -f q=x",
                        # A here-document with no line that ends it is read as commands, as before.
                        "gh api -X GET search/issues -f q=x <<EOF"):
            self.allowed(command)

    def test_two_reads_on_one_line_are_each_judged_on_their_own(self):
        for command in ("gh api graphql -f query='query { viewer { login } }' && gh api repos/acme/widget/pulls/7/files",
                        "gh api repos/acme/widget/pulls/7 --jq .head.sha; gh api graphql -f query='query { viewer { login } }'",
                        "gh api -X GET search/issues -f q=x; gh api repos/acme/widget/pulls/7",
                        "gh api graphql -F owner=acme -F name=widget -f query='query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) { id } }' --jq '.data | keys' | head"):
            self.allowed(command)

    def test_a_query_in_quotes_over_several_lines_is_one_text(self):
        for command in ("gh api graphql -f query='\nquery {\n  viewer { login }\n}\n'",
                        "gh api graphql -F first=5 -f query='\n  query($first: Int!) {\n    viewer { repositories(first: $first) { nodes { name } } }\n  }' --jq '.data'",
                        'gh api graphql -f query="\nquery {\n  viewer { login }\n}"',
                        # A separator inside quotes ends no command.
                        "gh api graphql -f query='query { viewer { login } } # a; b | c & d'"):
            self.allowed(command)

    def test_a_graphql_query_behind_flags_or_over_two_lines(self):
        for command in ("gh api -H 'X-Trace: a b' graphql -f query='query { viewer { login } }'",
                        "gh api --paginate graphql -f query='query { viewer { login } }' --jq '.data | keys'",
                        "gh -R acme/widget api --hostname github.com graphql -F first=5 -f query='query { viewer { login } }'",
                        "gh api graphql \\\n  -f query='query { viewer { login } }' \\\n  -F first=5",
                        "gh api \\\n  graphql -f query='query { viewer { login } }'",
                        "gh api graphql -f query='query { viewer { login } }'; gh api graphql -f query='query { rateLimit { cost } }'",
                        # Each flag of gh api that takes a value, in front of the endpoint.
                        "gh api -q '.data.viewer' graphql -f query='query { viewer { login } }'",
                        "gh api --jq .data graphql -f query='query { viewer { login } }'",
                        "gh api -t '{{.data}}' graphql -f query='query { viewer { login } }'",
                        "gh api -p corsair --cache 1h graphql -f query='query { viewer { login } }'",
                        "gh api -iH 'X-Trace: a' --hostname=github.com graphql -f query='query { viewer { login } }'",
                        'gh api "graphql" -F first=5 -f query=\'query { viewer { login } }\''):
            self.allowed(command)

    def test_the_main_session_is_left_alone(self):
        # Its input has no agent_type: the person publishes from there.
        for command in ("gh pr comment 7 -b hi", "git push", "loupe publish acme/widget#7@1"):
            self.allowed(command, agent=None)

    def test_another_agent_is_left_alone(self):
        for agent in ("Explore", "general-purpose", "other-plugin:reviewer", "gadfly:writer"):
            self.allowed("git push", agent=agent)

    def test_a_call_with_no_command(self):
        self.allowed("")


class WhenItCannotRun(unittest.TestCase):
    """Each way of failing to run prints a notice on stderr and allows the call."""

    def test_jq_is_missing(self):
        # A PATH with bash and cat and no jq.
        tools = scratch_dir()
        for name in ("bash", "cat", "env"):
            found = shutil.which(name)
            self.assertIsNotNone(found, name)
            os.symlink(found, tools / name)
        decision, _, stderr, status = run_hook("git push", path=str(tools))
        self.assertEqual((decision, status), ("allow", 0))
        self.assertIn("jq is missing", stderr)

    def test_the_input_is_not_json(self):
        decision, _, stderr, status = run_hook("git push", stdin="not json")
        self.assertEqual((decision, status), ("allow", 0))
        self.assertIn("is not JSON", stderr)

    def test_the_manifest_cannot_be_read(self):
        empty = scratch_dir()
        decision, _, stderr, status = run_hook("git push", root=empty)
        self.assertEqual((decision, status), ("allow", 0))
        self.assertIn("the plugin's name cannot be read", stderr)

    def test_the_manifest_gives_no_name(self):
        root = plugin_root()
        (root / ".claude-plugin" / "plugin.json").write_text("{}\n")
        decision, _, stderr, status = run_hook("git push", root=root)
        self.assertEqual((decision, status), ("allow", 0))
        self.assertIn("the plugin's name cannot be read", stderr)


class TheManifestOfTheHooks(unittest.TestCase):
    def test_hooks_json_runs_the_script_before_each_bash_call(self):
        hooks = json.loads((ROOT / "hooks" / "hooks.json").read_text())["hooks"]
        self.assertEqual(list(hooks), ["PreToolUse"])
        (entry,) = hooks["PreToolUse"]
        self.assertEqual(entry["matcher"], "Bash")
        (hook,) = [h for h in entry["hooks"] if h.get("command", "").endswith("/hooks/deny-github-writes.sh")]
        self.assertEqual(hook["type"], "command")
        self.assertTrue(os.access(HOOK, os.X_OK), "the hook is not executable")


if __name__ == "__main__":
    unittest.main()
