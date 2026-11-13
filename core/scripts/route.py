#!/usr/bin/env python3
"""Report the review depth and lenses that the fixed routing rules give a change.

The script has two layers. The facts layer reads a diff and classifies each changed
file: its kind, its system, the risk signals its path shows, and the lenses its path
selects. The rules layer turns those facts into a depth (quick, standard, or deep) and
a lens list. The model that runs the review MAY raise the result. It MUST NOT lower it.

Usage:
  route.py --base <ref> [--line] [-- <pathspec>...]
                                        changes on HEAD since its merge-base with <ref>
  route.py --working-tree [--line] [-- <pathspec>...]
                                        staged, unstaged, and untracked changes
  route.py --staged [--line] [-- <pathspec>...]
                                        staged changes only
  route.py --numstat <file|-> [--rev <ref>] [--line]
                                        "additions<TAB>deletions<TAB>path" lines, such as a PR's
                                        file list; workspace manifests come from <ref> (HEAD)
  route.py --facts <file.json> [--line] labeled facts, for tests

The output is JSON. With --line it is the one line that Coverage records.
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


def default_lens_dirs():
    dirs = [ROOT / "core" / "lenses"]
    overlay = os.environ.get("GADFLY_OVERLAY", "")
    if overlay:
        dirs.append(Path(overlay) / "lenses")
    return dirs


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
    """Diff HEAD against the disk, untracked files included, through a throwaway index.

    A plain `git diff HEAD` never pairs a deleted file with an untracked one, so a move
    made without `git mv` would count both sides. The real index stays as it was. Hooks
    do not run, and new or fetched blobs go to a throwaway object folder, so the
    repository is not written. A clean filter, such as Git LFS, still runs, as it does
    for `git diff`. Git runs from cwd, so it reads each pathspec as the caller wrote it.
    """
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
                                        "HEAD", *spec, env=env))
        # `git add` records a submodule only when its commit moves, so a submodule with
        # edits and no new commit comes from the ordinary diff, against the real index.
        seen = {p for p, *_ in entries}
        plain = parse_numstat(git_out(cwd, *no_hooks, "diff", "--no-relative", "--numstat", "-z", "HEAD", *spec,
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
    roots = workspace_roots(*trees)
    files = []
    for p, a, d, old in sorted(entries, key=lambda e: e[0]):
        f = {"path": p, "additions": a, "deletions": d,
             "kind": classify(p, cfg), "system": system_for(p, roots)}
        if old:
            f["oldPath"] = old
        files.append(f)
    return {"files": files, "signals": [], "wideReach": "unknown"}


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


def facts_from_git(cwd, mode, base, cfg, pathspec=()):
    """Facts from a git diff. A pathspec limits the change to the paths a scoped review reads."""
    repo = Path(git_out(cwd, "rev-parse", "--show-toplevel").strip())
    # --no-relative: a diff.relative setting would drop paths outside the caller's folder.
    diff = ["diff", "--no-relative", "--numstat", "-z", "-M"]
    # Git runs from cwd for each diff, so it reads a pathspec as the caller wrote it.
    spec = ["--", *pathspec] if pathspec else []
    if mode == "base":
        git_out(repo, "rev-parse", "--verify", "--quiet", f"{base}^{{commit}}")
        entries = parse_numstat(git_out(cwd, *diff, f"{base}...HEAD", *spec))
        before = git_out(repo, "merge-base", base, "HEAD").strip()
        trees = [Tree(repo, before), Tree(repo, "HEAD")]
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
    }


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
            f"{result['meaningfulLines']} meaningful lines in {systems}; wide reach={wide}")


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
    ap.add_argument("--line", action="store_true", help="print the Coverage line, not JSON")
    ap.add_argument("--lenses", action="append", metavar="DIR",
                    help="a lens folder; repeatable (default: core lenses plus the overlay's)")
    ap.add_argument("pathspec", nargs="*",
                    help="after --: limit --base, --staged, or --working-tree to these paths")
    args = ap.parse_args(argv)
    if args.pathspec and (args.numstat or args.facts):
        ap.error("a pathspec needs --base, --staged, or --working-tree")
    try:
        cfg = load_config()
        lenses = load_lenses(args.lenses or default_lens_dirs())
        if args.facts:
            raw = sys.stdin.read() if args.facts == "-" else Path(args.facts).read_text(encoding="utf-8")
            facts = json.loads(raw)
        elif args.numstat:
            text = sys.stdin.read() if args.numstat == "-" else Path(args.numstat).read_text(encoding="utf-8")
            facts = facts_from_numstat(Path.cwd(), text, cfg, args.rev)
        elif args.base:
            facts = facts_from_git(Path.cwd(), "base", args.base, cfg, args.pathspec)
        elif args.staged:
            facts = facts_from_git(Path.cwd(), "staged", None, cfg, args.pathspec)
        else:
            facts = facts_from_git(Path.cwd(), "working-tree", None, cfg, args.pathspec)
        result = route(facts, lenses, cfg)
    except (RouteError, OSError, json.JSONDecodeError, KeyError) as e:
        print(f"route.py: {e}", file=sys.stderr)
        return 2
    if args.line:
        print(format_line(result))
    else:
        print(json.dumps(result, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
