#!/usr/bin/env python3
"""Package integrity check for the gadfly plugin.

Usage: python3 scripts/check_package.py [--root <dir>]

Exits 0 with a one-line OK when all checks pass.
Exits 1 and prints `file:line: [rule] message` lines on failure.
"""
import argparse
import fnmatch
import json
import os
import re
import subprocess
import sys
import unicodedata
from pathlib import Path

# ── regex constants ───────────────────────────────────────────────────────────

FENCE_RE = re.compile(r"^\s*(```|~~~)")
LINK_ANY = re.compile(r"\]\(([^)\s]+)\)")
SKILL_DIR_REF = re.compile(r"\$\{CLAUDE_SKILL_DIR\}/([A-Za-z0-9_./${}-]+)")
BACKTICK_RE = re.compile(r"`([^`\n]+)`")
FM_RE = re.compile(r"\A---\n(.*?)\n---\n", re.S)
VERSION_LINE_RE = re.compile(r"^version:[ \t]*([^\s#]+)[ \t]*(#.*)?$", re.M)
RELEASE_MARKER = "x-release-please-version"
DESC_STYLE_RE = re.compile(r"^description:[ \t]*(\S*)[ \t]*$", re.M)
DESC_FOLDED_RE = re.compile(r"^description:[ \t]*>-?\n((?:[ \t]+.*\n)+)", re.M)
FORK_RE = re.compile(r"^context:\s*fork\b", re.M)
NAME_RE = re.compile(r"^name:\s*(\S+)", re.M)
SPAWN_RE = re.compile(
    r"\b(spawn|fan[- ]?out|dispatch)\w*\b.{0,120}?\b(agent|reviewer|verifier|lens)",
    re.I | re.S,
)
CONSUME_RE = re.compile(
    r"\b(after|once|when)\b[^.]{0,80}\b(agents?|reviewers?|verifiers?|lenses|they)\b"
    r"[^.]{0,80}\b(return|report|finish|come back|deliver)",
    re.I,
)
MERGE_RE = re.compile(
    r"\b(merge|dedupe|aggregate)\b[^.]{0,60}\b(finding|result|report|verdict)", re.I
)
CAP_OPEN_RE = re.compile(r"\A<!--\s*cap:\s*(.*?)\s*-->\Z")
CAP_CLOSE_RE = re.compile(r"\A<!--\s*/cap\s*-->\Z")
CAP_NEARMISS_RE = re.compile(r"<!--.*\bcap\b.*-->", re.I)
EMOJI_RANGES = ((0x1F300, 0x1FAFF), (0x1F000, 0x1F2FF))
CODE_SPAN_RE = re.compile(r"`[^`]*`")
PLACEHOLDER_RE = re.compile(r"<(?!(?:root|core)[>/])[^>]+>")
# A skill reads the review material through <core>, which is <root>/core with the default flavor alone. The
# package's own files are that flavor, so each rule reads the one form as the other.
CORE_PREFIX = "<core>/"
# What a resolved folder holds under its core: each slot folder, and the flow steps.
CORE_FOLDERS = frozenset({"lenses", "checklists", "recon", "grounding", "after-review", "references"})
GLOB_CHARS = frozenset("*?{…")  # … = … used as documentation shorthand

ALL_ROOT_PREFIXES = (
    "<root>/",
    "<core>/",
    "${CLAUDE_PLUGIN_ROOT}/",
    "core/",
    "harnesses/",
    "skills/",
    "agents/",
)
SKILL_PREFIXES = ("references/", "scripts/", "${CLAUDE_SKILL_DIR}/")
SLOT_FOLDERS = frozenset({"lenses", "checklists", "recon", "grounding", "after-review"})
# A skill's text is its guide, in skill-guides/<name>.md. The SKILL.md in the skill's folder is a stub that
# scripts/skill_stubs.py writes.
GUIDES_DIR = "skill-guides"
SCAN_DIRS = ("skills", GUIDES_DIR, "core", "agents", "harnesses")
CAP_ROOTS = ("core", "skills", GUIDES_DIR, "agents")
DESCRIPTION_WORD_CAP = 200


# ── frontmatter parser ────────────────────────────────────────────────────────

def raw_frontmatter(text):
    m = FM_RE.match(text)
    return m.group(1) if m else None


