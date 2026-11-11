#!/usr/bin/env python3
"""Find a Skill tool call in the bench launcher's run store.

Exit 0 and print the run ids when a Claude run that started in the time
window called the Skill tool with the expected skill name. Exit 1 when no
such call exists. The check reads the run's tool_use events, which no
prompt can supply.
"""
import argparse
import json
import os
import re
import sys
from datetime import datetime
from pathlib import Path


def started(record):
    value = record.get("startedAt")
    if isinstance(value, (int, float)):
        return value / 1000 if value > 1e11 else value
    if isinstance(value, str):
        return datetime.fromisoformat(value.replace("Z", "+00:00")).timestamp()
    return None


def skill_calls(events_path):
    for line in events_path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        message = event.get("message") if isinstance(event, dict) else None
        content = message.get("content") if isinstance(message, dict) else None
        for block in content if isinstance(content, list) else []:
            if isinstance(block, dict) and block.get("type") == "tool_use" and block.get("name") == "Skill":
                yield str((block.get("input") or {}).get("skill", ""))


def tool_inputs(events_path):
    for line in events_path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        message = event.get("message") if isinstance(event, dict) else None
        content = message.get("content") if isinstance(message, dict) else None
        for block in content if isinstance(content, list) else []:
            if isinstance(block, dict) and block.get("type") == "tool_use":
                yield json.dumps(block.get("input") or {})


def root_pattern(plugin_root):
    """Match the plugin root as a whole path, so that a sibling such as `<root>-old` does not."""
    return re.compile(re.escape(plugin_root.rstrip("/")) + r"(?![\w.-])")


def find(runs_dir, since, until, skill, plugin_root=None):
    """Return the runs in the window that show the skill loaded.

    A Skill call to the exact name is evidence. With plugin_root, so is a tool call on a
    path under the plugin root. A slash-command prompt expands the skill inline and makes
    no Skill call, but only the skill text names the root, unless the prompt names it too.
    """
    root_rx = root_pattern(plugin_root) if plugin_root else None
    hits = []
    for record_path in sorted(Path(runs_dir).glob("*.json")):
        try:
            record = json.loads(record_path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        t = started(record)
        if record.get("harness") != "claude" or t is None or not since <= t <= until:
            continue
        events = record_path.with_suffix(".events.jsonl")
        if not events.exists():
            continue
        loaded = skill in skill_calls(events)
        if not loaded and root_rx and not root_rx.search(str(record.get("prompt") or "")):
            loaded = any(root_rx.search(inp) for inp in tool_inputs(events))
        if loaded:
            hits.append(record.get("id", record_path.stem))
    return hits


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--runs-dir", default=os.environ.get("GADFLY_BENCH_RUNS") or str(
        Path.home() / ".local" / "state" / "gadfly-bench" / "runs"))
    parser.add_argument("--since", type=float, required=True, help="window start, epoch seconds")
    parser.add_argument("--until", type=float, required=True, help="window end, epoch seconds")
    parser.add_argument("--skill", required=True, help="exact skill name, such as gadfly:gadfly-review-local")
    parser.add_argument("--plugin-root", help="a tool call on a path under this folder also counts")
    args = parser.parse_args(argv)
    hits = find(args.runs_dir, args.since, args.until, args.skill, args.plugin_root)
    for hit in hits:
        print(hit)
    return 0 if hits else 1


if __name__ == "__main__":
    sys.exit(main())
