"""Decide a change's risk verdict: `low`, `medium`, `high` or `unknown`, with the rules that fired.

route.py gathers the facts and calls `verdict`. The rules come from two places. gadfly's own
ceiling is in routing.json: each risk signal, destructive SQL on added lines, an edit of the
rule files, and the size limit, each with its tier. A reviewed repository MAY add its own rules in
`risk-rules.yml`, schema 1, where every rule is high, or schema 2, where a rule MAY be medium. The verdict is the highest tier of a rule that fired, else `low`. A
failure makes the verdict `unknown`, unless a high rule fired, because the failure can hide one.
"""
import bisect
import functools
import re

SCHEMA_KEYS = ("schema", "test_paths", "size", "rules", "judgement_lines")
SIZE_KEYS = ("max_lines", "max_files", "basis")
AXES = ("consequence", "proneness")
TIERS = ("low", "medium", "high")
RULE_TIERS = ("medium", "high")
DEFAULT_SIZE = {"maxLines": 1500, "maxFiles": 40, "basis": "excl_generated"}
RUBRIC_ID = re.compile(r"^[ \t]*(?:[-*+][ \t]+|[0-9]+[.)][ \t]+|#+[ \t]+)?(?:\*\*|__)?([HM][0-9]+)(?:[^0-9].*)?$")


class RiskError(Exception):
    pass


# ── a YAML subset ─────────────────────────────────────────────────────────────
# The standard library reads no YAML, and the plugin installs no package. A rule file uses
# block mappings, block lists, one-line flow lists and one-line scalars. Anything else is an
# error, so that a file this reader does not understand gives `unknown`, not a wrong verdict.

KEY = re.compile(r"^([A-Za-z_][\w.-]*)[ \t]*:(?:[ \t]+(.*))?$")


def _strip_comment(line):
    quote, prev, i = None, " ", 0
    while i < len(line):
        ch = line[i]
        if quote == '"' and ch == "\\":
            prev, i = "x", i + 2
            continue
        if quote == "'" and line.startswith("''", i):
            prev, i = "x", i + 2
            continue
        if quote:
            if ch == quote:
                quote = None
        elif ch in "'\"" and prev in " \t-:[,":
            quote = ch
        elif ch == "#" and prev in " \t":
            return line[:i]
        prev, i = ch, i + 1
    return line


def _lines(text):
    out = []
    for n, raw in enumerate(text.split("\n"), 1):
        body = raw.lstrip(" ")
        if body.startswith("\t"):
            raise RiskError(f"line {n}: a tab indents the line")
        line = _strip_comment(raw).rstrip()
        if not line.strip() or (not out and line == "---"):
            continue
        out.append([len(line) - len(line.lstrip(" ")), line.strip(), n])
    return out


def _quoted(s, n):
    q = s[0]
    out, i = [], 1
    while i < len(s):
        ch = s[i]
        if q == "'" and ch == "'":
            if s[i + 1:i + 2] == "'":
                out.append("'")
                i += 2
                continue
            return "".join(out), s[i + 1:]
        if q == '"' and ch == '"':
            return "".join(out), s[i + 1:]
        if q == '"' and ch == "\\":
            esc = {"\\": "\\", '"': '"', "/": "/", "n": "\n", "t": "\t", " ": " "}.get(s[i + 1:i + 2])
            if esc is None:
                raise RiskError(f"line {n}: unsupported escape in {s!r}")
            out.append(esc)
            i += 2
            continue
        out.append(ch)
        i += 1
    raise RiskError(f"line {n}: unclosed quote in {s!r}")


