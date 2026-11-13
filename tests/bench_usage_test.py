import importlib.util
import json
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("usage", ROOT / "bench" / "usage.py")
usage = importlib.util.module_from_spec(spec)
spec.loader.exec_module(usage)

CWD = "/bench/evals/.workspace/variance/gadfly-candidate-abc/case-1/delegated/sandbox-2"


def init():
    return {"type": "system", "subtype": "init", "cwd": CWD, "model": "claude-opus-5-5",
            "claude_code_version": "9.9.9", "apiKeySource": "none",
            "plugins": [{"name": "gadfly", "path": "/g", "version": "3.2.0"}]}


def assistant(msg_id, usage_, content=(), parent=None, model="claude-opus-5-5"):
    return {"type": "assistant", "parent_tool_use_id": parent,
            "message": {"id": msg_id, "model": model, "usage": usage_, "content": list(content)}}


def tokens(i=1, o=2, cr=10, cw=5):
    return {"input_tokens": i, "output_tokens": o, "cache_read_input_tokens": cr,
            "cache_creation_input_tokens": cw}


def result():
    return {"type": "result", "subtype": "success", "is_error": False, "num_turns": 3,
            "duration_ms": 1000, "duration_api_ms": 900, "total_cost_usd": 0.5,
            "usage": tokens(100, 100, 100, 100),
            "modelUsage": {
                "claude-opus-5-5": {"inputTokens": 1, "outputTokens": 2, "cacheReadInputTokens": 10,
                                    "cacheCreationInputTokens": 5, "costUSD": 0.3},
                "claude-sonnet-5-5": {"inputTokens": 3, "outputTokens": 4, "cacheReadInputTokens": 20,
                                      "cacheCreationInputTokens": 7, "costUSD": 0.2}}}


class UsageTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def write(self, name, events, record=None):
        p = self.dir / f"{name}.events.jsonl"
        p.write_text("\n".join(json.dumps(e) for e in events) + "\n")
        if record is not None:
            (self.dir / f"{name}.json").write_text(json.dumps(record))
        return p

    def test_totals_come_from_model_usage_not_main_usage(self):
        p = self.write("r", [init(), assistant("m1", tokens()), result()], {"exitCode": 0})
        s = usage.summarize(p)
        self.assertEqual(s["totals"], {"input": 4, "output": 6, "cache_read": 30, "cache_write": 12})
        self.assertEqual(s["subject"], "gadfly-candidate-abc")
        self.assertEqual(s["case"], "case-1")
        self.assertEqual(s["exit_code"], 0)

    def test_repeated_message_events_count_once(self):
        read = {"type": "tool_use", "id": "t1", "name": "Read", "input": {"file_path": "/g/core/a.md"}}
        p = self.write("r", [init(), assistant("m1", tokens(), [read]), assistant("m1", tokens()),
                             assistant("c1", tokens(cr=50), parent="t0", model="claude-sonnet-5-5"),
                             result()])
        s = usage.summarize(p)
        self.assertEqual(s["threads"]["main"]["api_calls"], 1)
        self.assertEqual(s["threads"]["main"]["cache_read_input_tokens"], 10)
        self.assertEqual(s["threads"]["main"]["reads"], ["/g/core/a.md"])
        self.assertEqual(s["threads"]["t0"]["peak_context"], 56)
        self.assertEqual(s["tool_calls_total"], 1)

    def test_missing_result_stays_unknown(self):
        p = self.write("r", [init(), assistant("m1", tokens())])
        s = usage.summarize(p)
        for key in ("totals", "by_model", "num_turns", "duration_ms", "api_equiv_cost_usd", "exit_code"):
            self.assertIsNone(s[key], key)

    def test_a_field_one_model_lacks_makes_that_total_unknown(self):
        r = result()
        del r["modelUsage"]["claude-sonnet-5-5"]["cacheReadInputTokens"]
        s = usage.summarize(self.write("r", [init(), r]))
        self.assertIsNone(s["totals"]["cache_read"])
        self.assertEqual(s["totals"]["input"], 4)

    def test_a_genuine_zero_stays_zero(self):
        r = result()
        r["modelUsage"]["claude-opus-5-5"]["cacheReadInputTokens"] = 0
        r["permission_denials"] = []
        s = usage.summarize(self.write("r", [init(), r]))
        self.assertEqual(s["totals"]["cache_read"], 20)
        self.assertEqual(s["permission_denials"], 0)

    def test_absent_permission_denials_stay_unknown(self):
        s = usage.summarize(self.write("r", [init(), result()]))
        self.assertIsNone(s["permission_denials"])

    def test_a_usage_field_a_call_lacks_makes_that_thread_sum_unknown(self):
        partial = tokens()
        del partial["cache_read_input_tokens"]
        s = usage.summarize(self.write("r", [init(), assistant("m1", tokens()), assistant("m2", partial), result()]))
        self.assertIsNone(s["threads"]["main"]["cache_read_input_tokens"])
        self.assertEqual(s["threads"]["main"]["input_tokens"], 2)

    def test_thread_output_is_unknown_because_the_stream_carries_a_placeholder(self):
        s = usage.summarize(self.write("r", [init(), assistant("m1", tokens(o=1)), result()]))
        self.assertIsNone(s["threads"]["main"]["output_tokens"])
        self.assertEqual(s["totals"]["output"], 6)

    def test_select_matches_subject_and_case(self):
        self.write("a", [init(), result()])
        other = init() | {"cwd": CWD.replace("case-1", "case-2")}
        self.write("b", [other, result()])
        picked = usage.select(self.dir, "gadfly-candidate-abc", "case-1")
        self.assertEqual([p.name for p in picked], ["a.events.jsonl"])
        self.assertEqual(len(usage.select(self.dir, "gadfly-candidate-abc", None)), 2)


if __name__ == "__main__":
    unittest.main()
