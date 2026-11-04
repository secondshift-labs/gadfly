#!/usr/bin/env python3
"""Report the review depth and lenses that the fixed routing rules give a change.

The script has two layers. The facts layer reads a diff and classifies each changed
file: its kind, its system, the risk signals its path shows, and the lenses its path
selects. The rules layer turns those facts into a depth (quick, standard, or deep) and
a lens list. The model that runs the review MAY raise the result. It MUST NOT lower it.

Usage:
  route.py --base <ref> [--line]        changes on HEAD since its merge-base with <ref>
  route.py --working-tree [--line]      staged, unstaged, and untracked changes
  route.py --staged [--line]            staged changes only
  route.py --numstat <file|-> [--line]  "additions<TAB>deletions<TAB>path" lines, such as a PR's file list
  route.py --facts <file.json> [--line] labeled facts, for tests

The output is JSON. With --line it is the one line that Coverage records.
"""
import argparse
import fnmatch
import json
import os
import re
import subprocess
import sys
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
        elif val.startswith("[") and val.endswith("]"):
            out[key] = [unquote(x) for x in val[1:-1].split(",") if x.strip()]
        elif val.lower() in ("true", "false"):
            out[key] = val.lower() == "true"
        else:
            out[key] = unquote(val)
    return out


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
                "path_patterns": compile_all(fm.get("path-patterns") or [], str(md)),
                "risk_signals": list(fm.get("risk-signals") or []),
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


def detect_signals(files, cfg):
    """Map each risk signal whose path pattern matches to the paths it matched."""
    found = {}
    for f in files:
        for name, patterns in cfg["_risk"].items():
            if any(p.search(f["path"]) for p in patterns):
                found.setdefault(name, []).append(f["path"])
    return found


def workspace_patterns(repo):
    """Read workspace globs from package.json, pnpm-workspace.yaml, and go.work."""
    pats = []
    pkg = repo / "package.json"
    if pkg.is_file():
        try:
            data = json.loads(pkg.read_text(encoding="utf-8"))
        except json.JSONDecodeError as e:
            raise RouteError(f"cannot parse {pkg}: {e}") from e
        ws = data.get("workspaces") if isinstance(data, dict) else None
        if isinstance(ws, dict):
            ws = ws.get("packages")
        if isinstance(ws, list):
            pats += [w for w in ws if isinstance(w, str)]
    pnpm = repo / "pnpm-workspace.yaml"
    if pnpm.is_file():
        in_packages = False
        for line in pnpm.read_text(encoding="utf-8").splitlines():
            if re.match(r"^packages:\s*$", line):
                in_packages = True
                continue
            if in_packages:
                m = re.match(r"^\s+-\s+(.+?)\s*$", line)
                if m:
                    pats.append(unquote(m.group(1)))
                elif line.strip() and not line.startswith((" ", "\t", "#")):
                    in_packages = False
    gowork = repo / "go.work"
    if gowork.is_file():
        text = gowork.read_text(encoding="utf-8")
        for block in re.findall(r"^use\s*\((.*?)\)", text, re.M | re.S):
            pats += [x.strip() for x in block.splitlines() if x.strip() and not x.strip().startswith("//")]
        pats += re.findall(r"^use\s+([^\s(]+)", text, re.M)
    out = []
    for p in pats:
        if p.startswith("!"):
            continue
        p = p.strip().removeprefix("./").rstrip("/")
        if p and p != ".":
            out.append(p)
    return out


def system_for(path, workspaces):
    """Return the workspace that holds path, else its top-level folder, else `repository`."""
    parts = path.split("/")
    best = None
    for ws in workspaces:
        segs = ws.split("/")
        if "**" in segs:
            segs = segs[: segs.index("**")] + ["*"]
        if len(parts) <= len(segs):
            continue
        if all(fnmatch.fnmatchcase(parts[i], segs[i]) for i in range(len(segs))):
            cand = "/".join(parts[: len(segs)])
            if best is None or len(cand) > len(best):
                best = cand
    if best:
        return best
    return parts[0] if len(parts) > 1 else "repository"


def git_out(repo, *args):
    proc = subprocess.run(["git", *args], cwd=repo, capture_output=True, text=True)
    if proc.returncode != 0:
        raise RouteError(f"git {' '.join(args)} failed: {proc.stderr.strip()}")
    return proc.stdout


