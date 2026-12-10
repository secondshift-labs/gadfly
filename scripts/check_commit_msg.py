#!/usr/bin/env python3
"""Refuse a commit subject that is not a Conventional Commit, because release-please reads subjects to cut releases."""

import re
import sys

TYPES = ("feat", "fix", "docs", "style", "refactor", "perf", "test", "build", "ci", "chore", "revert")
SUBJECT = re.compile(rf"^({'|'.join(TYPES)})(\([a-z0-9-]+\))?!?: [a-z0-9`]")
EXEMPT = ("fixup! ", "squash! ", "amend! ", "Merge ")
MAX = 72


def subject_of(text):
    for line in text.splitlines():
        if line.strip() and not line.startswith("#"):
            return line.rstrip()
    return ""


def problems(subject, title=False):
    # A pull request title becomes a squash commit's subject, so it gets none of a commit's exemptions.
    if not title and subject.startswith(EXEMPT):
        return []
    found = []
    if not SUBJECT.match(subject):
        found.append(f"subject MUST be 'type(scope): summary' with a lowercase summary, "
                     f"where type is one of {', '.join(TYPES)}")
    if len(subject) > MAX:
        found.append(f"subject is {len(subject)} characters, and the maximum is {MAX}")
    if subject.endswith("."):
        found.append("subject MUST NOT end with a period")
    return found


def main(argv):
    args = argv[1:]
    title = args[:1] == ["--title"]
    if title:
        args = args[1:]
    if len(args) != 1:
        print("usage: check_commit_msg.py [--title] <commit message file>", file=sys.stderr)
        return 2
    with open(args[0], encoding="utf-8") as f:
        subject = subject_of(f.read())
    found = problems(subject, title=title)
    for p in found:
        print(f"commit-msg: {p}: {subject}", file=sys.stderr)
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
