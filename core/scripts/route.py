#!/usr/bin/env python3
"""Report the review depth and lenses that the fixed routing rules give a change.

The script has two layers. The facts layer reads a diff and classifies each changed
file: its kind, its system, the risk signals its path shows, and the lenses its path
selects. The rules layer turns those facts into a depth (quick, standard, or deep) and
a lens list. The model that runs the review MAY raise the result. It MUST NOT lower it.

Usage, each with one or more --lenses <dir>, the lens folders in effect:
  route.py --base <ref> [--line] [-- <pathspec>...]
                                        changes on HEAD since its merge-base with <ref>
  route.py --working-tree [--line] [-- <pathspec>...]
                                        staged, unstaged, and untracked changes
  route.py --staged [--line] [-- <pathspec>...]
                                        staged changes only
  route.py --numstat <file|-> [--rev <ref>] [--base-rev <ref>] [--line]
                                        "additions<TAB>deletions<TAB>path" lines, such as a PR's
                                        file list; workspace manifests come from <ref> (HEAD),
                                        and the risk rules from the --base-rev commit
  route.py --facts <file.json> [--line] labeled facts, for tests

The output is JSON. With --line it is the one line that Coverage records. The JSON's `risk`
holds the risk verdict that risk.py decides. Its repo rules come from the base, never from the
change: the --base ref, HEAD for --staged and --working-tree, or --base-rev for --numstat.
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
# A plugin folder is read-only to the review, so importing risk MUST NOT leave a __pycache__ in it.
sys.dont_write_bytecode = True
sys.path.insert(0, str(HERE))
import risk  # noqa: E402
ROOT = HERE.parent.parent
CONFIG_PATH = HERE / "routing.json"
DEPTHS = ("quick", "standard", "deep")
FM_RE = re.compile(r"\A---\n(.*?)\n---\n", re.S)


class RouteError(Exception):
    pass


# ── config and lenses ─────────────────────────────────────────────────────────

def compile_all(patterns, where):
    out = []
    for p in patterns:
        try:
            out.append(re.compile(p))
        except re.error as e:
            raise RouteError(f"bad regex {p!r} in {where}: {e}") from e
    return out


def load_config(path=CONFIG_PATH):
    cfg = json.loads(Path(path).read_text(encoding="utf-8"))
    kinds = cfg["fileKinds"]
    cfg["_kinds"] = [(k, compile_all(kinds[k], f"{path} fileKinds.{k}")) for k in kinds["order"]]
    cfg["_risk"] = {name: compile_all(sig["paths"], f"{path} riskSignals.{name}")
                    for name, sig in cfg["riskSignals"].items()}
    try:
        # A ceiling rule MAY match its paths in any case, so that a file named x.sQl cannot pass it.
        cfg["risk"]["ceiling"] = [{**risk.check_rule(r, f"{path} risk.ceiling", risk.RULE_TIERS),
                                   "ignoreCase": r.get("ignore_case") is True}
                                  for r in cfg["risk"]["ceiling"]]
    except risk.RiskError as e:
        raise RouteError(f"{path}: {e}") from e
    tiers = {f"riskSignals.{name}": sig.get("tier") for name, sig in cfg["riskSignals"].items()}
    tiers.update({f"risk.{key}": cfg["risk"].get(key) for key in ("ruleFilesTier", "sizeTier")})
    for where, tier in tiers.items():
        if tier not in risk.RULE_TIERS:
            raise RouteError(f"{path}: {where} must have tier medium or high, got {tier!r}")
    unknown = [k for k in cfg["risk"]["sizeExcludeKinds"] if k not in kinds["order"]]
    if unknown:
        raise RouteError(f"{path}: risk.sizeExcludeKinds names {', '.join(unknown)}, which is not a file kind")
    return cfg


def unquote(s):
    s = s.strip()
    if len(s) >= 2 and s[0] == s[-1] and s[0] in ("'", '"'):
        return s[1:-1]
    return s


def read_frontmatter(text):
    """Parse the frontmatter subset that lens files use: scalars and lists."""
    m = FM_RE.match(text)
    if not m:
        return None
    out, key = {}, None
    for line in m.group(1).split("\n"):
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        item = re.match(r"^[ \t]+-\s+(.*)$", line)
        if item and key is not None and isinstance(out.get(key), list):
            out[key].append(unquote(item.group(1)))
            continue
        kv = re.match(r"^([A-Za-z][A-Za-z0-9_-]*):\s*(.*)$", line)
        if not kv:
            continue
        key, val = kv.group(1), kv.group(2).strip()
        if val == "":
            out[key] = []
        elif val.startswith("[") and "]" in val:
            # Match check_package.py, which drops what follows the closing bracket.
            out[key] = [unquote(x) for x in val[1:val.rfind("]")].split(",") if x.strip()]
        elif val.lower() in ("true", "false"):
            out[key] = val.lower() == "true"
        else:
            out[key] = unquote(val)
    # An empty value with no items is unset, as check_package.py reads it.
    return {k: (None if v == [] else v) for k, v in out.items()}


def list_field(fm, key, md):
    val = fm.get(key)
    if val is None:
        return []
    if not isinstance(val, list):
        raise RouteError(f"{key} must be a list in {md}, got {val!r}")
    return val


def load_lenses(dirs):
    lenses = []
    for d in dirs:
        d = Path(d)
        if not d.is_dir():
            continue
        for md in sorted(d.glob("*.md")):
            fm = read_frontmatter(md.read_text(encoding="utf-8"))
            if fm is None:
                raise RouteError(f"no frontmatter in {md}")
            depth = fm.get("min-depth")
            if depth is not None and depth not in DEPTHS:
                raise RouteError(f"min-depth {depth!r} not in {DEPTHS} in {md}")
            lenses.append({
                "id": md.stem,
                "name": fm.get("name", md.stem),
                "required": fm.get("required") is True,
                "path_patterns": compile_all(list_field(fm, "path-patterns", md), str(md)),
                "risk_signals": list_field(fm, "risk-signals", md),
                "min_depth": depth,
                "source": str(md),
            })
    return lenses


# ── facts ─────────────────────────────────────────────────────────────────────

def classify(path, cfg):
    for kind, patterns in cfg["_kinds"]:
        if any(p.search(path) for p in patterns):
            return kind
    return "source"


def paths_of(f):
    """The paths a file shows: its path, and its old path when it was renamed."""
    return [f["path"]] + ([f["oldPath"]] if f.get("oldPath") else [])


def detect_signals(files, cfg):
    """Map each risk signal whose path pattern matches to the paths it matched."""
    found = {}
    for f in files:
        for name, patterns in cfg["_risk"].items():
            hit = next((p for p in paths_of(f) if any(rx.search(p) for rx in patterns)), None)
            if hit:
                found.setdefault(name, []).append(hit)
    return found


class Tree:
    """Read files from the reviewed revision: a commit, the index (":"), or the disk (None)."""

    def __init__(self, repo, rev):
        self.repo, self.rev = repo, rev

    def read(self, path):
        if self.rev is None:
            f = self.repo / path
            return f.read_text(encoding="utf-8") if f.is_file() else None
        spec = f":{path}" if self.rev == ":" else f"{self.rev}:{path}"
        proc = subprocess.run(["git", "show", spec], cwd=self.repo, capture_output=True, text=True)
        return proc.stdout if proc.returncode == 0 else None

    def paths(self):
        if self.rev is None:
            out = git_out(self.repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
        elif self.rev == ":":
            out = git_out(self.repo, "ls-files", "-z")
        else:
            out = git_out(self.repo, "ls-tree", "-r", "-z", "--name-only", self.rev)
        return [p for p in out.split("\0") if p]


def workspace_patterns(tree):
    """Return (glob, manifest) pairs from package.json, pnpm-workspace.yaml, and go.work."""
    pats = []
    text = tree.read("package.json")
    if text is not None:
        try:
            data = json.loads(text)
        except json.JSONDecodeError as e:
            raise RouteError(f"cannot parse package.json: {e}") from e
        ws = data.get("workspaces") if isinstance(data, dict) else None
        if isinstance(ws, dict):
            ws = ws.get("packages")
        if isinstance(ws, list):
            pats += [(w, "package.json") for w in ws if isinstance(w, str)]
    text = tree.read("pnpm-workspace.yaml")
    if text is not None:
        in_packages = False
        for line in text.splitlines():
            line = re.sub(r"(^|\s)#.*$", "", line)
            if re.match(r"^packages:\s*$", line):
                in_packages = True
                continue
            if in_packages:
                # YAML allows block items at the key's own indent, so column 0 counts.
                m = re.match(r"^\s*-\s+(.+?)\s*$", line)
                if m:
                    pats.append((unquote(m.group(1)), "package.json"))
                elif line.strip() and not line.startswith((" ", "\t")):
                    in_packages = False
    text = tree.read("go.work")
    if text is not None:
        for block in re.findall(r"^use\s*\((.*?)\)", text, re.M | re.S):
            items = (x.split("//", 1)[0].strip() for x in block.splitlines())
            pats += [(x, "go.mod") for x in items if x]
        pats += [(x, "go.mod") for x in re.findall(r"^use\s+([^\s(]+)", text, re.M)]
    out = []
    for glob, manifest in pats:
        if glob.startswith("!"):
            continue
        glob = glob.strip().removeprefix("./").rstrip("/")
        if glob and glob != ".":
            out.append((glob, manifest))
    return out


# The reviewed repository supplies the globs and the folders, so a glob is matched by a state set,
# not a backtracking regex: the cost stays at glob length times folder length.
MAX_GLOB_LENGTH = 200

_ANY, _NOT_SLASH = object(), object()


class GlobMatcher:
    def __init__(self, glob):
        self.edges, self.eps = [], []
        self.start = cur = self._state()
        i, n = 0, len(glob)
        while i < n:
            if glob.startswith("**/", i):
                # Zero or more whole folders, each followed by a slash.
                a, b = self._state(), self._state()
                self.eps[cur].append(a)
                self.edges[a].append((_NOT_SLASH, b))
                self.edges[b] += [(_NOT_SLASH, b), ("/", a)]
                cur, i = a, i + 3
            elif glob.startswith("/**", i) and i + 3 == n:
                # Zero or more whole folders, each after a slash.
                a, b, c = self._state(), self._state(), self._state()
                self.eps[cur].append(a)
                self.edges[a].append(("/", b))
                self.edges[b].append((_NOT_SLASH, c))
                self.edges[c].append((_NOT_SLASH, c))
                self.eps[c].append(a)
                cur, i = a, i + 3
            elif glob.startswith("**", i):
                cur, i = self._loop(cur, _ANY), i + 2
            elif glob[i] == "*":
                cur, i = self._loop(cur, _NOT_SLASH), i + 1
            elif glob[i] == "?":
                cur, i = self._step(cur, _NOT_SLASH), i + 1
            elif glob[i] == "[" and "]" in glob[i + 2:]:
                j = glob.index("]", i + 2)
                body = glob[i + 1:j]
                if body.startswith("!"):
                    body = "^" + body[1:]
                try:
                    cls = re.compile("[" + body.replace("\\", "\\\\") + "]")
                except re.error as e:
                    raise RouteError(f"bad workspace glob {glob!r}: {e}") from e
                cur, i = self._step(cur, cls), j + 1
            else:
                cur, i = self._step(cur, glob[i]), i + 1
        self.accept = cur

    def _state(self):
        self.edges.append([])
        self.eps.append([])
        return len(self.edges) - 1

    def _step(self, cur, test):
        nxt = self._state()
        self.edges[cur].append((test, nxt))
        return nxt

    def _loop(self, cur, test):
        nxt = self._state()
        self.eps[cur].append(nxt)
        self.edges[nxt].append((test, nxt))
        return nxt

    def _close(self, states):
        # One shared visited set, so each state is expanded once per character.
        seen, todo = set(states), list(states)
        while todo:
            for nxt in self.eps[todo.pop()]:
                if nxt not in seen:
                    seen.add(nxt)
                    todo.append(nxt)
        return seen

    def match(self, path):
        """Return whether the glob matches the whole path."""
        live = self._close([self.start])
        for ch in path:
            hits = []
            for st in live:
                for test, to in self.edges[st]:
                    if test is _ANY:
                        # `**` stops at a newline, like a regex `.*` without re.S.
                        ok = ch != "\n"
                    elif test is _NOT_SLASH:
                        ok = ch != "/"
                    elif isinstance(test, str):
                        ok = ch == test
                    else:
                        # A class never matches the folder separator, negated or not.
                        ok = ch != "/" and test.match(ch) is not None
                    if ok:
                        hits.append(to)
            if not hits:
                return False
            live = self._close(hits)
        return self.accept in live


def glob_matcher(glob):
    """Turn a workspace glob into a GlobMatcher.

    `**` spans zero or more folders. `*`, `?`, and `[...]` stay inside one folder.
    """
    if len(glob) > MAX_GLOB_LENGTH:
        raise RouteError(f"workspace glob {glob!r} is longer than {MAX_GLOB_LENGTH} characters")
    return GlobMatcher(glob)


def workspace_roots(*trees):
    """Return the folders that hold a workspace manifest and match a workspace glob.

    Pass the tree before and after the change, so that a deleted package keeps its system.
    """
    roots = set()
    for tree in trees:
        pats = workspace_patterns(tree) if tree else []
        if not pats:
            continue
        matchers = [(glob_matcher(g), m) for g, m in pats]
        for path in tree.paths():
            folder, _, name = path.rpartition("/")
            if folder and any(name == m and glob.match(folder) for glob, m in matchers):
                roots.add(folder)
    return sorted(roots)


def system_for(path, roots):
    """Return the nearest workspace that holds path, else its top-level folder, else `repository`."""
    best = None
    for root in roots:
        if path.startswith(root + "/") and (best is None or len(root) > len(best)):
            best = root
    if best:
        return best
    parts = path.split("/")
    return parts[0] if len(parts) > 1 else "repository"


def git_out(repo, *args, env=None):
    proc = subprocess.run(["git", *args], cwd=repo, capture_output=True, text=True, env=env)
    if proc.returncode != 0:
        raise RouteError(f"git {' '.join(args)} failed: {proc.stderr.strip()}")
    return proc.stdout


def parse_numstat(out):
    """Parse `git diff --numstat -z -M` into (path, additions, deletions, old path) tuples.

    A rename counts only its edits, and keeps its old path for signal and lens matching.

    Binary files count zero lines.
    """
    entries = []
    tokens = out.split("\0")
    i = 0
    while i < len(tokens):
        rec = tokens[i]
        i += 1
        if not rec:
            continue
        add, dele, path = rec.split("\t", 2)
        old = None
        if path == "":
            old, path = tokens[i], tokens[i + 1]
            i += 2
        entries.append((path, 0 if add == "-" else int(add), 0 if dele == "-" else int(dele), old))
    return entries


def working_tree_numstat(repo, cwd, spec):
    """Diff HEAD, or the empty tree before the first commit, against the disk, untracked files included,
    through a throwaway index.

    A plain `git diff HEAD` never pairs a deleted file with an untracked one, so a move
    made without `git mv` would count both sides. The real index stays as it was. Hooks
    do not run, and new or fetched blobs go to a throwaway object folder, so the
    repository is not written. A clean filter, such as Git LFS, still runs, as it does
    for `git diff`. Git runs from cwd, so it reads each pathspec as the caller wrote it.
    """
    before = diff_start(repo)
    index = repo / git_out(repo, "rev-parse", "--git-path", "index").strip()
    objects = repo / git_out(repo, "rev-parse", "--git-path", "objects").strip()
    no_hooks = ["-c", "core.hooksPath=" + os.devnull]
    alternates = [str(objects.resolve())]
    if os.environ.get("GIT_ALTERNATE_OBJECT_DIRECTORIES"):
        alternates.append(os.environ["GIT_ALTERNATE_OBJECT_DIRECTORIES"])
    with tempfile.TemporaryDirectory(prefix="route-") as tmp:
        tmp_index, tmp_objects = Path(tmp) / "index", Path(tmp) / "objects"
        tmp_objects.mkdir()
        if index.is_file():
            shutil.copyfile(index, tmp_index)
        objects_env = {**os.environ, "GIT_OBJECT_DIRECTORY": str(tmp_objects),
                       "GIT_ALTERNATE_OBJECT_DIRECTORIES": os.pathsep.join(alternates)}
        env = {**objects_env, "GIT_INDEX_FILE": str(tmp_index)}
        git_out(cwd, *no_hooks, "add", "-A", *spec, env=env)
        entries = parse_numstat(git_out(cwd, *no_hooks, "diff", "--no-relative", "--cached", "--numstat", "-z", "-M",
                                        before, *spec, env=env))
        # `git add` records a submodule only when its commit moves, so a submodule with
        # edits and no new commit comes from the ordinary diff, against the real index.
        seen = {p for p, *_ in entries}
        plain = parse_numstat(git_out(cwd, *no_hooks, "diff", "--no-relative", "--numstat", "-z", before, *spec,
                                      env=objects_env))
    entries += [e for e in plain if e[0] not in seen and (repo / e[0]).is_dir()]
    # A folder symlink or a nested repository is one entry, not lines of source.
    return [(p, 0, 0, old) if (repo / p).is_symlink() or (repo / p).is_dir() else (p, a, d, old)
            for p, a, d, old in entries]


def parse_tsv(text):
    """Parse "additions<TAB>deletions<TAB>path" lines. A non-number counts zero."""
    entries = []
    for n, line in enumerate(text.splitlines(), 1):
        if not line.strip():
            continue
        parts = line.split("\t", 2)
        if len(parts) != 3:
            raise RouteError(f"numstat line {n} is not additions<TAB>deletions<TAB>path: {line!r}")
        a, d, path = parts
        entries.append((path, int(a) if a.isdigit() else 0, int(d) if d.isdigit() else 0, None))
    return entries


def build_facts(trees, entries, cfg):
    failures = []
    try:
        roots = workspace_roots(*trees)
    except RouteError as e:
        # A manifest feeds only the systems, so a broken one MUST NOT discard the diff's paths.
        roots, failures = [], [f"workspace systems unknown: {e}"]
    files = []
    for p, a, d, old in sorted(entries, key=lambda e: e[0]):
        f = {"path": p, "additions": a, "deletions": d,
             "kind": classify(p, cfg), "system": system_for(p, roots)}
        if old:
            f["oldPath"] = old
        files.append(f)
    return {"files": files, "signals": [], "wideReach": "unknown", "failures": failures}


def facts_from_numstat(cwd, text, cfg, rev="HEAD"):
    """Facts from a file list. Workspace manifests come from `rev` in the repo at cwd, if any."""
    proc = subprocess.run(["git", "rev-parse", "--show-toplevel"], cwd=cwd,
                          capture_output=True, text=True)
    trees = []
    if proc.returncode == 0:
        repo = Path(proc.stdout.strip())
        git_out(repo, "rev-parse", "--verify", "--quiet", f"{rev}^{{commit}}")
        trees = [Tree(repo, rev)]
    return build_facts(trees, parse_tsv(text), cfg)


def facts_from_pr(cwd, text, cfg, rev, base_rev):
    """Facts for --numstat, and git's error when it could not diff the two commits.

    A PR's file list can be cut short and holds no old paths, so the diff `base_rev...rev` wins over it.
    """
    if not base_rev:
        return facts_from_numstat(cwd, text, cfg, rev), None
    try:
        return facts_from_git(cwd, "base", base_rev, cfg, head=rev), None
    except RouteError as e:
        error = str(e)
    try:
        return facts_from_numstat(cwd, text, cfg, rev), error
    except RouteError as e:
        # An unreadable head gives no workspace manifests either. The file list alone still routes the change.
        return build_facts([], parse_tsv(text), cfg), f"{error}; {e}"


def facts_from_git(cwd, mode, base, cfg, pathspec=(), head="HEAD"):
    """Facts from a git diff. A pathspec limits the change to the paths a scoped review reads."""
    repo = Path(git_out(cwd, "rev-parse", "--show-toplevel").strip())
    # --no-relative: a diff.relative setting would drop paths outside the caller's folder.
    diff = ["diff", "--no-relative", "--numstat", "-z", "-M"]
    # Git runs from cwd for each diff, so it reads a pathspec as the caller wrote it.
    spec = ["--", *pathspec] if pathspec else []
    if mode == "base":
        git_out(repo, "rev-parse", "--verify", "--quiet", f"{base}^{{commit}}")
        git_out(repo, "rev-parse", "--verify", "--quiet", f"{head}^{{commit}}")
        entries = parse_numstat(git_out(cwd, *diff, f"{base}...{head}", *spec))
        before = git_out(repo, "merge-base", base, head).strip()
        trees = [Tree(repo, before), Tree(repo, head)]
    elif mode == "staged":
        entries = parse_numstat(git_out(cwd, *diff, "--cached", *spec))
        trees = [Tree(repo, "HEAD"), Tree(repo, ":")]
    elif mode == "working-tree":
        entries = working_tree_numstat(repo, cwd, spec)
        trees = [Tree(repo, "HEAD"), Tree(repo, None)]
    else:
        raise RouteError(f"unknown mode {mode!r}")
    return build_facts(trees, entries, cfg)


# ── rules ─────────────────────────────────────────────────────────────────────

def at_least(depth, floor):
    return depth if DEPTHS.index(depth) >= DEPTHS.index(floor) else floor


def wide_reach_value(raw):
    if isinstance(raw, dict):
        raw = raw.get("value")
    if raw is True or raw is False:
        return raw
    return "unknown"


def route(facts, lenses, cfg, added_lenses=()):
    """Apply the fixed rules. `added_lenses` are lenses the model chose. They can only raise."""
    files = [dict(f) for f in facts["files"]]
    for f in files:
        f.setdefault("kind", classify(f["path"], cfg))
    excluded = set(cfg["meaningfulLines"]["excludeKinds"])
    meaningful = sum(f["additions"] + f["deletions"] for f in files if f["kind"] not in excluded)
    # Excluded kinds, such as a test folder beside src, do not add a system.
    counted = [f for f in files if f["kind"] not in excluded] or files
    systems = sorted({f["system"] for f in counted})

    signals = detect_signals(files, cfg)
    for name in facts.get("signals") or []:
        if name in cfg["riskSignals"]:
            signals.setdefault(name, [])
    wide = wide_reach_value(facts.get("wideReach"))

    selected = []
    for lens in lenses:
        reasons = []
        if lens["required"]:
            reasons.append("required")
        hit = next((p for f in files for p in paths_of(f)
                    if any(rx.search(p) for rx in lens["path_patterns"])), None)
        if hit:
            reasons.append(f"path {hit}")
        hit = [s for s in lens["risk_signals"] if s in signals]
        if hit:
            reasons.append("signal " + ", ".join(hit))
        if lens["id"] in added_lenses:
            reasons.append("model")
        if reasons:
            selected.append({"id": lens["id"], "name": lens["name"],
                             "min_depth": lens["min_depth"], "required": lens["required"],
                             "reasons": reasons})
    known = {lens["id"] for lens in lenses}
    for name in added_lenses:
        if name not in known:
            selected.append({"id": name, "name": name, "min_depth": None,
                             "required": False, "reasons": ["model"]})

    q, d = cfg["thresholds"]["quick"], cfg["thresholds"]["deep"]
    why = []
    if meaningful >= d["minMeaningfulLines"]:
        why.append(f"meaningful lines >= {d['minMeaningfulLines']}")
    if len(systems) >= d["minSystems"]:
        why.append(f"systems >= {d['minSystems']}")
    if d["riskSignalWithWideReach"] and signals and wide is True:
        why.append("risk signal with wide reach")
    if why:
        depth = "deep"
    else:
        extra = [lens["id"] for lens in selected if not lens["required"]]
        if (meaningful <= q["maxMeaningfulLines"] and len(systems) <= q["maxSystems"]
                and not signals and not (q["onlyRequiredLenses"] and extra)):
            depth = "quick"
        else:
            depth = cfg["thresholds"]["otherwise"]
    for name in signals:
        floor = cfg["riskSignals"][name]["minDepth"]
        if DEPTHS.index(floor) > DEPTHS.index(depth):
            why.append(f"signal {name} needs {floor}")
        depth = at_least(depth, floor)
    for lens in selected:
        if lens["min_depth"]:
            if DEPTHS.index(lens["min_depth"]) > DEPTHS.index(depth):
                why.append(f"lens {lens['id']} needs {lens['min_depth']}")
            depth = at_least(depth, lens["min_depth"])

    return {
        "depth": depth,
        "reasons": why,
        "lenses": selected,
        "signals": signals,
        "meaningfulLines": meaningful,
        "systems": systems,
        "wideReach": wide,
        "files": files,
        "failures": list(facts.get("failures", [])),
    }


# ── risk ──────────────────────────────────────────────────────────────────────

class RiskSource:
    """Where the risk verdict reads from: the commit that holds the repo rules, and the diff."""

    def __init__(self, repo=None, rules_rev=None, diff=(), untracked=False, missing=None):
        self.repo, self.rules_rev, self.diff = repo, rules_rev, list(diff)
        # missing: nothing can be read, the rules included. diff_error: git cannot read the change that the commits
        # name, so only a file list describes it.
        self.untracked, self.missing, self.diff_error = untracked, missing, None

    @classmethod
    def for_git(cls, cwd, mode, base):
        repo = Path(git_out(cwd, "rev-parse", "--show-toplevel").strip())
        if mode == "base":
            return cls(repo, commit_of(repo, base), [f"{base}...HEAD"])
        if mode == "staged":
            return cls(repo, head_commit(repo), ["--cached"])
        return cls(repo, head_commit(repo), [diff_start(repo)], untracked=True)

    @classmethod
    def for_numstat(cls, cwd, rev, base_rev):
        proc = subprocess.run(["git", "rev-parse", "--show-toplevel"], cwd=cwd, capture_output=True, text=True)
        if proc.returncode != 0:
            return cls(missing="not in a git repository")
        if not base_rev:
            return cls(missing="no --base-rev")
        repo = Path(proc.stdout.strip())
        try:
            return cls(repo, commit_of(repo, base_rev), [f"{base_rev}...{rev}"])
        except RouteError as e:
            return cls(missing=str(e))

    def read(self, path):
        """The file at the rules commit as text, or None when the commit has no such file."""
        if self.rules_rev is None:
            # HEAD has no commit yet, so no rules were ever committed. The ceiling alone decides.
            return None
        # ls-tree prints nothing for a missing path but fails for an unreadable tree, so the two stay apart.
        entry = subprocess.run(["git", "ls-tree", "-z", "--full-tree", self.rules_rev, "--", path], cwd=self.repo,
                               capture_output=True, text=True)
        if entry.returncode != 0:
            raise risk.RiskError(f"cannot read {path}: {entry.stderr.strip()}")
        if not entry.stdout:
            return None
        kind = entry.stdout.split(" ", 2)[1]
        if kind != "blob":
            raise risk.RiskError(f"{path} is a {kind}, not a file")
        proc = subprocess.run(["git", "cat-file", "blob", f"{self.rules_rev}:{path}"], cwd=self.repo,
                              capture_output=True)
        if proc.returncode != 0:
            raise risk.RiskError(f"cannot read {path}: {proc.stderr.decode(errors='replace').strip()}")
        try:
            return proc.stdout.decode("utf-8")
        except UnicodeDecodeError as e:
            raise risk.RiskError(f"{path} is not UTF-8: {e}") from e

    def added_hunks(self, f):
        """The lines that the change adds to a file, one list for each hunk, a rename counted by its edits alone."""
        if self.missing or self.diff_error:
            raise risk.RiskError(f"cannot read the added lines: {self.missing or self.diff_error}")
        disk = self.repo / f["path"]
        if self.untracked and disk.is_file() and not disk.is_symlink() and not git_out(
                self.repo, "ls-files", "-z", "--", f":(literal){f['path']}"):
            return self._untracked_lines(f, disk)
        return self._diff_lines(*self.diff, "--", *(f":(literal){p}" for p in paths_of(f)))

    def _diff_lines(self, *args, ok=(0,)):
        proc = subprocess.run(["git", "-c", "core.hooksPath=" + os.devnull, "diff", "--no-relative", "--no-color",
                               "--no-ext-diff", "--no-textconv", "-U0", "-M", *args], cwd=self.repo, capture_output=True)
        if proc.returncode not in ok:
            raise risk.RiskError(f"git diff failed: {proc.stderr.decode(errors='replace').strip()}")
        hunks, in_hunk = [], False
        for line in proc.stdout.decode("utf-8", errors="replace").split("\n"):
            if line.startswith("diff --git "):
                in_hunk = False
            elif line.startswith("@@"):
                in_hunk = True
                hunks.append([])
            elif in_hunk and line.startswith("+"):
                hunks[-1].append(line[1:])
            elif not in_hunk and line.startswith("Binary files "):
                # A file that git reads as binary, such as UTF-16 text, shows no lines, so a rule cannot clear it.
                raise risk.RiskError("a binary diff shows no added lines")
        return hunks

    def _untracked_lines(self, f, disk):
        """An untracked file adds every line, unless it is the new name of a moved file: then only its edits."""
        data = disk.read_bytes()
        if b"\0" in data:
            raise risk.RiskError(f"{f['path']} is binary, so it shows no added lines")
        if not f.get("oldPath"):
            return [data.decode("utf-8", errors="replace").splitlines()]
        old = subprocess.run(["git", "cat-file", "blob", f"HEAD:{f['oldPath']}"], cwd=self.repo, capture_output=True)
        if old.returncode != 0:
            raise risk.RiskError(f"cannot read {f['oldPath']} at HEAD: {old.stderr.decode(errors='replace').strip()}")
        with tempfile.NamedTemporaryFile(prefix="route-") as before:
            before.write(old.stdout)
            before.flush()
            # --no-index exits 1 when the two files differ.
            return self._diff_lines("--no-index", "--", before.name, str(disk), ok=(0, 1))


def commit_of(repo, ref):
    return git_out(repo, "rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}").strip()


def diff_start(repo):
    """What a diff of the working tree starts from: HEAD, or the empty tree while HEAD has no commit yet."""
    if head_commit(repo) is not None:
        return "HEAD"
    return git_out(repo, "hash-object", "-t", "tree", os.devnull).strip()


def head_commit(repo):
    """HEAD's commit, or None when HEAD is unborn: its branch has no commit yet."""
    proc = subprocess.run(["git", "rev-parse", "--verify", "--quiet", "HEAD^{commit}"], cwd=repo,
                          capture_output=True, text=True)
    if proc.returncode == 0:
        return proc.stdout.strip()
    branch = git_out(repo, "symbolic-ref", "--quiet", "HEAD").strip()
    if subprocess.run(["git", "show-ref", "--verify", "--quiet", branch], cwd=repo).returncode == 1:
        return None
    raise RouteError(f"HEAD names {branch}, which does not resolve to a commit")