def parse_frontmatter(text):
    """Parse YAML-subset frontmatter into a dict. Returns None if absent."""
    fm = raw_frontmatter(text)
    if fm is None:
        return None
    result = {}
    lines = fm.split("\n")
    i = 0
    while i < len(lines):
        line = lines[i]
        if not line.strip() or line.strip().startswith("#"):
            i += 1
            continue
        m = re.match(r"^([A-Za-z][A-Za-z0-9_-]*):\s*(.*)", line)
        if not m:
            i += 1
            continue
        key, val = m.group(1), m.group(2).strip()
        if val == "":
            block = []
            i += 1
            while i < len(lines):
                # Blank and comment lines inside a block list do not end it.
                j = i
                while j < len(lines) and (not lines[j].strip() or lines[j].strip().startswith("#")):
                    j += 1
                if j >= len(lines) or not re.match(r"^[ \t]+-\s+", lines[j]):
                    break
                i = j
                item = re.sub(r"^[ \t]+-\s+", "", lines[i]).strip()
                if len(item) >= 2 and item[0] == item[-1] and item[0] in ('"', "'"):
                    item = item[1:-1]
                block.append(item)
                i += 1
            result[key] = block if block else None
            continue
        if val.startswith("[") and "]" in val:
            inner = val[1: val.rfind("]")]
            result[key] = [
                x.strip().strip('"').strip("'")
                for x in inner.split(",")
                if x.strip()
            ]
        elif val.lower() == "true":
            result[key] = True
        elif val.lower() == "false":
            result[key] = False
        elif val.startswith(">"):
            i += 1
            parts = []
            while i < len(lines) and (lines[i].startswith("  ") or lines[i] == ""):
                parts.append(lines[i].strip())
                i += 1
            result[key] = " ".join(p for p in parts if p)
            continue
        elif len(val) >= 2 and val[0] == val[-1] and val[0] in ('"', "'"):
            result[key] = val[1:-1]
        else:
            result[key] = val
        i += 1
    return result


# ── utilities ─────────────────────────────────────────────────────────────────

def outside_fences(text, drop_fenced=False):
    """Return text with fenced-block lines removed when drop_fenced is True."""
    out, fenced = [], False
    for line in text.splitlines(keepends=True):
        if FENCE_RE.match(line):
            fenced = not fenced
            if not drop_fenced:
                out.append(line)
            continue
        if fenced:
            if not drop_fenced:
                out.append(line)
        else:
            out.append(line)
    return "".join(out)


def is_emoji(ch):
    cp = ord(ch)
    return any(lo <= cp <= hi for lo, hi in EMOJI_RANGES)


def skill_dirs_in(skills_root):
    """Return dirs containing a real SKILL.md (case-sensitive check)."""
    out = []
    for path in sorted(skills_root.rglob("SKILL.md")):
        if "SKILL.md" in {e.name for e in os.scandir(path.parent)}:
            out.append(path.parent)
    return out


def is_test_file(path):
    n = path.name
    return (
        n.endswith(".test.js")
        or n.endswith("_test.py")
        or n.startswith("test_")
        or "tests" in path.parts
    )


def is_slot_path(root, path):
    """True when path is a specific file inside a core slot folder."""
    try:
        rel = path.relative_to(root / "core")
    except ValueError:
        return False
    parts = rel.parts
    return len(parts) == 2 and parts[0] in SLOT_FOLDERS


def strip_path_noise(p):
    """Strip fragment, path:line suffix, trailing punctuation, trailing /."""
    if "#" in p:
        p = p[: p.index("#")]
    p = re.sub(r":\d+$", "", p)
    p = p.rstrip(".,;:!?)>\"'")
    p = p.rstrip("/")
    if p.startswith(CORE_PREFIX):
        p = "<root>/core/" + p[len(CORE_PREFIX):]
    return p


def _resolve_path(raw, file_path, root, skill_dir):
    """
    Given a raw path string found in file_path, return (check_path, prefix_only, error_msg).
    check_path: Path to check for existence (or None → skip).
    prefix_only: when True, check only that check_path exists (it may be a dir).
    error_msg: non-None → report this message directly (don't do an existence check).
    """
    # <core> is the folder of the review material. With a flavor on top it is a resolved folder, which holds
    # the slot folders and the flow steps and nothing else: no script, and no contract file. A path to
    # anything else through <core> would be found in the plugin and missing in a review with a flavor.
    if raw.strip().startswith(CORE_PREFIX):
        first = re.sub(r"[.,;:!?)>\"']+$", "", raw.strip()[len(CORE_PREFIX):].split("/")[0])
        if first not in CORE_FOLDERS and not first.startswith("<"):
            return None, False, (
                f"{CORE_PREFIX} holds {', '.join(sorted(CORE_FOLDERS))} and nothing else: "
                f"name this under <root>/core/ ({raw})"
            )
    p = strip_path_noise(raw)
    if not p:
        return None, False, None
    # A path with spaces is a command invocation or prose, not a file path
    if " " in p:
        return None, False, None
    if re.match(r"[a-z][a-z0-9+.-]*://", p, re.I):
        return None, False, None
    if p.startswith("#"):
        return None, False, None
    if p.startswith("<overlay>/") or "${GADFLY_OVERLAY}" in p:
        return None, False, None

    # ${CLAUDE_SKILL_DIR}/shared/ is always an error
    if p.startswith("${CLAUDE_SKILL_DIR}/shared/"):
        return None, False, f"${{CLAUDE_SKILL_DIR}}/shared/ path not allowed: {raw}"

    # Resolve root variables to relative form
    if p.startswith("${CLAUDE_PLUGIN_ROOT}/"):
        p = p[len("${CLAUDE_PLUGIN_ROOT}/"):]
        resolve_base = root
    elif p.startswith("<root>/"):
        p = p[len("<root>/"):]
        resolve_base = root
    elif p.startswith("${CLAUDE_SKILL_DIR}/"):
        tail = p[len("${CLAUDE_SKILL_DIR}/"):]
        if skill_dir is None:
            return None, False, None
        resolve_base = skill_dir
        p = tail
    elif any(p.startswith(pfx) for pfx in ALL_ROOT_PREFIXES[2:]):
        resolve_base = root
    elif skill_dir and any(p.startswith(pfx) for pfx in ("references/", "scripts/")):
        resolve_base = skill_dir
    else:
        return None, False, None

    # Split on placeholders and glob chars
    segments = p.split("/")
    clean = []
    prefix_only = False
    for seg in segments:
        if any(c in seg for c in GLOB_CHARS) or PLACEHOLDER_RE.search(seg):
            prefix_only = True
            break
        clean.append(seg)

    if not clean:
        return None, False, None
    return resolve_base / "/".join(clean), prefix_only, None