def _scalar(s, n):
    if not s:
        raise RiskError(f"line {n}: empty value")
    if s[0] in "'\"":
        value, rest = _quoted(s, n)
        if rest.strip():
            raise RiskError(f"line {n}: text after a quoted value: {s!r}")
        return value
    if s[0] == "[":
        if not s.endswith("]"):
            raise RiskError(f"line {n}: a flow list must close on its line: {s!r}")
        items, body = [], s[1:-1].strip()
        while body:
            if body[0] in "'\"":
                value, body = _quoted(body, n)
                body = body.strip()
            else:
                value, sep, body = body.partition(",")
                value = value.strip()
                # YAML reads `key: value` in a flow list as a mapping. Read as a string, it would be a glob that
                # matches nothing.
                if value.endswith(":") or ": " in value:
                    raise RiskError(f"line {n}: a mapping in a flow list is not supported: {s!r}")
                value, body = _scalar(value, n), sep + body
            items.append(value)
            if body and not body.startswith(","):
                raise RiskError(f"line {n}: bad flow list {s!r}")
            body = body[1:].strip()
        return items
    if s[0] in "{&*!|>%@`" or s.startswith(("- ", "? ")):
        raise RiskError(f"line {n}: unsupported YAML {s!r}")
    if re.fullmatch(r"-?[0-9]+", s):
        return int(s)
    if s in ("true", "false"):
        return s == "true"
    if s in ("null", "~"):
        return None
    return s


def _block(lines, i, indent):
    if lines[i][1] == "-" or lines[i][1].startswith("- "):
        return _list(lines, i, indent)
    return _map(lines, i, indent)


def _nested(lines, i, indent, list_at_same_indent):
    """The value of a key or a dash with nothing after it: a deeper block, or null."""
    if i < len(lines):
        nxt_indent, nxt_text = lines[i][0], lines[i][1]
        is_item = nxt_text == "-" or nxt_text.startswith("- ")
        if nxt_indent > indent or (list_at_same_indent and nxt_indent == indent and is_item):
            return _block(lines, i, nxt_indent)
    return None, i


def _map(lines, i, indent):
    out = {}
    while i < len(lines) and lines[i][0] >= indent:
        ind, text, n = lines[i]
        if ind > indent:
            raise RiskError(f"line {n}: unexpected indent")
        m = KEY.match(text)
        if not m:
            raise RiskError(f"line {n}: expected `key: value`, got {text!r}")
        key, rest = m.group(1), m.group(2)
        if key in out:
            raise RiskError(f"line {n}: key {key!r} appears twice")
        if rest:
            out[key], i = _scalar(rest, n), i + 1
        else:
            out[key], i = _nested(lines, i + 1, indent, True)
    return out, i


def _list(lines, i, indent):
    out = []
    while i < len(lines) and lines[i][0] == indent and (lines[i][1] == "-" or lines[i][1].startswith("- ")):
        _, text, n = lines[i]
        rest = text[1:].lstrip(" ")
        if not rest:
            value, i = _nested(lines, i + 1, indent, False)
        elif KEY.match(rest):
            # The mapping's first key shares the dash's line. Its column is the mapping's indent.
            lines[i] = [indent + len(text) - len(rest), rest, n]
            value, i = _map(lines, i, lines[i][0])
        else:
            value, i = _scalar(rest, n), i + 1
        out.append(value)
    if i < len(lines) and lines[i][0] > indent:
        raise RiskError(f"line {lines[i][2]}: unexpected indent")
    return out, i


def parse_yaml(text):
    lines = _lines(text)
    if not lines:
        return None
    value, i = _block(lines, 0, lines[0][0])
    if i < len(lines):
        raise RiskError(f"line {lines[i][2]}: unexpected indent")
    return value


# ── rule files ────────────────────────────────────────────────────────────────

def rubric_ids(text):
    """The H<n> and M<n> ids that open a list item, numbered or not, or a heading of risk.md, in order, once each."""
    ids = []
    for line in text.splitlines():
        m = RUBRIC_ID.match(line)
        if m and m.group(1) not in ids:
            ids.append(m.group(1))
    return ids


def _text(v):
    return isinstance(v, str) and v != ""


def _pos_int(v):
    return type(v) is int and v > 0


@functools.lru_cache(maxsize=None)
def line_pattern(pattern):
    try:
        return re.compile(pattern, re.I)
    except re.error as e:
        raise RiskError(f"bad pattern {pattern!r}: {e}") from e