def check_rules_dir(value):
    """Return the rules folder as a clean relative path, or None when it could leave the repository."""
    value = value.strip()
    if value.startswith(("/", "~")):
        return None
    value = value.rstrip("/")
    if not value or "\\" in value or any(part in ("", ".", "..") for part in value.split("/")):
        return None
    return value


def assess_risk(source, result, cfg, rules_dir):
    rules = {"status": "none", "dir": rules_dir, "rev": source.rules_rev, "error": None, "off": [], "tiers": {},
             "offError": None}
    repo_rules = None
    if source.missing:
        rules.update(status="not read", error=source.missing)
    else:
        rules_path, off_path = f"{rules_dir}/risk-rules.yml", f"{rules_dir}/risk-ceiling.yml"
        try:
            text = source.read(rules_path)
            if text is not None:
                rubric = source.read(f"{rules_dir}/risk.md")
                try:
                    repo_rules = risk.load_repo_rules(text, rubric)
                except risk.RiskError as e:
                    raise risk.RiskError(f"{rules_path}: {e}") from e
                rules["status"] = "found"
        except risk.RiskError as e:
            rules.update(status="failed", error=str(e))
        # The off-list fails apart from the rules, so a bad one hides neither the rules nor their commit. It
        # applies only beside rules that hold: a repo turns a built-in entry off for its own rules to replace.
        if rules["status"] != "failed":
            try:
                text = source.read(off_path)
                if text is not None:
                    try:
                        ceiling = risk.load_ceiling(text, cfg)
                        rules["off"], rules["tiers"] = ceiling["off"], ceiling["tiers"]
                    except risk.RiskError as e:
                        raise risk.RiskError(f"{off_path}: {e}") from e
            except risk.RiskError as e:
                # A file that fails keeps every built-in entry on: a failure can only hide more risk.
                rules["offError"] = str(e)
            if (rules["off"] or rules["tiers"] or rules["offError"]) and rules["status"] == "none":
                rules["status"] = "found"
    if source.diff_error:
        # A PR's live file list can belong to a newer head than the commits named, so it decides no risk.
        out = {"tier": "unknown", "reasons": [], "failures": [f"cannot read the change from git: {source.diff_error}"]}
    else:
        out = risk.verdict(result["files"], result["signals"], source.added_hunks, cfg, rules_dir, repo_rules,
                           rules["status"], rules["error"], rules["off"], rules["tiers"])
    if rules["offError"]:
        out["failures"].append(rules["offError"])
        if out["tier"] != "high":
            out["tier"] = "unknown"
    out["rules"] = rules
    out["judgementLines"] = repo_rules["judgementLines"] if repo_rules else []
    return out