# ── rule 1: paths ─────────────────────────────────────────────────────────────

def check_paths(root, failures):
    sdirs = skill_dirs_in(root / "skills") if (root / "skills").is_dir() else []

    def skill_dir_for(md_file):
        for sd in sdirs:
            try:
                md_file.relative_to(sd)
                return sd
            except ValueError:
                pass
        # A guide names its skill's own files as the skill does: by a path under the skill's folder.
        if md_file.parent == root / GUIDES_DIR:
            for sd in sdirs:
                if sd.name == md_file.stem:
                    return sd
        return None

    def add(file_path, lineno, msg):
        failures.append((str(file_path.relative_to(root)), lineno, "paths", msg))

    def check_ref(raw, file_path, lineno, skill_dir):
        check_path, prefix_only, err_msg = _resolve_path(raw, file_path, root, skill_dir)
        if err_msg:
            add(file_path, lineno, err_msg)
            return
        if check_path is None:
            return
        if not check_path.exists():
            add(file_path, lineno, f"path not found: {raw}")

    def is_candidate_prefix(p, skill_dir, slot_only=False):
        if slot_only:
            # Slot files describe the repo under review: only an explicit
            # package-root path names a package file there.
            return p.startswith("<root>/") or p.startswith(CORE_PREFIX) or p.startswith("${CLAUDE_PLUGIN_ROOT}/")
        if any(p.startswith(pfx) for pfx in ALL_ROOT_PREFIXES):
            return True
        if skill_dir and any(p.startswith(pfx) for pfx in SKILL_PREFIXES):
            return True
        return False

    for d in SCAN_DIRS:
        scan_root = root / d
        if not scan_root.is_dir():
            continue
        for md_file in sorted(scan_root.rglob("*.md")):
            slot_only = is_slot_path(root, md_file)
            text = md_file.read_text(encoding="utf-8")
            skill_dir = skill_dir_for(md_file)
            fenced = False
            lineno = 0
            for raw_line in text.splitlines(keepends=True):
                lineno += 1
                stripped = raw_line.lstrip()
                if FENCE_RE.match(raw_line):
                    fenced = not fenced
                    continue
                if fenced:
                    continue

                line = raw_line.rstrip("\n")

                # Markdown link targets
                for target in LINK_ANY.findall(line):
                    t = target.split("#")[0]
                    if not t:
                        continue
                    if re.match(r"[a-z][a-z0-9+.-]*://", t, re.I):
                        continue
                    if is_candidate_prefix(t, skill_dir, slot_only):
                        check_ref(target, md_file, lineno, skill_dir)
                    elif t.startswith("./") or t.startswith("../"):
                        resolved = (md_file.parent / t).resolve()
                        if not resolved.exists():
                            add(md_file, lineno, f"path not found: {target}")
                    elif (
                        t
                        and not t.startswith("/")
                        and not t.startswith("#")
                        and "." in t.rsplit("/", 1)[-1]
                        and not t.startswith("<")
                    ):
                        # Bare relative link like x.md or foo/bar.md
                        resolved = (md_file.parent / t).resolve()
                        if not resolved.exists():
                            add(md_file, lineno, f"path not found: {target}")

                # Backtick paths
                for bt in BACKTICK_RE.findall(line):
                    if is_candidate_prefix(bt, skill_dir, slot_only):
                        check_ref(bt, md_file, lineno, skill_dir)

                # Explicit ${CLAUDE_SKILL_DIR}/... references in prose
                for tail in SKILL_DIR_REF.findall(line):
                    check_ref("${CLAUDE_SKILL_DIR}/" + tail, md_file, lineno, skill_dir)


# ── rule 2: frontmatter ───────────────────────────────────────────────────────

LENS_REQUIRED = {"name", "when", "required", "model-tier"}
LENS_MODEL_TIERS = {"default", "second-opinion"}
LENS_DEPTHS = ("quick", "standard", "deep")
ROUTING_CONFIG = "core/scripts/routing.json"
CHECKLIST_REQUIRED = {"applies-to"}
RECON_REQUIRED = {"skills", "when"}
GROUNDING_REQUIRED = {"skills"}
AFTER_REVIEW_REQUIRED = {"skills"}