def check_rule(rule, where, tiers=("high",)):
    if not isinstance(rule, dict):
        raise RiskError(f"{where} must be a mapping")
    rid = rule.get("id")
    if not _text(rid):
        raise RiskError(f"{where} needs a non-empty string id")
    if rule.get("tier") not in tiers:
        raise RiskError(f"rule {rid} must have tier {' or '.join(tiers)}, got {rule.get('tier')!r}")
    if rule.get("axis") not in AXES:
        raise RiskError(f"rule {rid} axis must be consequence or proneness")
    if not _text(rule.get("reason")):
        raise RiskError(f"rule {rid} needs a non-empty reason")
    paths = rule.get("paths")
    if not (isinstance(paths, list) and paths and all(_text(p) for p in paths)):
        raise RiskError(f"rule {rid} needs a non-empty paths list of strings")
    lines = rule.get("added_line_patterns", [])
    if not (isinstance(lines, list) and all(_text(p) for p in lines)):
        raise RiskError(f"rule {rid} added_line_patterns must be a list of strings")
    for p in lines:
        line_pattern(p)
    return {"id": rid, "tier": rule["tier"], "axis": rule["axis"], "reason": rule["reason"], "paths": paths,
            "addedLinePatterns": lines}


def load_repo_rules(rules_text, rubric_text):
    """Check `risk-rules.yml` and `risk.md` against schema 1 or 2. Raise RiskError on the first fault.

    Schema 2 adds `tier: medium` beside `tier: high` on a rule and on a judgement line, and the `excl_generated`
    size basis, its default. Schema 1 reads as it always has: every rule and judgement line is high.
    """
    data = parse_yaml(rules_text)
    if not isinstance(data, dict):
        raise RiskError("risk-rules.yml must be a mapping")
    unknown = [k for k in data if k not in SCHEMA_KEYS]
    if unknown:
        raise RiskError(f"unknown top-level key(s): {', '.join(unknown)}")
    schema = data.get("schema")
    if type(schema) is not int or schema not in (1, 2):
        raise RiskError(f"unsupported schema {schema!r}, expected 1 or 2")
    tiers = ("high",) if schema == 1 else RULE_TIERS
    raw = data.get("rules", [])
    if not isinstance(raw, list):
        raise RiskError("rules must be a list")
    rules = [check_rule(r, "repo rule", tiers) for r in raw]
    ids = [r["id"] for r in rules]
    if len(ids) != len(set(ids)):
        raise RiskError("repo rule ids must be unique")
    tests = data.get("test_paths", [])
    if not (isinstance(tests, list) and all(_text(p) for p in tests)):
        raise RiskError("test_paths must be a list of strings")
    size = data.get("size", {})
    if not isinstance(size, dict):
        raise RiskError("size must be a mapping")
    if any(k not in SIZE_KEYS for k in size):
        raise RiskError("size may only set max_lines, max_files and basis")
    for key in ("max_lines", "max_files"):
        if not _pos_int(size.get(key, 1)):
            raise RiskError(f"size.{key} must be a positive integer")
    bases = ("total", "excl_tests") if schema == 1 else ("total", "excl_tests", "excl_generated")
    basis = size.get("basis", "total" if schema == 1 else DEFAULT_SIZE["basis"])
    if basis not in bases:
        raise RiskError(f"size.basis must be {', '.join(bases[:-1])} or {bases[-1]}")
    judgement = data.get("judgement_lines", [])
    if not (isinstance(judgement, list)
            and all(isinstance(j, dict) and _text(j.get("id")) and j.get("axis") in AXES for j in judgement)):
        raise RiskError("judgement_lines must be a list of {id, axis}")
    if schema == 2:
        for j in judgement:
            if j.get("tier", "high") not in RULE_TIERS:
                raise RiskError(f"judgement line {j['id']} tier must be medium or high, got {j['tier']!r}")
    judged = [j["id"] for j in judgement]
    if schema == 2 and len(judged) != len(set(judged)):
        raise RiskError("judgement line ids must be unique, so that each has one tier")
    clash = [i for i in ids if i in judged]
    if clash:
        raise RiskError(f"repo rule id(s) collide with a judgement_lines id: {', '.join(clash)}")
    rubric = rubric_ids(rubric_text) if rubric_text is not None else []
    # Only a judgement line reads the rubric, so a rubric with no ids is an error only when a judgement line exists.
    if judged and rubric_text is not None and not rubric:
        raise RiskError("risk.md has no H<n>/M<n> ids; ids must start a list item or heading")
    missing = [j for j in judged if j not in rubric]
    if missing:
        raise RiskError(f"judgement line {', '.join(missing)} is not in risk.md")
    return {
        "rules": rules,
        "testPaths": tests,
        "size": {"maxLines": size.get("max_lines", DEFAULT_SIZE["maxLines"]),
                 "maxFiles": size.get("max_files", DEFAULT_SIZE["maxFiles"]),
                 "basis": basis},
        "judgementLines": judged,
    }


