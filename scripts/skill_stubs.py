#!/usr/bin/env python3
"""Write each skill's SKILL.md from its guide and the text of the stub.

usage: skill_stubs.py [--write] [--root DIR]

A skill has one source: its guide, `skill-guides/<name>.md`. The guide's frontmatter is what a harness reads about
the skill, and its body is what `gadfly skills get <name>` prints. `skills/<name>/SKILL.md` is a stub that sends
the agent to that command. This script writes every stub, from the guide's frontmatter and from
`skill-stubs/stub.md`, so no SKILL.md is written by hand.

With no option it checks: it exits 1 and names each SKILL.md that is not what it would write.
"""
import json
import re
import sys
from pathlib import Path

GUIDES = "skill-guides"
TEMPLATE = "skill-stubs/stub.md"
MARKER = "# x-release-please-version"
BLOCK = re.compile(r"\A<!-- block: ([a-z][a-z-]*) -->\Z")
KEY = re.compile(r"\A([a-z][a-z-]*):(.*)\Z")
# What a harness reads, in the order that a stub gives it, and the one line that only `gadfly skills list` reads.
KEYS = ("name", "summary", "description", "argument-hint", "allowed-tools")
# A path of the skill's own folder, as a guide writes it: in a link or in a code span.
OWN_PATH = re.compile(r"\]\((references|scripts)/|`(references|scripts)/")


class Refused(Exception):
    """A guide or the stub's text that the script cannot read. Its message names the file."""


def parse_guide(text, path):
    """Return the guide's frontmatter, as each key's own lines, and its body."""
    if not text.startswith("---\n") or "\n---\n" not in text[4:]:
        raise Refused(f"{path}: the file does not start with a frontmatter between two lines of ---")
    end = text.index("\n---\n", 4)
    fields, key = {}, None
    for line in text[4:end].split("\n"):
        top = KEY.match(line)
        if top:
            key = top.group(1)
            if key not in KEYS:
                raise Refused(f"{path}: the frontmatter key {key} is not one of {', '.join(KEYS)}")
            if key in fields:
                raise Refused(f"{path}: the frontmatter has {key} twice")
            fields[key] = [line]
        elif line.startswith(" ") and key:
            fields[key].append(line)
        else:
            raise Refused(f"{path}: the frontmatter line {line!r} starts no key and continues none")
    for needed in ("name", "summary", "description"):
        if needed not in fields:
            raise Refused(f"{path}: the frontmatter has no {needed}")
    name = fields["name"][0].split(":", 1)[1].strip()
    if len(fields["name"]) != 1 or name != Path(path).stem:
        raise Refused(f"{path}: the name {name!r} is not the file's name, {Path(path).stem!r}")
    grants = fields.get("allowed-tools", ["allowed-tools:"])
    if grants[0] != "allowed-tools:" or any(not g.startswith("  - ") for g in grants[1:]):
        raise Refused(f"{path}: allowed-tools is a list, with each item on a line that starts with '  - '")
    return fields, text[end + 5:]


def blocks(template, path):
    """Return the stub's text as its blocks, by name."""
    found, name = {}, None
    for line in template.split("\n"):
        marker = BLOCK.match(line)
        if marker:
            name = marker.group(1)
            if name in found:
                raise Refused(f"{path}: the block {name} is there twice")
            found[name] = []
        elif name is None:
            if line.strip():
                raise Refused(f"{path}: the line {line!r} is before the first block")
        else:
            found[name].append(line)
    wanted = {"load", "values", "arguments", "root", "folder"}
    if set(found) != wanted:
        raise Refused(f"{path}: the blocks are {sorted(found)}, and the stub has {sorted(wanted)}")
    return {name: "\n".join(lines).strip("\n") for name, lines in found.items()}


def render(name, fields, body, parts, version):
    """Return the text of the skill's SKILL.md."""
    heading = re.search(r"^# (.+)$", body, re.M)
    if not heading:
        raise Refused(f"{GUIDES}/{name}.md: the guide has no heading that starts with '# '")
    front = [f"name: {name}", f"version: {version} {MARKER}", *fields["description"], *fields.get("argument-hint", []),
             "allowed-tools:", f"  - Bash(gadfly skills get {name})", *fields.get("allowed-tools", [])[1:]]
    # A stub binds each value that its guide names, and no other.
    values = [parts[block] for block, named in (
        ("arguments", "$ARGUMENTS" in body),
        ("root", "<root>" in body),
        ("folder", bool(OWN_PATH.search(body))),
    ) if named]
    text = parts["load"].replace("{title}", heading.group(1)).replace("{name}", name)
    if values:
        text += "\n\n" + parts["values"] + "\n\n" + "\n".join(values)
    return "---\n" + "\n".join(front) + "\n---\n\n" + text + "\n"


def stubs(root):
    """Return what each skill's SKILL.md holds, by its path under the root."""
    template = root / TEMPLATE
    parts = blocks(template.read_text(encoding="utf-8"), TEMPLATE)
    version = json.loads((root / "package.json").read_text(encoding="utf-8"))["version"]
    guides = sorted((root / GUIDES).glob("*.md"))
    if not guides:
        raise Refused(f"{GUIDES}: no guide is there")
    out = {}
    for guide in guides:
        rel = f"{GUIDES}/{guide.name}"
        fields, body = parse_guide(guide.read_text(encoding="utf-8"), rel)
        out[f"skills/{guide.stem}/SKILL.md"] = render(guide.stem, fields, body, parts, version)
    return out


def main(argv=None):
    args = list(sys.argv[1:] if argv is None else argv)
    write = "--write" in args
    root = Path(args[args.index("--root") + 1]) if "--root" in args else Path(__file__).resolve().parent.parent
    try:
        wanted = stubs(root)
    except (Refused, OSError, json.JSONDecodeError, KeyError) as e:
        print(f"skill-stubs: {e}", file=sys.stderr)
        return 2
    # A skill's folder with no guide is a stub that nothing writes, and that the binary has no guide for.
    strays = sorted(str(p.relative_to(root)) for p in (root / "skills").glob("*/SKILL.md")
                    if str(p.relative_to(root)) not in wanted)
    stale = []
    for rel, text in wanted.items():
        path = root / rel
        if path.is_file() and path.read_text(encoding="utf-8") == text:
            continue
        stale.append(rel)
        if write:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text, encoding="utf-8")
    for rel in strays:
        print(f"skill-stubs: {rel} has no guide in {GUIDES}/. Add the guide, or remove the skill's folder.", file=sys.stderr)
    if write:
        for rel in stale:
            print(f"skill-stubs: wrote {rel}")
        return 1 if strays else 0
    for rel in stale:
        print(f"skill-stubs: {rel} is not what its guide and {TEMPLATE} give. "
              "Do not edit a SKILL.md: run `python3 scripts/skill_stubs.py --write`.", file=sys.stderr)
    if stale or strays:
        return 1
    print(f"skill-stubs: OK ({len(wanted)} stubs)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