def check_frontmatter(root, failures):
    core = root / "core"
    if not core.is_dir():
        return

    sdirs = {sd.name for sd in skill_dirs_in(root / "skills")} if (root / "skills").is_dir() else set()

    def add(path, msg):
        failures.append((str(path.relative_to(root)), 1, "frontmatter", msg))

    for slot in SLOT_FOLDERS:
        slot_dir = core / slot
        if not slot_dir.is_dir():
            continue
        for md in sorted(slot_dir.glob("*.md")):
            text = md.read_text(encoding="utf-8")
            fm = parse_frontmatter(text)
            rel = str(md.relative_to(root))
            if fm is None:
                add(md, f"missing frontmatter in {rel}")
                continue

            if slot == "lenses":
                for field in LENS_REQUIRED:
                    if blank(fm.get(field)):
                        add(md, f"missing required field '{field}' in {rel}")
                tier = fm.get("model-tier")
                if not blank(tier) and tier not in LENS_MODEL_TIERS:
                    add(md, f"model-tier '{tier}' not in {{default, second-opinion}} in {rel}")
                req = fm.get("required")
                if not blank(req) and not isinstance(req, bool):
                    add(md, f"'required' must be a boolean in {rel}")
                for field in ("name", "when"):
                    if not blank(fm.get(field)) and not text_value(fm.get(field)):
                        add(md, f"'{field}' must be text in {rel}")
                check_lens_routing(root, fm, rel, lambda msg, md=md: add(md, msg))

            elif slot == "checklists":
                at = fm.get("applies-to")
                if at is None:
                    add(md, f"missing required field 'applies-to' in {rel}")
                elif isinstance(at, list) and not at:
                    add(md, f"'applies-to' is empty in {rel}")
                elif at == "":
                    add(md, f"'applies-to' is empty in {rel}")
                elif not (text_value(at) or (isinstance(at, list) and all(text_value(x) for x in at))):
                    add(md, f"'applies-to' must be text or a list of text in {rel}")

            elif slot == "recon":
                for field in RECON_REQUIRED:
                    if blank(fm.get(field)):
                        add(md, f"missing required field '{field}' in {rel}")
                when = fm.get("when")
                if not blank(when) and not text_value(when):
                    add(md, f"'when' must be text in {rel}")
                skills = fm.get("skills")
                if skills is not None:
                    if isinstance(skills, list):
                        if not skills:
                            add(md, f"'skills' is empty in {rel}")
                        else:
                            for s in skills:
                                if s not in sdirs:
                                    add(md, f"'skills' lists '{s}' which is not a skill folder in {rel}")
                    else:
                        add(md, f"'skills' must be a list in {rel}")

            elif slot in ("grounding", "after-review"):
                if blank(fm.get("skills")):
                    add(md, f"missing required field 'skills' in {rel}")
                skills = fm.get("skills")
                if skills is not None and not (isinstance(skills, list) and all(text_value(x) for x in skills)):
                    add(md, f"'skills' must be a list of skill names in {rel}")
                when = fm.get("when")
                if not blank(when) and not text_value(when):
                    add(md, f"'when' must be text in {rel}")


def risk_signal_names(root):
    """Return the risk signal names in routing.json, or None when it is absent."""
    path = root / ROUTING_CONFIG
    if not path.is_file():
        return None
    return set(json.loads(path.read_text(encoding="utf-8")).get("riskSignals", {}))


def check_lens_routing(root, fm, rel, add):
    """Check the optional routing fields: path-patterns, risk-signals, and min-depth."""
    pats = fm.get("path-patterns")
    if pats is not None:
        if not isinstance(pats, list) or not pats:
            add(f"'path-patterns' must be a non-empty list in {rel}")
        else:
            for pat in pats:
                try:
                    re.compile(pat)
                except re.error as e:
                    add(f"'path-patterns' entry {pat!r} is not a valid regex ({e}) in {rel}")
    sigs = fm.get("risk-signals")
    if sigs is not None:
        if not isinstance(sigs, list) or not sigs:
            add(f"'risk-signals' must be a non-empty list in {rel}")
        else:
            known = risk_signal_names(root)
            if known is None:
                add(f"'risk-signals' needs {ROUTING_CONFIG}, which is missing, in {rel}")
            else:
                for s in sigs:
                    if s not in known:
                        add(f"'risk-signals' names '{s}', which {ROUTING_CONFIG} does not define, in {rel}")
    depth = fm.get("min-depth")
    if depth is not None and depth not in LENS_DEPTHS:
        add(f"'min-depth' {depth!r} not in {{quick, standard, deep}} in {rel}")


SEMVER_RE = re.compile(r"^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$")


def blank(value):
    """True when a required frontmatter value is absent or empty."""
    return value is None or value == "" or value == [] or value == {}


def text_value(value):
    """True for a non-empty string that is not a YAML boolean or number."""
    return isinstance(value, str) and value.strip() != ""


# ── rule 3: slot-link ─────────────────────────────────────────────────────────