def load_ceiling(text, cfg):
    """Check `risk-ceiling.yml`, gadfly's own file. Return the built-in entries that it turns off, as `off`, and
    the tier that it gives a built-in entry, as `tiers`.

    The file is apart from `risk-rules.yml` because another classifier reads that one and refuses a key it does
    not know. `risk-rules` and `size` are not built-in entries that a repo can turn off, and `risk-rules` keeps
    its tier, so that a repo cannot lower the bar on a change to its own rules.
    """
    data = parse_yaml(text)
    if not isinstance(data, dict):
        raise RiskError("risk-ceiling.yml must be a mapping")
    unknown = [k for k in data if k not in ("schema", "turn_off", "tiers")]
    if unknown:
        raise RiskError(f"unknown top-level key(s): {', '.join(unknown)}")
    if type(data.get("schema")) is not int or data["schema"] != 1:
        raise RiskError(f"unsupported schema {data.get('schema')!r}, expected 1")
    names = data.get("turn_off", [])
    if not (isinstance(names, list) and all(_text(n) for n in names)):
        raise RiskError("turn_off must be a list of names")
    allowed = list(cfg["riskSignals"]) + [r["id"] for r in cfg["risk"]["ceiling"]]
    for name in names:
        if name not in allowed:
            raise RiskError(f"turn_off names {name!r}, which is not a built-in entry a repo can turn off; "
                            f"it takes {', '.join(allowed)}")
    tiers = data.get("tiers", {})
    if not isinstance(tiers, dict):
        raise RiskError("tiers must be a mapping of a built-in entry to its tier")
    for name, tier in tiers.items():
        if name not in allowed + ["size"]:
            raise RiskError(f"tiers names {name!r}, which is not a built-in entry whose tier a repo can change; "
                            f"it takes {', '.join(allowed + ['size'])}")
        if tier not in RULE_TIERS:
            raise RiskError(f"tiers gives {name} the tier {tier!r}; a tier is medium or high")
        if name in names:
            raise RiskError(f"{name} is both turned off and given a tier")
    return {"off": list(dict.fromkeys(names)), "tiers": tiers}


# ── globs ─────────────────────────────────────────────────────────────────────
# Schema 1's globs: `**/` is zero or more folders, `**` is any text, `*` and `?` stay inside one
# folder, and every other character is itself. A glob matches the whole path, case-sensitively.
# The glob comes from the reviewed repository, so it runs as a state set, not a backtracking regex.

_ANY, _NOT_SLASH = object(), object()


class _Glob:
    def __init__(self, glob):
        self.edges, self.eps = [[]], [[]]
        cur, i = 0, 0
        while i < len(glob):
            if glob.startswith("**/", i):
                loop, nxt = self._state(), self._state()
                self.eps[cur] += [loop, nxt]
                self.edges[loop] += [(_ANY, loop), ("/", nxt)]
                cur, i = nxt, i + 3
            elif glob.startswith("**", i) or glob[i] == "*":
                test = _ANY if glob.startswith("**", i) else _NOT_SLASH
                loop = self._state()
                self.eps[cur].append(loop)
                self.edges[loop].append((test, loop))
                cur, i = loop, i + (2 if test is _ANY else 1)
            else:
                nxt = self._state()
                self.edges[cur].append((_NOT_SLASH if glob[i] == "?" else glob[i], nxt))
                cur, i = nxt, i + 1
        self.accept = cur

    def _state(self):
        self.edges.append([])
        self.eps.append([])
        return len(self.edges) - 1

    def _close(self, states):
        seen, todo = set(states), list(states)
        while todo:
            for nxt in self.eps[todo.pop()]:
                if nxt not in seen:
                    seen.add(nxt)
                    todo.append(nxt)
        return seen

    def match(self, path):
        live = self._close([0])
        for ch in path:
            hits = [to for st in live for test, to in self.edges[st]
                    if test is _ANY or (test is _NOT_SLASH and ch != "/") or test == ch]
            if not hits:
                return False
            live = self._close(hits)
        return self.accept in live