def line_text(text):
    """Text from git or a rule file, made safe for the line: one line, and no backtick to end its code span."""
    return " ".join(str(text).split()).replace("`", "'")


def risk_part(verdict):
    """The two risk fields of the Coverage line."""
    tier, rules = verdict["tier"], verdict["rules"]
    ids = list(dict.fromkeys(line_text(r["id"]) for r in verdict["reasons"]))
    other = [f for f in verdict["failures"] if f not in (rules["error"], rules.get("offError"))]
    if tier in ("medium", "high"):
        tier += f" ({', '.join(ids)})"
    elif tier == "unknown" and (ids or other):
        # The model reads the line, and it can raise unknown only to high, so it needs the medium rules that fired.
        tier += f" ({'; '.join(([', '.join(ids)] if ids else []) + ([line_text('; '.join(other))] if other else []))})"
    if rules["status"] == "found":
        where = f"{line_text(rules['dir'])} at {rules['rev'][:7]}" + (f" (off: {', '.join(rules['off'])})" if rules["off"] else "")
        if rules["tiers"]:
            where += f" (tiers: {', '.join(f'{k}={v}' for k, v in rules['tiers'].items())})"
    elif rules["status"] == "none":
        where = "none"
    else:
        where = f"{rules['status']} ({line_text(rules['error'])})"
    if rules.get("offError"):
        where += f" (off failed: {line_text(rules['offError'])})"
    return f"risk={tier}; risk rules={where}"


