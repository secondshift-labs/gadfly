#!/usr/bin/env python3
"""Summarize token use, time, and tool calls for launcher runs.

Reads the event streams in bench/launch.py's run store. A field the stream lacks is null.

Totals come from the result event's modelUsage, which covers the main thread and every
child agent. The per-thread split is a cross-check and MUST NOT be added to the totals.

total_cost_usd is Claude Code's API-equivalent estimate at list price. A subscription run
does not bill it, and it is not a quota measurement.

Usage:
    python3 bench/usage.py <run>.events.jsonl ...
    python3 bench/usage.py --runs-dir DIR --subject gadfly-candidate-<sha> [--case ID]
"""
import argparse
import json
import sys
from collections import defaultdict
from pathlib import Path

USAGE_KEYS = ("input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens")
MODEL_KEYS = {"inputTokens": "input", "outputTokens": "output", "cacheReadInputTokens": "cache_read",
              "cacheCreationInputTokens": "cache_write", "cacheCreationEphemeral5mInputTokens": "cache_write_5m",
              "cacheCreationEphemeral1hInputTokens": "cache_write_1h", "thinkingTokens": "thinking",
              "costUSD": "api_equiv_cost_usd"}


def load(path: Path) -> list[dict]:
    events = []
    for line in path.read_text().splitlines():
        try:
            e = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(e, dict):
            events.append(e)
    return events


def summarize(path: Path) -> dict:
    events = load(path)
    init = next((e for e in events if e.get("type") == "system" and e.get("subtype") == "init"), {})
    results = [e for e in events if e.get("type") == "result"]
    last = results[-1] if results else None
    gadfly = next((p for p in init.get("plugins") or [] if p.get("name") == "gadfly"), None)
    record_path = path.with_name(path.name.replace(".events.jsonl", ".json"))
    record = json.loads(record_path.read_text()) if record_path.is_file() else {}

    # One API call can arrive as several assistant events that repeat its usage.
    calls, tools, reads = {}, defaultdict(int), defaultdict(list)
    for e in events:
        if e.get("type") != "assistant":
            continue
        thread = e.get("parent_tool_use_id") or "main"
        msg = e.get("message") or {}
        if msg.get("id") and msg.get("usage"):
            calls[msg["id"]] = (thread, msg.get("model"), msg["usage"])
        for block in msg.get("content") or []:
            if block.get("type") == "tool_use":
                tools[(thread, block.get("id"))] = block.get("name")
                if block.get("name") == "Read":
                    reads[thread].append((block.get("input") or {}).get("file_path"))

    threads = {}
    for thread, model, usage in calls.values():
        t = threads.setdefault(thread, {"model": model, "api_calls": 0, "peak_context": 0,
                                        **{k: 0 for k in USAGE_KEYS}})
        t["api_calls"] += 1
        for k in USAGE_KEYS:
            t[k] += usage.get(k) or 0
        context = sum(usage.get(k) or 0 for k in ("input_tokens", "cache_read_input_tokens",
                                                  "cache_creation_input_tokens"))
        t["peak_context"] = max(t["peak_context"], context)
    for (thread, _), name in tools.items():
        t = threads.setdefault(thread, {})
        t.setdefault("tool_calls", defaultdict(int))[name] += 1
    for thread, t in threads.items():
        t["tool_calls"] = dict(t.get("tool_calls", {}))
        t["reads"] = reads.get(thread, [])

    by_model = None
    if last and last.get("modelUsage"):
        by_model = {m: {MODEL_KEYS[k]: v for k, v in u.items() if k in MODEL_KEYS}
                    for m, u in last["modelUsage"].items()}
    totals = None
    if by_model:
        totals = {k: sum(u.get(k) or 0 for u in by_model.values())
                  for k in ("input", "output", "cache_read", "cache_write")}

    cwd = init.get("cwd") or record.get("cwd") or ""
    parts = Path(cwd).parts
    try:
        i = parts.index("variance")
        subject, case = parts[i + 1], parts[i + 2]
    except (ValueError, IndexError):
        subject = case = None
    return {
        "run_id": path.name.replace(".events.jsonl", ""),
        "subject": subject, "case": case, "sandbox": Path(cwd).name or None,
        "model": init.get("model"), "claude_code_version": init.get("claude_code_version"),
        "gadfly_path": gadfly and gadfly.get("path"), "gadfly_version": gadfly and gadfly.get("version"),
        "api_key_source": init.get("apiKeySource"),
        "exit_code": record.get("exitCode"), "error": record.get("error"),
        "result_subtype": last and last.get("subtype"), "is_error": last and last.get("is_error"),
        "result_events": len(results),
        "duration_ms": last and last.get("duration_ms"), "duration_api_ms": last and last.get("duration_api_ms"),
        "num_turns": last and last.get("num_turns"),
        "api_equiv_cost_usd": last and last.get("total_cost_usd"),
        "totals": totals, "by_model": by_model,
        "subagent_stats": last and last.get("subagent_stats"),
        "permission_denials": len(last.get("permission_denials") or []) if last else None,
        "tool_calls_total": len(tools),
        "threads": threads,
    }


def select(runs_dir: Path, subject: str, case: str | None) -> list[Path]:
    marker = f"/variance/{subject}/" + (f"{case}/" if case else "")
    picked = []
    for p in sorted(runs_dir.glob("*.events.jsonl")):
        init = next((e for e in load(p) if e.get("type") == "system" and e.get("subtype") == "init"), {})
        if marker in (init.get("cwd") or "") + "/":
            picked.append(p)
    return picked


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("events", nargs="*", type=Path)
    ap.add_argument("--runs-dir", type=Path)
    ap.add_argument("--subject")
    ap.add_argument("--case")
    args = ap.parse_args(argv)
    paths = list(args.events)
    if args.runs_dir:
        if not args.subject:
            ap.error("--runs-dir needs --subject")
        paths += select(args.runs_dir, args.subject, args.case)
    if not paths:
        ap.error("no event files given or matched")
    for p in paths:
        print(json.dumps(summarize(p)))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