@functools.lru_cache(maxsize=None)
def _compiled(glob):
    return _Glob(glob)


def glob_match(glob, path):
    return _compiled(glob).match(path)


# ── the verdict ───────────────────────────────────────────────────────────────

# Repo rules match the raw lines, not sql_code's text, because another classifier reads the same rule files.
SQL_RULES = ("destructive-sql",)
# An unclosed /* runs to the end and is kept, so a comment that closes outside the hunk hides nothing.
# MySQL runs the body of /*! */, and /*+ */ is a hint, so neither is a comment.
# A name in backticks or brackets holds no `;`, and one in brackets no quote and follows no name, so that an array's
# brackets and subscripts cannot swallow a string or a statement or hide the column they index.
SQL_NOISE = re.compile(r"/\*(?![!+]).*?(?:\*/|\Z)|--[^\n]*|'(?:[^'\n]|'')*'" r'|"(?:[^"\n]|"")*"'
                       r"|`(?:[^`\n;]|``)*`|(?<![\w\])\"])\[[^\]\n'\";]*\]", re.S)


def sql_code(lines):
    """One hunk's statements as the patterns see them, each with the index of the line it starts on.
    SQL comments are dropped, quoted strings emptied, and an identifier in double quotes, backticks or brackets read as
    "q_<name>", so that none of them fires or clears a rule.
    A line matched raw below also adds each raw statement that touches it.

    A /* */ comment may span the hunk's lines. A quoted string or identifier ends on its own line. MySQL reads a
    backslash in a quote as an escape and this pass does not, so a line whose quoted span holds one is also
    matched raw, and so is each line of a comment that opens on that line. So is every line of the hunk when one line
    holds /*! or /*+, because a -- or a quote in their body, which stays code, can reach past their */.
    """
    text = "\n".join(lines)
    breaks = [i for i, c in enumerate(text) if c == "\n"]
    raw = set(range(len(lines))) if any("/*!" in line or "/*+" in line for line in lines) else set()

    def blank(m):
        s, first = m.group(), bisect.bisect(breaks, m.start())
        if s[0] in "'\"`[":
            if s[0] in "'\"" and "\\" in s:
                raw.add(first)
            # An identifier keeps its name, so a rule can read a quoted column, and the q_ prefix keeps a keyword in
            # it, such as "where", from reading as one.
            return "''" if s[0] == "'" else '"q_' + re.sub(r"\W", "_", s[1:-1]) + '"'
        if s.startswith("/*") and not s.endswith("*/"):
            return s
        if first in raw:
            raw.update(range(first, first + s.count("\n") + 1))
        return " " + "\n" * s.count("\n")
    code = SQL_NOISE.sub(blank, text)
    return [(i, t) for i, _, t in _statements(code)] + [
        (i, t) for i, last, t in _statements(text) if raw.intersection(range(i, last + 1))]


STATEMENT_END = re.compile(r";|^[ \t]*go[ \t\r]*$", re.M | re.I)


def _statements(text):
    """Each statement of a hunk's text, ended by a `;` or by a line of T-SQL's `GO`, with the indexes of its first and
    last lines."""
    breaks = [i for i, c in enumerate(text) if c == "\n"]
    out = []
    seps = list(STATEMENT_END.finditer(text))
    starts = [0] + [m.end() for m in seps]
    ends = [m.start() for m in seps] + [len(text)]
    for start, end in zip(starts, ends):
        body = text[start:end]
        lead = len(body) - len(body.lstrip())
        if lead < len(body):
            out.append((bisect.bisect(breaks, start + lead), bisect.bisect(breaks, end - 1), body))
    return out


def _as_is(lines):
    return list(enumerate(lines))


def _names(f):
    return [f["path"]] + ([f["oldPath"]] if f.get("oldPath") else [])


def _kind(path, cfg):
    """The file kind of a path, as route.py's classify gives it."""
    return next((kind for kind, patterns in cfg["_kinds"] if any(p.search(path) for p in patterns)), "source")


