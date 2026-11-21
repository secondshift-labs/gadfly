import importlib.util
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