def reason_kind(reason):
    """Shorten a lens reason to its kind: `path src/a.ts` becomes `path`. The JSON keeps the path."""
    return "path" if reason.startswith("path ") else reason


def format_line(result):
    """The one Coverage line. It stays short, so that the model copies it whole."""
    names = []
    for lens in sorted(result["lenses"], key=lambda x: not x["required"]):
        names.append(f"{lens['id']} ({', '.join(reason_kind(r) for r in lens['reasons'])})")
    lenses = ", ".join(names) or "none"
    n = len(result["systems"])
    systems = f"{n} system{'s' if n != 1 else ''}"
    wide = result["wideReach"]
    wide = "unknown" if wide == "unknown" else ("yes" if wide else "no")
    return (f"routing (report only): depth={result['depth']}; lenses={lenses}; "
            f"signals={', '.join(result['signals']) or 'none'}; "
            f"{result['meaningfulLines']} meaningful lines in {systems}; wide reach={wide}"
            + (f"; {risk_part(result['risk'])}" if "risk" in result else ""))


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    src = ap.add_mutually_exclusive_group(required=True)
    src.add_argument("--base", metavar="REF", help="diff HEAD against its merge-base with REF")
    src.add_argument("--working-tree", action="store_true", help="staged, unstaged, and untracked changes")
    src.add_argument("--staged", action="store_true", help="staged changes only")
    src.add_argument("--numstat", metavar="FILE",
                     help="additions<TAB>deletions<TAB>path lines, or - for stdin")
    src.add_argument("--facts", metavar="FILE", help="labeled facts as JSON, or - for stdin")
    ap.add_argument("--rev", default="HEAD", metavar="REF",
                    help="with --numstat: the commit whose workspace manifests apply (default HEAD)")
    ap.add_argument("--base-rev", metavar="REF",
                    help="with --numstat: the base commit, which holds the risk rules")
    ap.add_argument("--no-risk", action="store_true",
                    help="leave the risk verdict out, as the setting risk.verdict off asks")
    ap.add_argument("--risk-out", metavar="FILE",
                    help="also write the risk verdict as the `risk` object that `loupe summary` takes")
    ap.add_argument("--risk-rules", metavar="DIR",
                    help="the folder of the repo's risk rules, from the repository root (default docs/policy)")
    ap.add_argument("--line", action="store_true", help="print the Coverage line, not JSON")
    ap.add_argument("--lenses", action="append", metavar="DIR", required=True,
                    help="a lens folder; repeatable")
    ap.add_argument("pathspec", nargs="*",
                    help="after --: limit --base, --staged, or --working-tree to these paths")
    args = ap.parse_args(argv)
    if args.pathspec and (args.numstat or args.facts):
        ap.error("a pathspec needs --base, --staged, or --working-tree")
    if args.base_rev and not args.numstat:
        ap.error("--base-rev needs --numstat")
    if args.no_risk and args.risk_out:
        ap.error("--risk-out cannot go with --no-risk")
    try:
        cfg = load_config()
        rules_dir = check_rules_dir(cfg["risk"]["rulesDir"] if args.risk_rules is None else args.risk_rules)
        if rules_dir is None:
            ap.error(f"--risk-rules {args.risk_rules!r} must be a folder inside the repository")
        lenses = load_lenses(args.lenses)
        if args.facts:
            raw = sys.stdin.read() if args.facts == "-" else Path(args.facts).read_text(encoding="utf-8")
            facts = json.loads(raw)
        elif args.numstat:
            text = sys.stdin.read() if args.numstat == "-" else Path(args.numstat).read_text(encoding="utf-8")
            facts, diff_error = facts_from_pr(Path.cwd(), text, cfg, args.rev, args.base_rev)
        else:
            mode = "base" if args.base else "staged" if args.staged else "working-tree"
            facts = facts_from_git(Path.cwd(), mode, args.base, cfg, args.pathspec)
        result = route(facts, lenses, cfg)
        # The risk source is resolved only for a verdict, so that --no-risk needs nothing that only the verdict reads.
        if not args.no_risk:
            if args.facts:
                source = RiskSource(missing="labeled facts carry no repository")
            elif args.numstat:
                source = RiskSource.for_numstat(Path.cwd(), args.rev, args.base_rev)
                if args.base_rev and (source.missing or diff_error):
                    source.diff_error = source.missing or diff_error
            else:
                source = RiskSource.for_git(Path.cwd(), mode, args.base)
            result["risk"] = assess_risk(source, result, cfg, rules_dir)
        if args.risk_out:
            Path(args.risk_out).write_text(json.dumps(risk.loupe_risk(result["risk"])) + "\n", encoding="utf-8")
    except (RouteError, OSError, json.JSONDecodeError, KeyError) as e:
        print(f"route.py: {e}", file=sys.stderr)
        return 2
    for failure in result["failures"]:
        print(f"route.py: warning: {failure}", file=sys.stderr)
    if args.line:
        print(format_line(result))
    else:
        print(json.dumps(result, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