def _fire(rule, files, added_hunks, code=_as_is):
    """Return the paths that fire a rule, its evidence (up to five paths, or up to three added lines), and the
    errors of the files whose added lines could not be read. One such file does not hide another file's hit.
    `code` maps one hunk's added lines to the texts that the patterns see, each with the index of the line it
    starts on. A line fires when any text that starts on it matches."""
    fold = str.lower if rule.get("ignoreCase") else str
    globs = [fold(g) for g in rule["paths"]]

    def hit(f):
        return next((p for p in _names(f) if any(glob_match(g, fold(p)) for g in globs)), None)
    touched = [(f, hit(f)) for f in files]
    touched = [(f, p) for f, p in touched if p]
    if not rule["addedLinePatterns"]:
        paths = [p for _, p in touched]
        return paths, paths[:5], []
    patterns = [line_pattern(p) for p in rule["addedLinePatterns"]]
    paths, lines, errors = [], [], []
    for f, p in touched:
        if f.get("oldPath") and not any(glob_match(g, fold(f["oldPath"])) for g in globs):
            # A file moved in from outside the rule's paths brings every line in, not only its edits.
            f = {k: v for k, v in f.items() if k != "oldPath"}
        try:
            found = [hunk[i] for hunk in added_hunks(f)
                     for i in sorted({i for i, t in code(hunk) if any(rx.search(t) for rx in patterns)})]
        except RiskError as e:
            errors.append(str(e))
            continue
        if found:
            paths.append(p)
            lines += found
    return paths, lines[:3], errors


def verdict(files, signals, added_hunks, cfg, rules_dir, repo, status, failure, off=(), tiers=None):
    """Apply the ceiling and the repo rules.

    `signals` maps each risk signal that fired to its paths. `added_hunks(file)` returns the file's added lines, one
    list for each hunk, or raises RiskError. `repo` is the result of load_repo_rules, or None. `failure`
    says why the repo rules could not be read, when they could not. `off` names the built-in entries that
    the repo turned off, and `tiers` maps a built-in entry to the tier that the repo gave it.
    """
    tiers = tiers or {}
    reasons, failures = [], [failure] if failure else []
    for name, sig in cfg["riskSignals"].items():
        if name in signals and name not in off:
            reasons.append({"id": name, "tier": tiers.get(name, sig["tier"]), "source": "ceiling", "reason": sig["description"],
                            "paths": list(signals[name]), "evidence": list(signals[name])[:5]})

    own = [f"{rules_dir}/{name}" for name in cfg["risk"]["ruleFiles"]]
    rules = [({**r, "tier": tiers.get(r["id"], r["tier"])}, "ceiling") for r in cfg["risk"]["ceiling"]
             if r["id"] not in off]
    rules.append(({"id": "risk-rules", "tier": cfg["risk"]["ruleFilesTier"], "reason": cfg["risk"]["ruleFilesReason"], "paths": own,
                   "addedLinePatterns": []}, "ceiling"))
    rules += [(r, "repo") for r in (repo["rules"] if repo else [])]
    for rule, source in rules:
        code = sql_code if source == "ceiling" and rule["id"] in SQL_RULES else _as_is
        paths, evidence, errors = _fire(rule, files, added_hunks, code)
        failures += [f"rule {rule['id']}: {e}" for e in dict.fromkeys(errors)]
        if evidence:
            reasons.append({"id": rule["id"], "tier": rule["tier"], "source": source, "reason": rule["reason"], "paths": paths,
                            "evidence": evidence})

    size = repo["size"] if repo else DEFAULT_SIZE
    tests = repo["testPaths"] if repo else []
    if size["basis"] == "excl_generated":
        # A lockfile or a generated file is not read line by line, so it does not make a change harder to review.
        # A file moved into an excluded folder counts, because its old name was read as source.
        skip = cfg["risk"]["sizeExcludeKinds"]
        counted = [f for f in files
                   if f["kind"] not in skip or (f.get("oldPath") and _kind(f["oldPath"], cfg) not in skip)]
        n_files = len(counted)
    else:
        counted = files if size["basis"] == "total" else [
            f for f in files if not any(glob_match(g, f["path"]) for g in tests)]
        n_files = len(files)
    n = sum(f["additions"] + f["deletions"] for f in counted)
    evidence = []
    if n > size["maxLines"]:
        evidence.append(f"{n} changed lines ({size['basis']}) exceed {size['maxLines']}")
    if n_files > size["maxFiles"]:
        evidence.append(f"{n_files} changed files exceed {size['maxFiles']}")
    if evidence:
        # A rule file can leave either limit at gadfly's default, so the reason names where both are set.
        reasons.append({"id": "size", "tier": tiers.get("size", cfg["risk"]["sizeTier"]), "source": "repo" if repo else "ceiling",
                        "reason": f"The change is larger than the size limit, which {rules_dir}/risk-rules.yml can set",
                        "paths": [], "evidence": evidence})

    tier = TIERS[max((TIERS.index(r["tier"]) for r in reasons), default=0)]
    if failures and tier != "high":
        tier = "unknown"
    return {"tier": tier, "reasons": reasons, "failures": failures}


