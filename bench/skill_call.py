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


def plugin_path(events_path):
    """The folder the init event says the gadfly plugin loaded from, or None."""
    for line in events_path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(event, dict) and event.get("type") == "system" and event.get("subtype") == "init":
            plugins = event.get("plugins") if isinstance(event.get("plugins"), list) else []
            return next((str(p.get("path")) for p in plugins if isinstance(p, dict) and p.get("name") == "gadfly"),
                        None)
    return None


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


def tool_results(events_path):
    """Yield the text of each tool result in a run's events."""
    for line in events_path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        message = event.get("message") if isinstance(event, dict) else None
        content = message.get("content") if isinstance(message, dict) else None
        for block in content if isinstance(content, list) else []:
            if not isinstance(block, dict) or block.get("type") != "tool_result":
                continue
            body = block.get("content")
            if isinstance(body, str):
                yield body
            for part in body if isinstance(body, list) else []:
                if isinstance(part, dict) and isinstance(part.get("text"), str):
                    yield part["text"]


# What Claude Code's Read tool puts before each line: the line's number, and a tab or an arrow. A guide that is
# too long for a command's output is kept in a file, and the agent then reads it with that tool.
LINE_NUMBER = re.compile(r"^\s*\d+(?:\t|\u2192)")


def holds_line(text, wanted):
    """Report whether a tool result holds the line on a line of its own, with or without a line number."""
    return any(line == wanted or LINE_NUMBER.sub("", line, count=1) == wanted for line in text.splitlines())


def root_pattern(plugin_root):
    """Match the plugin root as a whole path, so that a sibling such as `<root>-old` does not."""
    return re.compile(re.escape(plugin_root.rstrip("/")) + r"(?![\w.-])")


def window_runs(runs_dir, since, until):
    """The claude runs that started in the window, as (record, events path) pairs."""
    for record_path in sorted(Path(runs_dir).glob("*.json")):
        try:
            record = json.loads(record_path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        t = started(record)
        if record.get("harness") != "claude" or t is None or not since <= t <= until:
            continue
        events = record_path.with_suffix(".events.jsonl")
        if events.exists():
            yield record, events


def plugin_paths(runs_dir, since, until):
    """Each window run's id, with the folder its gadfly plugin loaded from."""
    return {record.get("id", events.name): plugin_path(events) for record, events in window_runs(runs_dir, since, until)}


def find(runs_dir, since, until, skill, plugin_root=None, guide_line=None):
    """Return the runs in the window that show the skill loaded.

    A Skill call to the exact name is evidence. With plugin_root, so is a tool call on a
    path under the plugin root. A slash-command prompt expands the skill inline and makes
    no Skill call, but only the skill text names the root, unless the prompt names it too.
    With plugin_root, the init event MUST also name it as the gadfly plugin's folder.

    With guide_line, a run counts only when one of its tool results also holds that line on a
    line of its own. It is the last line that `gadfly skills get` prints, and it names the
    gadfly that printed it. A prompt cannot supply it, because it is read from a tool result.
    """
    root_rx = root_pattern(plugin_root) if plugin_root else None
    hits = []
    for record, events in window_runs(runs_dir, since, until):
        # A folder registered for another rev loads that rev on its first run after a rev change.
        if plugin_root and (plugin_path(events) or "").rstrip("/") != plugin_root.rstrip("/"):
            continue
        loaded = skill in skill_calls(events)
        if not loaded and root_rx and not root_rx.search(str(record.get("prompt") or "")):
            loaded = any(root_rx.search(inp) for inp in tool_inputs(events))
        if loaded and guide_line is not None:
            loaded = any(holds_line(text, guide_line) for text in tool_results(events))
        if loaded:
            hits.append(record.get("id", events.name))
    return hits


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--runs-dir", default=os.environ.get("GADFLY_BENCH_RUNS") or str(
        Path.home() / ".local" / "state" / "gadfly-bench" / "runs"))
    parser.add_argument("--since", type=float, required=True, help="window start, epoch seconds")
    parser.add_argument("--until", type=float, required=True, help="window end, epoch seconds")
    parser.add_argument("--skill", required=True, help="exact skill name, such as gadfly:gadfly-review-local")
    parser.add_argument("--plugin-root", help="a tool call on a path under this folder also counts")
    parser.add_argument("--guide-line", help="a run counts only when a tool result holds this line, "
                        "the last line of the guide that `gadfly skills get` printed")
    args = parser.parse_args(argv)
    hits = find(args.runs_dir, args.since, args.until, args.skill, args.plugin_root, args.guide_line)
    for hit in hits:
        print(hit)
    if not hits and args.plugin_root and args.guide_line is None:
        for run_id, path in plugin_paths(args.runs_dir, args.since, args.until).items():
            print(f"skill_call.py: {run_id} loaded gadfly from {path or 'no folder'}, "
                  f"not {args.plugin_root}", file=sys.stderr)
    return 0 if hits else 1


if __name__ == "__main__":
    sys.exit(main())