def check_slot_link(root, failures):
    core = root / "core"
    if not core.is_dir():
        return

    # Build set of slot file root-relative paths
    slot_files = set()
    for slot in SLOT_FOLDERS:
        slot_dir = core / slot
        if slot_dir.is_dir():
            for f in slot_dir.glob("*.md"):
                slot_files.add(str(f.relative_to(root)))

    if not slot_files:
        return

    # Also keep the absolute paths for relative-link resolution
    slot_abs = {(root / p).resolve() for p in slot_files}

    def is_slot_ref(raw, file_path):
        """Return the slot file rel-path if raw resolves to a slot file, else None."""
        p = strip_path_noise(raw)
        if not p or re.match(r"[a-z][a-z0-9+.-]*://", p, re.I):
            return None
        if PLACEHOLDER_RE.search(p):
            return None
        if any(c in p for c in GLOB_CHARS):
            return None

        # Resolve: a package-root form against the root, anything else
        # against the root first and then against the linking file's folder.
        anchored = False
        for pfx in ("${CLAUDE_PLUGIN_ROOT}/", "<root>/"):
            if p.startswith(pfx):
                p = p[len(pfx):]
                anchored = True
        bases = [root] if anchored else [root, file_path.parent]
        resolved = None
        for base in bases:
            try:
                cand = str((base / p).resolve().relative_to(root.resolve())).replace("\\", "/")
            except ValueError:
                continue
            if cand in slot_files:
                resolved = cand
                break
        if resolved is None:
            return None
        # Normalize separators
        resolved = resolved.replace("\\", "/")
        if resolved in slot_files:
            return resolved
        return None

    def add(path, lineno, msg):
        failures.append((str(path.relative_to(root)), lineno, "slot-link", msg))

    for d in SCAN_DIRS:
        scan_root = root / d
        if not scan_root.is_dir():
            continue
        for md_file in sorted(scan_root.rglob("*.md")):
            # Skip if this file IS a slot file
            try:
                rel_self = str(md_file.relative_to(root))
            except ValueError:
                continue

            text = md_file.read_text(encoding="utf-8")
            fenced = False
            lineno = 0
            for raw_line in text.splitlines(keepends=True):
                lineno += 1
                if FENCE_RE.match(raw_line):
                    fenced = not fenced
                    continue
                if fenced:
                    continue
                line = raw_line.rstrip("\n")

                # Markdown links
                for target in LINK_ANY.findall(line):
                    hit = is_slot_ref(target, md_file)
                    if hit and hit != rel_self:
                        add(md_file, lineno, f"links to slot file {hit}")

                # Backtick paths
                for bt in BACKTICK_RE.findall(line):
                    hit = is_slot_ref(bt, md_file)
                    if hit and hit != rel_self:
                        add(md_file, lineno, f"names slot file {hit}")


# ── rule 4: adapters ──────────────────────────────────────────────────────────

def check_adapters(root, failures):
    harnesses_dir = root / "harnesses"
    agents_dir = root / "agents"
    if not harnesses_dir.is_dir():
        return

    def add(path, msg):
        failures.append((str(path.relative_to(root)), 1, "adapters", msg))

    agent_files = sorted(agents_dir.glob("*.md")) if agents_dir.is_dir() else []

    for harness_dir in sorted(harnesses_dir.iterdir()):
        if not harness_dir.is_dir():
            continue
        runtime = harness_dir / "runtime.md"
        if not runtime.is_file():
            continue
        text = runtime.read_text(encoding="utf-8")
        fm = parse_frontmatter(text)
        if fm is None or "agent-adapters" not in fm:
            add(runtime, f"harnesses/{harness_dir.name}/runtime.md missing 'agent-adapters' in frontmatter")
            continue

        pattern = fm["agent-adapters"]
        if pattern == "none":
            continue

        # For each agent, resolve the pattern
        for agent_file in agent_files:
            agent_name = agent_file.stem  # e.g. "reviewer"
            adapter_path_str = pattern.replace("<agent>", agent_name)
            adapter_path = root / adapter_path_str
            if not adapter_path.exists():
                add(runtime, f"agent '{agent_name}' missing adapter at {adapter_path_str}")


# ── rule 5: deny ──────────────────────────────────────────────────────────────

def load_deny_patterns(root):
    deny_file = root / "scripts" / "deny-strings.txt"
    if not deny_file.is_file():
        return []
    patterns = []
    for line in deny_file.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        patterns.append(re.compile(line, re.IGNORECASE))
    return patterns


# The hooks ship with the plugin, and a recorded file of a Go test is copied from a real run. Neither may
# hold a home path or a real organization, so the rule reads them too.
DENY_EXTRA_DIRS = ("hooks",)
DENY_TESTDATA_ROOT = "internal"

WIDE_DENY = r"\btype40\b"
WIDE_SCAN_DIRS = ("bench", "tests")
# These tests exercise the pattern itself.
WIDE_EXEMPT = {"tests/check_package_test.py"}


