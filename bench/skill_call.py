#!/usr/bin/env python3
"""Find a Skill tool call in the type40 run store.

Exit 0 and print the run ids when a Claude run that started in the time
window called the Skill tool with the expected skill name. Exit 1 when no
such call exists. The check reads the run's tool_use events, which no
prompt can supply.
"""
import argparse
import json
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


def find(runs_dir, since, until, skill):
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
        if events.exists() and skill in skill_calls(events):
            hits.append(record.get("id", record_path.stem))
    return hits


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--runs-dir", default=str(Path.home() / ".type40" / "runs"))
    parser.add_argument("--since", type=float, required=True, help="window start, epoch seconds")
    parser.add_argument("--until", type=float, required=True, help="window end, epoch seconds")
    parser.add_argument("--skill", required=True, help="exact skill name, such as gadfly:gadfly-review-local")
    args = parser.parse_args(argv)
    hits = find(args.runs_dir, args.since, args.until, args.skill)
    for hit in hits:
        print(hit)
    return 0 if hits else 1


if __name__ == "__main__":
    sys.exit(main())