# ── the loupe field ───────────────────────────────────────────────────────────
# loupe takes at most 10 reasons of one line and 200 characters each, refuses raw HTML, and refuses a reason
# that holds what looks like a finding id. Paths and errors come from the change under review, and the published
# review shows the reasons as Markdown, so a crafted file name MUST NOT become a link or a tag.

LOUPE_MAX_REASONS, LOUPE_MAX_CHARS = 10, 200
FINDING_ID = re.compile(r"f-[0-9]{3,}")
MARKDOWN = set("\\`*_[]<>|~&#")


def _flat(text):
    return " ".join(str(text).split())


def _md(text):
    """Backslash-escape the characters that make Markdown, which loupe and GitHub read as plain text."""
    return "".join("\\" + c if c in MARKDOWN else c for c in _flat(text))


def _code(text):
    """A code span that holds the text whole: its fence is longer than any run of backticks inside."""
    text = _flat(text)
    fence = "`" * (max((len(run) for run in re.findall(r"`+", text)), default=0) + 1)
    pad = " " if text.startswith("`") or text.endswith("`") else ""
    return f"{fence}{pad}{text}{pad}{fence}"


def _code_fit(text):
    """A code span that fits loupe's limit, its text cut inside the span. GFM links a bare www. or https:// in
    plain text, which no escape stops, so a failure, which can name a file of the change, goes in a span whole."""
    text = _flat(text)
    if FINDING_ID.search(text):
        return None
    if len(_code(text)) <= LOUPE_MAX_CHARS:
        return _code(text)
    n = len(text)
    while n > 0:
        line = _code(text[:n] + "...")
        if len(line) <= LOUPE_MAX_CHARS:
            return line
        n -= len(line) - LOUPE_MAX_CHARS
    return None


def _fit(candidates):
    """The first candidate that fits loupe's limits. The last one is cut to fit, outside any code span."""
    for line in candidates:
        if len(line) <= LOUPE_MAX_CHARS and not FINDING_ID.search(line):
            return line
    last = candidates[-1]
    if FINDING_ID.search(last):
        return None
    return last[:LOUPE_MAX_CHARS - 3] + "..."


def loupe_risk(v):
    """The `risk` object for `loupe summary`: the tier, and one short line per rule that fired or failure. The
    highest tier leads, so that loupe's limit cuts a lower one."""
    reasons = []
    for r in sorted(v["reasons"], key=lambda r: -TIERS.index(r["tier"])):
        head = f"{_md(r['id'])}: {_md(_flat(r['reason']).rstrip('.'))}"
        if r["paths"]:
            where = _code(r["paths"][0]) + (f" and {len(r['paths']) - 1} more" if len(r["paths"]) > 1 else "")
        else:
            where = _md(r["evidence"][0]) if r["evidence"] else ""
        rid = _md(r["id"])
        full, short = ([f"{head} ({where})"], [f"{rid} ({where})"]) if where else ([], [])
        # A reason without paths has only its evidence to show what fired, such as the size rule's count.
        line = _fit(full + (short + [head] if not r["paths"] else [head] + short) + [rid])
        if line:
            reasons.append(line)
    if v["tier"] == "unknown":
        # The failures say why the verdict is unknown, so loupe's limit MUST NOT cut them for a medium rule.
        rules, failed = v["rules"], []
        for f in v["failures"]:
            line = _code_fit(f"risk rules {rules['status']}: {f}" if f == rules["error"] else f)
            if line:
                failed.append(line)
        reasons = failed + reasons
    return {"tier": v["tier"], "reasons": reasons[:LOUPE_MAX_REASONS]}