def parse_numstat(out):
    """Parse `git diff --numstat -z --no-renames` output. Binary files count zero lines."""
    entries = []
    for rec in out.split("\0"):
        if not rec:
            continue
        add, dele, path = rec.split("\t", 2)
        entries.append((path, 0 if add == "-" else int(add), 0 if dele == "-" else int(dele)))
    return entries


def count_lines(path):
    data = path.read_bytes()
    if b"\0" in data[:8192]:
        return 0
    return data.count(b"\n") + (1 if data and not data.endswith(b"\n") else 0)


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
        entries.append((path, int(a) if a.isdigit() else 0, int(d) if d.isdigit() else 0))
    return entries


def build_facts(repo, entries, cfg):
    workspaces = workspace_patterns(repo) if repo else []
    files = [{"path": p, "additions": a, "deletions": d,
              "kind": classify(p, cfg), "system": system_for(p, workspaces)}
             for p, a, d in sorted(entries)]
    return {"files": files, "signals": [], "wideReach": "unknown"}


def facts_from_numstat(cwd, text, cfg):
    """Facts from a file list. Workspace manifests come from the repo at cwd, if any."""
    proc = subprocess.run(["git", "rev-parse", "--show-toplevel"], cwd=cwd,
                          capture_output=True, text=True)
    repo = Path(proc.stdout.strip()) if proc.returncode == 0 else None
    return build_facts(repo, parse_tsv(text), cfg)


def facts_from_git(cwd, mode, base, cfg):
    repo = Path(git_out(cwd, "rev-parse", "--show-toplevel").strip())
    diff = ["diff", "--numstat", "-z", "--no-renames"]
    if mode == "base":
        git_out(repo, "rev-parse", "--verify", "--quiet", f"{base}^{{commit}}")
        entries = parse_numstat(git_out(repo, *diff, f"{base}...HEAD"))
    elif mode == "staged":
        entries = parse_numstat(git_out(repo, *diff, "--cached"))
    elif mode == "working-tree":
        entries = parse_numstat(git_out(repo, *diff, "HEAD"))
        untracked = git_out(repo, "ls-files", "-z", "--others", "--exclude-standard")
        entries += [(p, count_lines(repo / p), 0) for p in untracked.split("\0") if p]
    else:
        raise RouteError(f"unknown mode {mode!r}")
    return build_facts(repo, entries, cfg)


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
        for f in files:
            if any(p.search(f["path"]) for p in lens["path_patterns"]):
                reasons.append(f"path {f['path']}")
                break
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


def format_line(result):
    lenses = ", ".join(lens["id"] for lens in result["lenses"]) or "none"
    sigs = []
    for name, paths in result["signals"].items():
        if not paths:
            sigs.append(name)
        elif len(paths) == 1:
            sigs.append(f"{name} ({paths[0]})")
        else:
            sigs.append(f"{name} ({paths[0]} +{len(paths) - 1} more)")
    n = len(result["systems"])
    systems = f"{n} system{'s' if n != 1 else ''}"
    if result["systems"]:
        shown = result["systems"][:4]
        more = f" +{n - 4} more" if n > 4 else ""
        systems += f" ({', '.join(shown)}{more})"
    wide = result["wideReach"]
    wide = "unknown" if wide == "unknown" else ("yes" if wide else "no")
    return (f"routing (report only): depth={result['depth']}; lenses={lenses}; "
            f"signals={', '.join(sigs) or 'none'}; "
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
    ap.add_argument("--line", action="store_true", help="print the Coverage line, not JSON")
    ap.add_argument("--lenses", action="append", metavar="DIR",
                    help="a lens folder; repeatable (default: core lenses plus the overlay's)")
    args = ap.parse_args(argv)
    try:
        cfg = load_config()
        lenses = load_lenses(args.lenses or default_lens_dirs())
        if args.facts:
            raw = sys.stdin.read() if args.facts == "-" else Path(args.facts).read_text(encoding="utf-8")
            facts = json.loads(raw)
        elif args.numstat:
            text = sys.stdin.read() if args.numstat == "-" else Path(args.numstat).read_text(encoding="utf-8")
            facts = facts_from_numstat(Path.cwd(), text, cfg)
        elif args.base:
            facts = facts_from_git(Path.cwd(), "base", args.base, cfg)
        elif args.staged:
            facts = facts_from_git(Path.cwd(), "staged", None, cfg)
        else:
            facts = facts_from_git(Path.cwd(), "working-tree", None, cfg)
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
