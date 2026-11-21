import contextlib
import importlib.util
import io
import json
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("skill_call", ROOT / "bench" / "skill_call.py")
skill_call = importlib.util.module_from_spec(spec)
spec.loader.exec_module(skill_call)


def write_run(runs, run_id, started, events, harness="claude", prompt=""):
    (runs / f"{run_id}.json").write_text(json.dumps(
        {"id": run_id, "harness": harness, "startedAt": started, "prompt": prompt}))
    (runs / f"{run_id}.events.jsonl").write_text("\n".join(json.dumps(e) for e in events) + "\n")


def init(plugin_path):
    return {"type": "system", "subtype": "init", "plugins": [{"name": "gadfly", "path": plugin_path}]}


def tool_use(name, **inp):
    return {"type": "assistant", "message": {"content": [{"type": "tool_use", "name": name, "input": inp}]}}


def tool_result(content):
    return {"type": "user", "message": {"content": [{"type": "tool_result", "tool_use_id": "t1", "content": content}]}}


GUIDE_LINE = "<!-- end of the guide gadfly-review-local, from gadfly bench-0123456789ab -->"
GUIDE = "# Code Review\n\nStep 1.\n\n" + GUIDE_LINE + "\n"


class GuideLineTest(unittest.TestCase):
    """--guide-line: a run counts only when a tool result holds the last line of the guide that it loaded."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.runs = Path(self.tmp.name)
        self.skill = "gadfly:gadfly-review-local"

    def find(self, **kw):
        return skill_call.find(self.runs, 0, 2_000, self.skill, guide_line=GUIDE_LINE, **kw)

    def test_a_tool_result_that_holds_the_line_counts(self):
        write_run(self.runs, "A", 1_000, [tool_use("Skill", skill=self.skill),
                                          tool_use("Bash", command="gadfly skills get gadfly-review-local"),
                                          tool_result(GUIDE)])
        # The harness writes a result as text or as a list of parts.
        write_run(self.runs, "B", 1_000, [tool_use("Skill", skill=self.skill),
                                          tool_result([{"type": "text", "text": GUIDE}])])
        self.assertEqual(self.find(), ["A", "B"])

    def test_a_run_that_read_no_guide_does_not_count(self):
        write_run(self.runs, "A", 1_000, [tool_use("Skill", skill=self.skill), tool_result("no guide here\n")])
        self.assertEqual(self.find(), [])
        # Without the option the same run counts, as before.
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, self.skill), ["A"])

    def test_the_guide_of_another_gadfly_does_not_count(self):
        other = GUIDE.replace("bench-0123456789ab", "3.4.0")
        write_run(self.runs, "A", 1_000, [tool_use("Skill", skill=self.skill), tool_result(other)])
        self.assertEqual(self.find(), [])

    def test_the_line_counts_only_in_a_tool_result_and_on_a_line_of_its_own(self):
        # A prompt, a command and the model's own words can all hold the line, and none of them is the guide.
        write_run(self.runs, "A", 1_000, [
            tool_use("Skill", skill=self.skill),
            tool_use("Bash", command="echo '" + GUIDE_LINE + "'"),
            {"type": "assistant", "message": {"content": [{"type": "text", "text": GUIDE_LINE}]}},
            {"type": "user", "message": {"content": [{"type": "text", "text": GUIDE_LINE}]}},
            tool_result("the guide ends with " + GUIDE_LINE + " as its last line\n"),
        ], prompt=GUIDE_LINE)
        self.assertEqual(self.find(), [])

    def test_a_guide_read_back_from_a_file_counts(self):
        # A guide too long for a command's output is kept in a file, and the Read tool numbers each line.
        numbered = "".join(f"{n:>6}\t{line}\n" for n, line in enumerate(GUIDE.splitlines(), 1))
        write_run(self.runs, "A", 1_000, [tool_use("Skill", skill=self.skill), tool_result(numbered)])
        arrow = "".join(f"{n:>6}\u2192{line}\n" for n, line in enumerate(GUIDE.splitlines(), 1))
        write_run(self.runs, "B", 1_000, [tool_use("Skill", skill=self.skill), tool_result(arrow)])
        # A number is not a licence for other text before the line.
        write_run(self.runs, "C", 1_000, [tool_use("Skill", skill=self.skill),
                                          tool_result("     7\tsee " + GUIDE_LINE + "\n     8\t7 " + GUIDE_LINE + "\n")])
        self.assertEqual(self.find(), ["A", "B"])

    def test_the_skill_must_have_loaded_too(self):
        write_run(self.runs, "A", 1_000, [tool_result(GUIDE)])
        self.assertEqual(self.find(), [])
        # With the plugin root, a tool call under it is the evidence that the skill loaded.
        # With the plugin root, a tool call under it is the evidence that the skill loaded, in a run whose
        # init event names that folder as the plugin's.
        write_run(self.runs, "B", 1_000, [init("/w/gadfly"),
                                          tool_use("Read", file_path="/w/gadfly/harnesses/claude/runtime.md"),
                                          tool_result(GUIDE)], prompt="/gadfly:gadfly-review-local")
        self.assertEqual(self.find(plugin_root="/w/gadfly"), ["B"])

    def test_the_command_line_takes_the_line(self):
        write_run(self.runs, "A", 1_000, [tool_use("Skill", skill=self.skill), tool_result(GUIDE)])
        argv = ["--runs-dir", str(self.runs), "--since", "0", "--until", "2000", "--skill", self.skill]
        with contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(skill_call.main(argv + ["--guide-line", GUIDE_LINE]), 0)
            self.assertEqual(skill_call.main(argv + ["--guide-line", GUIDE_LINE.replace("ab -->", "cd -->")]), 1)
        self.assertEqual(out.getvalue(), "A\n")


class SkillCallTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.runs = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def test_finds_skill_call_in_window(self):
        write_run(self.runs, "A", "2026-11-04T10:00:05Z", [tool_use("Skill", skill="gadfly:gadfly-review-local")])
        since = skill_call.started({"startedAt": "2026-11-04T10:00:00Z"})
        self.assertEqual(skill_call.find(self.runs, since, since + 60, "gadfly:gadfly-review-local"), ["A"])

    def test_ignores_runs_outside_the_window(self):
        write_run(self.runs, "A", "2026-11-04T09:00:00Z", [tool_use("Skill", skill="gadfly-review-local")])
        since = skill_call.started({"startedAt": "2026-11-04T10:00:00Z"})
        self.assertEqual(skill_call.find(self.runs, since, since + 60, "gadfly-review-local"), [])

    def test_skill_name_must_match_exactly(self):
        write_run(self.runs, "A", 1_000, [tool_use("Skill", skill="gadfly:gadfly-review-local")])
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "gadfly-review-local"), [])

    def test_a_prompt_mention_is_not_evidence(self):
        write_run(self.runs, "A", 1_000, [tool_use("Read", file_path="x"), {"type": "user", "message": "gadfly:gadfly-review-local"}],
                  prompt="/gadfly:gadfly-review-local")
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "gadfly:gadfly-review-local"), [])

    def test_only_claude_runs_count(self):
        write_run(self.runs, "A", 1_000, [tool_use("Skill", skill="gadfly-review-local")], harness="pi")
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "gadfly-review-local"), [])

    def test_a_plugin_root_path_counts_when_given(self):
        write_run(self.runs, "A", 1_000, [init("/w/gadfly"),
                                          tool_use("Read", file_path="/w/gadfly/harnesses/claude/runtime.md")],
                  prompt="/gadfly:gadfly-review-local review my branch")
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "gadfly:gadfly-review-local"), [])
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "gadfly:gadfly-review-local",
                                         plugin_root="/w/gadfly"), ["A"])

    def test_a_plugin_root_in_bash_counts(self):
        write_run(self.runs, "A", 1_000, [init("/w/gadfly/"),
                                          tool_use("Bash", command="R=/w/gadfly; cat $R/x; ls /w/gadfly/core")])
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "s", plugin_root="/w/gadfly/"), ["A"])

    def test_a_sibling_folder_is_not_the_plugin_root(self):
        write_run(self.runs, "A", 1_000, [init("/w/gadfly"), tool_use("Read", file_path="/w/gadfly-old/SKILL.md")])
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "s", plugin_root="/w/gadfly"), [])

    def test_a_plugin_root_in_the_prompt_is_not_evidence(self):
        write_run(self.runs, "A", 1_000, [init("/w/gadfly"), tool_use("Read", file_path="/w/gadfly/core/x.md")],
                  prompt="read /w/gadfly/core/x.md")
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "s", plugin_root="/w/gadfly"), [])

    def test_with_a_plugin_root_the_plugin_must_load_from_it(self):
        # Two revs can carry one plugin version, so a copy kept by version could be the other rev.
        skill = tool_use("Skill", skill="gadfly:gadfly-review-local")
        write_run(self.runs, "A", 1_000, [init("/cfg/plugins/cache/gadfly/gadfly/3.3.0"), skill])
        write_run(self.runs, "B", 1_100, [skill])
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "gadfly:gadfly-review-local", plugin_root="/w/gadfly"), [])
        self.assertEqual(skill_call.plugin_paths(self.runs, 0, 2_000),
                         {"A": "/cfg/plugins/cache/gadfly/gadfly/3.3.0", "B": None})
        write_run(self.runs, "C", 1_200, [init("/w/gadfly"), skill])
        self.assertEqual(skill_call.find(self.runs, 0, 2_000, "gadfly:gadfly-review-local", plugin_root="/w/gadfly"), ["C"])

    def test_millisecond_timestamps(self):
        write_run(self.runs, "A", 1_762_250_000_000, [tool_use("Skill", skill="gadfly-review-local")])
        self.assertEqual(skill_call.find(self.runs, 1_762_249_990, 1_762_250_010, "gadfly-review-local"), ["A"])


if __name__ == "__main__":
    unittest.main()