def check_deny(root, failures):
    patterns = load_deny_patterns(root)
    if not patterns:
        return

    scan_roots = [root / d for d in SCAN_DIRS + DENY_EXTRA_DIRS]
    internal = root / DENY_TESTDATA_ROOT
    if internal.is_dir():
        scan_roots += sorted(p for p in internal.rglob("testdata") if p.is_dir())
    for scan_root in scan_roots:
        if not scan_root.is_dir():
            continue
        for f in sorted(scan_root.rglob("*")):
            if not f.is_file():
                continue
            if is_test_file(f):
                continue
            try:
                text = f.read_text(encoding="utf-8")
            except (UnicodeDecodeError, OSError):
                continue
            for lineno, line in enumerate(text.splitlines(), 1):
                for pat in patterns:
                    if pat.search(line):
                        failures.append((
                            str(f.relative_to(root)),
                            lineno,
                            "deny",
                            f"matched deny pattern {pat.pattern!r}: {line.strip()[:80]}",
                        ))
                        break  # one failure per line is enough

    # The retired harness name stays out of the bench and the tests as well. The other
    # names are legitimate there, so only this one pattern widens.
    wide = [p for p in patterns if p.pattern == WIDE_DENY]
    for d in WIDE_SCAN_DIRS:
        scan_root = root / d
        if not scan_root.is_dir():
            continue
        for f in sorted(scan_root.rglob("*")):
            if not f.is_file() or f.relative_to(root).as_posix() in WIDE_EXEMPT:
                continue
            try:
                text = f.read_text(encoding="utf-8")
            except (UnicodeDecodeError, OSError):
                continue
            for lineno, line in enumerate(text.splitlines(), 1):
                for pat in wide:
                    if pat.search(line):
                        failures.append((
                            str(f.relative_to(root)),
                            lineno,
                            "deny",
                            f"matched deny pattern {pat.pattern!r}: {line.strip()[:80]}",
                        ))


# ── rule 6: cap ───────────────────────────────────────────────────────────────

def cap_regions(text):
    """Return ([(open_line, cap, words)], [error_messages])."""
    regions, errors = [], []
    fenced, fence_line, suppressed = False, None, []
    open_line, cap, words = None, None, 0

    for i, raw in enumerate(text.splitlines(), start=1):
        if FENCE_RE.match(raw):
            fenced = not fenced
            fence_line = i if fenced else None
        line = raw.strip()
        if fenced and (CAP_OPEN_RE.match(line) or CAP_CLOSE_RE.match(line)):
            suppressed.append(i)
        if not fenced:
            if CAP_NEARMISS_RE.search(line) and not (
                CAP_OPEN_RE.match(line) or CAP_CLOSE_RE.match(line)
            ):
                errors.append(
                    f"line {i}: reads as a cap marker but is not one — "
                    "a marker is exactly `<!-- cap: N -->` or `<!-- /cap -->`, alone on its line"
                )
            opened = CAP_OPEN_RE.match(line)
            if opened:
                if open_line is not None:
                    errors.append(
                        f"line {i}: opens a cap region inside the one opened on line {open_line}"
                    )
                    continue
                open_line, words = i, 0
                raw_cap = opened.group(1)
                cap = int(raw_cap) if raw_cap.isdigit() else None
                if cap is None:
                    errors.append(f"line {i}: cap `{raw_cap}` is not a whole number")
                continue
            if CAP_CLOSE_RE.match(line):
                if open_line is None:
                    errors.append(
                        f"line {i}: `<!-- /cap -->` closes a region that was never opened"
                    )
                    continue
                if cap is not None:
                    regions.append((open_line, cap, words))
                open_line, cap = None, None
                continue
        if open_line is not None:
            words += len(line.split())

    if open_line is not None:
        errors.append(f"line {open_line}: `<!-- cap: ... -->` is never closed")
    if fenced and suppressed:
        errors.append(
            f"line {fence_line}: a code fence opens here and never closes, so the cap marker(s) "
            f"on line(s) {', '.join(str(n) for n in suppressed)} were read as fenced example text"
        )
    return regions, errors


def check_cap(root, failures):
    for d in CAP_ROOTS:
        cap_dir = root / d
        if not cap_dir.is_dir():
            continue
        for md in sorted(cap_dir.rglob("*.md")):
            text = md.read_text(encoding="utf-8")
            rel = str(md.relative_to(root))
            regions, errors = cap_regions(text)
            for err in errors:
                # Extract line number from error message
                m = re.match(r"line (\d+):", err)
                lineno = int(m.group(1)) if m else 1
                failures.append((rel, lineno, "cap", err))
            for open_line, cap, words in regions:
                if words > cap:
                    failures.append((
                        rel,
                        open_line,
                        "cap",
                        f"capped region is {words} words, over the {cap}-word cap",
                    ))


# ── rule 7: version ───────────────────────────────────────────────────────────

