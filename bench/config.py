#!/usr/bin/env python3
"""Write a bench config folder's settings whole, and export a pinned gadfly rev.

    config.py build --dir D --kind K [--plugin-root P] [--agents-from F]
    config.py export-rev --rev R --gadfly-dir G --out-root O

`build` rewrites D/settings.json from the kind alone, so nothing from an earlier run, another
checkout, or a hand edit survives in it. It never touches the login or the plugin install
record. Kinds: plugin-from-checkout and plugin-at-rev load the gadfly plugin from P,
skill-folder and judge load no plugin. skill-folder copies the agent files in F into D/agents.

`export-rev` writes `git archive R` of G into O/<sha12> once, and prints that folder.
"""
import argparse
import json
import shutil
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

PLUGIN_KINDS = ("plugin-from-checkout", "plugin-at-rev")
KINDS = (*PLUGIN_KINDS, "skill-folder", "judge")


class Refused(Exception):
    pass


def settings_for(kind: str, plugin_root: str | None) -> dict:
    if kind not in PLUGIN_KINDS:
        return {}
    return {
        "extraKnownMarketplaces": {"gadfly": {"source": {"source": "directory", "path": plugin_root}}},
        "enabledPlugins": {"gadfly@gadfly": True},
        # The plugin loads from outside the run's working folder, and a headless run denies what
        # needs approval, so without these the skill cannot read its own files.
        "permissions": {"additionalDirectories": [plugin_root],
                        "allow": [f"Bash(python3 {plugin_root}/core/scripts/route.py:*)",
                                  # A skill's file is a stub, and this is the command that loads its guide.
                                  "Bash(gadfly skills get gadfly-review-local)",
                                  # The skill's first step asks the binary for the flavor in effect.
                                  "Bash(gadfly method resolve:*)"]},
    }


def build(folder: Path, kind: str, plugin_root: str | None, agents_from: Path | None) -> None:
    if kind in PLUGIN_KINDS and not plugin_root:
        raise Refused(f"kind {kind} needs --plugin-root")
    if kind not in PLUGIN_KINDS and plugin_root:
        raise Refused(f"kind {kind} takes no --plugin-root")
    if plugin_root and not Path(plugin_root).is_absolute():
        raise Refused(f"--plugin-root must be absolute, got {plugin_root}")
    if agents_from is not None and kind != "skill-folder":
        raise Refused("--agents-from is for skill-folder only")
    primary = (Path.home() / ".claude").resolve()
    if folder.resolve() == primary:
        raise Refused(f"{folder} is the primary Claude config folder; use an isolated folder")
    if not (folder / ".credentials.json").is_file():
        raise Refused(f"{folder} has no login. For container runs, log in once with "
                      f"mise run bench:login <role>. For host runs: CLAUDE_CONFIG_DIR={folder} claude, "
                      "then /login")
    agents = folder / "agents"
    if agents.exists():
        shutil.rmtree(agents)
    if agents_from is not None:
        agents.mkdir()
        for f in sorted(agents_from.glob("*.md")):
            shutil.copy2(f, agents / f.name)
    (folder / "settings.json").write_text(json.dumps(settings_for(kind, plugin_root), indent=2) + "\n")


def export_rev(rev: str, gadfly_dir: Path, out_root: Path) -> Path:
    found = subprocess.run(["git", "-C", str(gadfly_dir), "rev-parse", "--verify", "--quiet",
                            f"{rev}^{{commit}}"], capture_output=True, text=True)
    if found.returncode != 0:
        raise Refused(f"{gadfly_dir} has no commit {rev}")
    sha = found.stdout.strip()
    out = out_root / sha[:12]
    if out.is_dir():
        return out
    out_root.mkdir(parents=True, exist_ok=True)
    # Extract beside the target and rename, so an interrupted export never looks complete.
    tmp = Path(tempfile.mkdtemp(prefix=f".{sha[:12]}.", dir=out_root))
    try:
        archive = subprocess.Popen(["git", "-C", str(gadfly_dir), "archive", "--format=tar", sha],
                                   stdout=subprocess.PIPE)
        with tarfile.open(fileobj=archive.stdout, mode="r|") as tar:
            tar.extractall(tmp, filter="data")
        if archive.wait() != 0:
            raise Refused(f"git archive {sha} failed with exit {archive.returncode}")
        tmp.rename(out)
    except BaseException:
        shutil.rmtree(tmp, ignore_errors=True)
        raise
    return out


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    sub = ap.add_subparsers(dest="command", required=True)
    b = sub.add_parser("build")
    b.add_argument("--dir", required=True, type=Path)
    b.add_argument("--kind", required=True, choices=KINDS)
    b.add_argument("--plugin-root")
    b.add_argument("--agents-from", type=Path)
    e = sub.add_parser("export-rev")
    e.add_argument("--rev", required=True)
    e.add_argument("--gadfly-dir", required=True, type=Path)
    e.add_argument("--out-root", required=True, type=Path)
    args = ap.parse_args(argv)
    try:
        if args.command == "build":
            build(args.dir, args.kind, args.plugin_root, args.agents_from)
        else:
            print(export_rev(args.rev, args.gadfly_dir, args.out_root))
    except Refused as e:
        print(f"config.py: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