def check_version(root, failures):
    versions = {}

    def read_json_version(path):
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
            return data.get("version")
        except (OSError, json.JSONDecodeError):
            return None

    pkg = root / "package.json"
    if pkg.is_file():
        v = read_json_version(pkg)
        if v:
            versions["package.json"] = v

    for pdir in (".claude-plugin", ".codex-plugin"):
        pf = root / pdir / "plugin.json"
        if pf.is_file():
            v = read_json_version(pf)
            if v:
                versions[str(pf.relative_to(root))] = v

    sdirs = skill_dirs_in(root / "skills") if (root / "skills").is_dir() else []
    for sd in sdirs:
        skill_md = sd / "SKILL.md"
        if not skill_md.is_file():
            continue
        # Case-sensitive: only literal SKILL.md counts
        if "SKILL.md" not in {e.name for e in os.scandir(sd)}:
            continue
        text = skill_md.read_text(encoding="utf-8")
        fm = raw_frontmatter(text)
        if fm:
            m = VERSION_LINE_RE.search(fm)
            if m:
                rel = str(skill_md.relative_to(root))
                versions[rel] = m.group(1).strip()
                if RELEASE_MARKER not in (m.group(2) or ""):
                    failures.append((rel, 1, "version",
                                     f"version line in {rel} lacks '# {RELEASE_MARKER}', "
                                     "so release-please will not bump it"))

    required = ["package.json", ".claude-plugin/plugin.json", ".codex-plugin/plugin.json"]
    for sd in sdirs:
        if "SKILL.md" in {e.name for e in os.scandir(sd)}:
            required.append(str((sd / "SKILL.md").relative_to(root)))
    for name in required:
        if name not in versions:
            failures.append((name, 1, "version", f"missing version in {name}"))
        elif not SEMVER_RE.match(str(versions[name])):
            failures.append((name, 1, "version", f"version '{versions[name]}' is not semver in {name}"))

    manifest = root / ".release-please-manifest.json"
    try:
        data = json.loads(manifest.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as e:
        failures.append((manifest.name, 1, "version", f"cannot read {manifest.name}: {e}"))
    else:
        released = data.get(".") if isinstance(data, dict) else None
        if released is None:
            failures.append((manifest.name, 1, "version", f"{manifest.name} has no '.' version"))
        elif not isinstance(released, str) or not SEMVER_RE.match(released):
            failures.append((manifest.name, 1, "version", f"version '{released}' is not semver in {manifest.name}"))
        else:
            versions[manifest.name] = released

    check_release_config(root, required, failures)

    if len(set(versions.values())) > 1:
        lines = ", ".join(f"{k}={v}" for k, v in sorted(versions.items()))
        failures.append(("package.json", 1, "version", f"version mismatch: {lines}"))


def check_release_config(root, versioned, failures):
    """Every versioned file MUST be an extra-file that release-please bumps."""
    name = "release-please-config.json"
    try:
        config = json.loads((root / name).read_text(encoding="utf-8"))
        extra = config["packages"]["."]["extra-files"]
    except (OSError, json.JSONDecodeError, KeyError, TypeError) as e:
        failures.append((name, 1, "version", f"cannot read packages['.']['extra-files'] in {name}: {e!r}"))
        return
    entries = [e if isinstance(e, dict) else {"path": e} for e in extra]
    for rel in versioned:
        covered = False
        for e in entries:
            path = e.get("path", "")
            if e.get("glob"):
                match = fnmatch.fnmatchcase(rel, path)
            else:
                match = rel == path
            if not match:
                continue
            if rel.endswith(".json"):
                covered = e.get("type") == "json" and e.get("jsonpath") == "$.version"
            else:
                covered = e.get("type") == "generic"
            if covered:
                break
        if not covered:
            failures.append((name, 1, "version",
                             f"{rel} is versioned but no extra-file in {name} bumps it "
                             "(JSON needs type json with jsonpath $.version, SKILL.md needs type generic)"))


# ── rule 8: skill-rules ───────────────────────────────────────────────────────

def description_of(text):
    """Return (description_text, style) where style is 'folded'|'literal'|'inline'|None."""
    fm = raw_frontmatter(text)
    if fm is None:
        return None, None
    fm_for_regex = fm + "\n"
    style_m = DESC_STYLE_RE.search(fm)
    marker = style_m.group(1) if style_m else None
    if marker in (">-", ">"):
        body = DESC_FOLDED_RE.search(fm_for_regex)
        return (" ".join(body.group(1).split()) if body else ""), "folded"
    if marker in ("|", "|-"):
        return "", "literal"
    inline = re.search(r"^description:[ \t]*(?!\s*[>|])(\S.*)$", fm, re.M)
    if inline:
        return inline.group(1).strip(), "inline"
    return None, None


def check_skill_rules(root, deny_patterns, failures):
    if not (root / "skills").is_dir():
        return
    sdirs = skill_dirs_in(root / "skills")

    # Home-skill patterns from deny-strings (the last 4 entries covering home skill names)
    home_skill_patterns = [
        p for p in deny_patterns
        if any(
            name in p.pattern
            for name in ("pickup", "implement", "personal-voice", "round-table")
        )
    ]

    for sd in sdirs:
        skill_md = sd / "SKILL.md"
        text = skill_md.read_text(encoding="utf-8")
        rel = str(skill_md.relative_to(root))
        fm = raw_frontmatter(text)
        name_m = NAME_RE.search(fm) if fm else None
        name = name_m.group(1) if name_m else sd.name

        def add(msg):
            failures.append((rel, 1, "skill-rules", msg))

        desc, style = description_of(text)
        if style is None:
            add(f"{name}: no `description:` in frontmatter")
        elif style == "literal":
            add(f"{name}: description uses a literal `|` block; use the folded `>-` form")
        elif style != "folded":
            add(f"{name}: description is not a folded `>-` block (style: {style!r})")

        if desc is not None and len(desc.split()) > DESCRIPTION_WORD_CAP:
            add(
                f"{name}: description is {len(desc.split())} words, "
                f"over the {DESCRIPTION_WORD_CAP}-word cap"
            )

        # A skill's text is in its guide, and its SKILL.md is a stub. The rules that read the text read both
        # files, or a stub would hide the text from them.
        guide_md = root / GUIDES_DIR / f"{sd.name}.md"
        files = [(rel, text)]
        if guide_md.is_file():
            files.append((str(guide_md.relative_to(root)), guide_md.read_text(encoding="utf-8")))

        if fm and FORK_RE.search(fm):
            body_start = text.find("\n---\n", 3)
            body = text[body_start + 5:] if body_start >= 0 else text
            body = "\n".join([body] + [t for _, t in files[1:]])
            if SPAWN_RE.search(body) and (CONSUME_RE.search(body) or MERGE_RE.search(body)):
                add(
                    f"{name}: sets `context: fork` and body waits on spawned agents; "
                    "drop the fork or dispatch one agent via `agent:` frontmatter"
                )

        for file_rel, file_text in files:
            if file_text and not file_text.endswith("\n"):
                failures.append((file_rel, 1, "skill-rules", f"{name}: {file_rel} does not end with a newline"))

            for i, line in enumerate(file_text.splitlines(), 1):
                bad = [c for c in CODE_SPAN_RE.sub("", line) if is_emoji(c)]
                if bad:
                    shown = " ".join(
                        f"{c!r} ({unicodedata.name(c, 'U+%04X' % ord(c))})"
                        for c in bad[:3]
                    )
                    failures.append((file_rel, i, "skill-rules", f"{name}: emoji on line {i} — {shown}"))

        # home-skill: description must not name home skills
        if desc:
            for pat in home_skill_patterns:
                if pat.search(desc):
                    add(
                        f"{name}: description names a home skill "
                        f"(matched {pat.pattern!r})"
                    )
                    break


# ── rule 9: resolve-grant ─────────────────────────────────────────────────────

# The three review skills run `gadfly method resolve` at their first step, and read the folder that it
# names. A run with no one to approve is refused both, unless the skill's allowed-tools grants them.
RESOLVE_SKILLS = ("gadfly-review-local", "gadfly-review-pr", "gadfly-review-repo")
RESOLVE_GRANTS = ("Bash(gadfly method resolve *)", "Read(~/.local/state/gadfly/resolved/**)")


def check_resolve_grant(root, failures):
    for name in RESOLVE_SKILLS:
        for rel in (Path(GUIDES_DIR) / f"{name}.md", Path("skills") / name / "SKILL.md"):
            f = root / rel
            if not f.is_file():
                continue
            fm = parse_frontmatter(f.read_text(encoding="utf-8")) or {}
            tools = fm.get("allowed-tools") or []
            for grant in RESOLVE_GRANTS:
                if grant not in tools:
                    failures.append((
                        str(rel), 1, "resolve-grant",
                        f"allowed-tools lacks `{grant}`: a review with no one to approve cannot resolve its flavor",
                    ))


# ── main ──────────────────────────────────────────────────────────────────────

# ── rule 9: results ───────────────────────────────────────────────────────────

RESULT_FILES = ("bench/results.jsonl", "bench/RESULTS.md")


def check_results(root, failures):
    """The bench ledger and its view hold no work names, and the view matches the ledger."""
    if not (root / RESULT_FILES[0]).is_file():
        return
    patterns = load_deny_patterns(root)
    for rel in RESULT_FILES:
        f = root / rel
        if not f.is_file():
            continue
        for lineno, line in enumerate(f.read_text(encoding="utf-8").splitlines(), 1):
            for pat in patterns:
                if pat.search(line):
                    failures.append((rel, lineno, "deny", f"matched deny pattern {pat.pattern!r}"))
                    break
    out = subprocess.run([sys.executable, str(root / "bench" / "results.py"), "check",
                          "--ledger", str(root / RESULT_FILES[0]), "--view", str(root / RESULT_FILES[1]),
                          "--cases", str(root / "bench" / "cases.txt")],
                         capture_output=True, text=True)
    if out.returncode != 0:
        failures.append((RESULT_FILES[1], 0, "results", (out.stderr or out.stdout).strip()))


def main():
    ap = argparse.ArgumentParser(description="Gadfly package integrity check")
    ap.add_argument(
        "--root",
        type=Path,
        default=None,
        help="package root directory (default: parent of this script's directory)",
    )
    args = ap.parse_args()

    root = args.root
    if root is None:
        root = Path(__file__).resolve().parent.parent
    root = root.resolve()

    failures = []
    deny_patterns = load_deny_patterns(root)

    check_paths(root, failures)
    check_frontmatter(root, failures)
    check_slot_link(root, failures)
    check_adapters(root, failures)
    check_deny(root, failures)
    check_cap(root, failures)
    check_version(root, failures)
    check_skill_rules(root, deny_patterns, failures)
    check_resolve_grant(root, failures)
    check_results(root, failures)

    if not failures:
        counts = sum(1 for d in SCAN_DIRS if (root / d).is_dir())
        print(f"check-package: OK ({counts} scan directories, 10 rules)")
        return 0

    # Group by rule for the summary
    from collections import Counter
    rule_counts = Counter(r for _, _, r, _ in failures)
    for file_path, lineno, rule, msg in sorted(failures):
        print(f"{file_path}:{lineno}: [{rule}] {msg}")

    summary = ", ".join(f"{rule}:{n}" for rule, n in sorted(rule_counts.items()))
    print(f"\ncheck-package: {len(failures)} failure(s) — {summary}")
    return 1


if __name__ == "__main__":
    sys.exit(main())
