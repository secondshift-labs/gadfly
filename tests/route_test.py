#!/usr/bin/env python3
"""Tests for core/scripts/route.py.

The fixture tests feed the 42 labeled changes in tests/fixtures/routing/changes.json
to the rules layer. They prove the rules, not fact extraction. The extraction tests
build small git repositories and prove how diffs and manifests produce the facts.
"""
import importlib.util
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
SCRIPT = REPO / "core" / "scripts" / "route.py"
FIXTURES = REPO / "tests" / "fixtures" / "routing" / "changes.json"


def load_module():
    spec = importlib.util.spec_from_file_location("route", SCRIPT)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


R = load_module()
CFG = R.load_config()
LENSES = R.load_lenses([REPO / "core" / "lenses"])
LENS_IDS = {lens["id"] for lens in LENSES}

# The fixtures name depths and lenses in the labels of their source. These map them to gadfly's.
DEPTH_NAMES = {"light": "quick", "standard": "standard", "deep": "deep"}
LENS_NAMES = {"general": "correctness"}


def fixtures():
    return json.loads(FIXTURES.read_text(encoding="utf-8"))


def fixture_facts(fx):
    return {
        "files": fx["files"],
        "signals": fx["signals"],
        "wideReach": fx["wideReach"],
    }


def selectors_of(lens_id):
    lens = next(lens for lens in LENSES if lens["id"] == lens_id)
    return lens["required"] or bool(lens["path_patterns"]) or bool(lens["risk_signals"])


class TestFixtures(unittest.TestCase):
    """Run the rules layer over the labeled fixtures and print the tally."""

    @classmethod
    def setUpClass(cls):
        cls.tally = {"depth pass": 0, "depth pass with model raise": 0, "depth fail": 0,
                     "lens pass": 0, "lens fail": 0, "lens skip (absent)": 0,
                     "lens skip (model-only)": 0}
        cls.failures = []
        for fx in fixtures():
            cls._check(fx)
        print("\nrouting fixtures: " + ", ".join(f"{k}={v}" for k, v in cls.tally.items()),
              file=sys.stderr)

    @classmethod
    def _check(cls, fx):
        exp = fx["expected"]
        expected_lenses = [LENS_NAMES.get(name, name) for name in exp["lenses"]]
        result = R.route(fixture_facts(fx), LENSES, CFG)
        selected = {lens["id"] for lens in result["lenses"]}
        non_path = [s for s in fx["signals"] if s not in CFG["riskSignals"]]

        model_only = []
        for name in expected_lenses:
            if name not in LENS_IDS:
                cls.tally["lens skip (absent)"] += 1
                model_only.append(name)
            elif name in selected:
                cls.tally["lens pass"] += 1
            elif not selectors_of(name) or non_path:
                # Only a signal that no path shows, such as multi-system, can select it.
                cls.tally["lens skip (model-only)"] += 1
                model_only.append(name)
            else:
                cls.tally["lens fail"] += 1
                cls.failures.append(f"{fx['id']}: lens {name} not selected (got {sorted(selected)})")

        lo = R.DEPTHS.index(DEPTH_NAMES[exp["minDepth"]])
        hi = R.DEPTHS.index(DEPTH_NAMES[exp.get("maxDepth", "deep")])
        got = R.DEPTHS.index(result["depth"])
        if lo <= got <= hi:
            cls.tally["depth pass"] += 1
            return
        # The model reads non-path signals and may add a lens. Adding one may only raise depth.
        raised = R.route(fixture_facts(fx), LENSES, CFG, added_lenses=model_only)
        got_raised = R.DEPTHS.index(raised["depth"])
        if got < lo and model_only and lo <= got_raised <= hi:
            cls.tally["depth pass with model raise"] += 1
        else:
            cls.tally["depth fail"] += 1
            cls.failures.append(
                f"{fx['id']}: depth {result['depth']} (raised {raised['depth']}), "
                f"expected {exp['minDepth']}..{exp.get('maxDepth', 'deep')}")

    def test_no_fixture_fails(self):
        self.assertEqual(self.failures, [])

    def test_every_fixture_counted(self):
        depth = sum(v for k, v in self.tally.items() if k.startswith("depth"))
        self.assertEqual(depth, 42)

    def test_risk_signal_routes_above_quick(self):
        for fx in fixtures():
            if set(fx["signals"]) & set(CFG["riskSignals"]):
                result = R.route(fixture_facts(fx), LENSES, CFG)
                self.assertNotEqual(result["depth"], "quick", fx["id"])

    def test_meaningful_lines_match_labels(self):
        for fx in fixtures():
            result = R.route(fixture_facts(fx), LENSES, CFG)
            self.assertEqual(result["meaningfulLines"], fx["meaningfulLines"], fx["id"])

    def test_systems_match_labels(self):
        for fx in fixtures():
            result = R.route(fixture_facts(fx), LENSES, CFG)
            self.assertEqual(sorted(result["systems"]), sorted(fx["systems"]), fx["id"])

    def test_path_signals_never_exceed_labels(self):
        """A signal found by path on a fixture file is one its label also names."""
        for fx in fixtures():
            found = R.detect_signals(fx["files"], CFG)
            self.assertLessEqual(set(found), set(fx["signals"]), fx["id"])


class TestRules(unittest.TestCase):
    def facts(self, lines, path="src/a.ts", signals=(), wide=False, systems=("app",)):
        files = [{"path": f"{s}/{path}", "additions": lines, "deletions": 0,
                  "kind": "source", "system": s} for s in systems]
        if files:
            files[0]["additions"] = lines
            for f in files[1:]:
                f["additions"] = 0
        return {"files": files, "signals": list(signals), "wideReach": wide}

    def depth(self, *args, **kw):
        return R.route(self.facts(*args, **kw), LENSES, CFG)["depth"]

    def test_line_boundaries(self):
        self.assertEqual(self.depth(149), "quick")
        self.assertEqual(self.depth(150), "quick")
        self.assertEqual(self.depth(151), "standard")
        self.assertEqual(self.depth(500), "standard")
        self.assertEqual(self.depth(501), "deep")

    def test_system_boundaries(self):
        self.assertEqual(self.depth(10, systems=("a", "b")), "standard")
        self.assertEqual(self.depth(10, systems=("a", "b", "c")), "deep")

    def test_risk_signal_without_lens_forces_standard(self):
        result = R.route(self.facts(5, signals=["payments"]), [], CFG)
        self.assertEqual(result["depth"], "standard")

    def test_risk_with_wide_reach_is_deep(self):
        self.assertEqual(self.depth(5, signals=["auth"], wide=True), "deep")

    def test_wide_reach_without_risk_stays_quick(self):
        self.assertEqual(self.depth(5, wide=True), "quick")

    def test_unknown_wide_reach_never_deepens(self):
        self.assertEqual(self.depth(5, signals=["auth"], wide="unknown"), "standard")

    def test_correctness_always_selected(self):
        result = R.route(self.facts(5), LENSES, CFG)
        self.assertEqual([lens["id"] for lens in result["lenses"]], ["correctness"])

    def test_path_lens_raises_quick(self):
        result = R.route(self.facts(5, path="src/view.tsx"), LENSES, CFG)
        self.assertIn("accessibility", {lens["id"] for lens in result["lenses"]})
        self.assertEqual(result["depth"], "standard")

    def test_added_lens_only_raises(self):
        base = R.route(self.facts(600), LENSES, CFG)
        raised = R.route(self.facts(600), LENSES, CFG, added_lenses=["performance"])
        self.assertEqual(base["depth"], "deep")
        self.assertEqual(raised["depth"], "deep")

    def test_lens_min_depth(self):
        lens = {"id": "x", "name": "X", "required": False, "path_patterns": [R.re.compile(r"\.x$")],
                "risk_signals": [], "min_depth": "deep", "source": "x.md"}
        result = R.route(self.facts(5, path="a.x"), [lens], CFG)
        self.assertEqual(result["depth"], "deep")


class TestLine(unittest.TestCase):
    def test_line_stays_short_on_a_wide_change(self):
        """A long line invites the model to paraphrase it, and the bench reads it as written."""
        paths = ["apps/web/components/auth/BackupCode.tsx", "apps/web/components/auth/TwoFactor.tsx",
                 "apps/web/pages/api/auth/two-factor/totp/disable.ts", "apps/web/test/lib/auth.test.ts",
                 "packages/features/auth/lib/verifyBackupCode.ts", "packages/ui/form/Dialog.tsx",
                 "packages/prisma/migrations/20230804153419_add_backup_codes/migration.sql"]
        files = [{"path": p, "additions": 40, "deletions": 5, "system": "/".join(p.split("/")[:2])}
                 for p in paths]
        line = R.format_line(R.route({"files": files, "signals": []}, LENSES, CFG))
        self.assertLess(len(line), 250, line)
        self.assertIn("security (path, signal auth)", line)
        self.assertIn("signals=auth, data-migrations;", line)
        self.assertIn("in 4 systems;", line)

    def test_line_names_depth_lenses_signals(self):
        facts = {"files": [{"path": "src/auth/session.ts", "additions": 150, "deletions": 62,
                            "kind": "source", "system": "app"},
                           {"path": "worker/run.ts", "additions": 0, "deletions": 0,
                            "kind": "source", "system": "worker"}],
                 "signals": [], "wideReach": "unknown"}
        line = R.format_line(R.route(facts, LENSES, CFG))
        self.assertTrue(line.startswith("routing (report only): depth=standard; "), line)
        self.assertIn("lenses=correctness (required), security (path, signal auth)", line)
        self.assertIn("signals=auth;", line)
        self.assertIn("212 meaningful lines in 2 systems", line)
        self.assertIn("wide reach=unknown", line)


# ── extraction ────────────────────────────────────────────────────────────────

def git(cwd, *args):
    subprocess.run(["git", *args], cwd=cwd, check=True, capture_output=True, text=True)


def repo_with(base_files, change_files):
    """Make a repo whose `main` holds base_files and whose HEAD adds change_files."""
    root = Path(tempfile.mkdtemp(prefix="route-"))
    git(root, "init", "-q", "-b", "main")
    git(root, "config", "user.email", "t@example.com")
    git(root, "config", "user.name", "t")
    git(root, "config", "commit.gpgsign", "false")
    for rel, text in {"README.md": "x\n", **base_files}.items():
        p = root / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text, encoding="utf-8")
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "base")
    git(root, "checkout", "-q", "-b", "change")
    for rel, text in change_files.items():
        p = root / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text, encoding="utf-8")
    git(root, "add", "-A")
    git(root, "commit", "-q", "--allow-empty", "-m", "change")
    return root


def lines(n):
    return "".join(f"line {i}\n" for i in range(n))


def pkgs(*folders):
    return {f"{d}/package.json": json.dumps({"name": d}) for d in folders}


def run_base(root):
    facts = R.facts_from_git(root, "base", "main", CFG)
    return R.route(facts, LENSES, CFG)


class TestExtraction(unittest.TestCase):
    def test_auth_path_signal_and_security(self):
        result = run_base(repo_with({}, {"src/auth/session.ts": lines(6)}))
        self.assertIn("auth", result["signals"])
        self.assertEqual(result["signals"]["auth"], ["src/auth/session.ts"])
        self.assertIn("security", {lens["id"] for lens in result["lenses"]})
        self.assertEqual(result["depth"], "standard")
        self.assertEqual(result["wideReach"], "unknown")

    def test_token_word_is_not_auth(self):
        result = run_base(repo_with({}, {"src/tokenizer.ts": lines(6)}))
        self.assertEqual(result["signals"], {})
        self.assertEqual(result["depth"], "quick")

    def test_lockfile_only(self):
        result = run_base(repo_with({}, {"pnpm-lock.yaml": lines(400)}))
        self.assertEqual(result["files"][0]["kind"], "locks")
        self.assertEqual(result["meaningfulLines"], 0)
        self.assertEqual(result["depth"], "quick")

    def test_generated_file_excluded(self):
        result = run_base(repo_with({}, {"src/generated/table.ts": lines(900),
                                         "src/labels.json": lines(20)}))
        kinds = {f["path"]: f["kind"] for f in result["files"]}
        self.assertEqual(kinds["src/generated/table.ts"], "generated")
        self.assertEqual(result["meaningfulLines"], 20)
        self.assertEqual(result["depth"], "quick")

    def test_generated_schema_keeps_risk(self):
        result = run_base(repo_with({}, {"api/generated/messages.proto": lines(30)}))
        self.assertEqual(result["meaningfulLines"], 0)
        self.assertIn("public-contract", result["signals"])
        self.assertEqual(result["depth"], "standard")

    def test_tests_only_selects_tests_lens(self):
        result = run_base(repo_with({}, {"tests/format.test.ts": lines(30)}))
        self.assertEqual(result["meaningfulLines"], 0)
        self.assertIn("tests", {lens["id"] for lens in result["lenses"]})
        self.assertEqual(result["depth"], "standard")

    def test_npm_workspaces(self):
        manifest = json.dumps({"name": "root", "workspaces": ["packages/*"]})
        result = run_base(repo_with({"package.json": manifest, **pkgs("packages/api", "packages/worker",
                                                                      "packages/web")}, {
            "packages/api/src/a.ts": lines(5),
            "packages/worker/src/a.ts": lines(5),
            "packages/web/src/a.ts": lines(5),
        }))
        self.assertEqual(sorted(result["systems"]), ["packages/api", "packages/web", "packages/worker"])
        self.assertEqual(result["depth"], "deep")

    def test_pnpm_workspace(self):
        manifest = "packages:\n  - 'apps/*'\n  - \"libs/**\"\n"
        result = run_base(repo_with({"pnpm-workspace.yaml": manifest, **pkgs("apps/site", "libs/ui")}, {
            "apps/site/src/a.ts": lines(5),
            "apps/site/src/b.ts": lines(5),
            "libs/ui/deep/c.ts": lines(5),
        }))
        self.assertEqual(sorted(result["systems"]), ["apps/site", "libs/ui"])
        self.assertEqual(result["depth"], "standard")

    def test_go_work(self):
        manifest = "go 1.22\n\nuse (\n\t./svc/api\n\t./svc/worker\n)\n"
        result = run_base(repo_with({"go.work": manifest, "svc/api/go.mod": "module a\n",
                                     "svc/worker/go.mod": "module w\n"}, {
            "svc/api/main.go": lines(5),
            "svc/worker/main.go": lines(5),
        }))
        self.assertEqual(sorted(result["systems"]), ["svc/api", "svc/worker"])

    def test_test_folder_adds_no_system(self):
        result = run_base(repo_with({}, {"src/a.ts": lines(5), "tests/a.test.ts": lines(5),
                                         "docs/a.md": lines(5)}))
        self.assertEqual(result["systems"], ["src"])
        self.assertEqual(result["depth"], "standard")

    def test_excluded_only_change_keeps_its_systems(self):
        result = run_base(repo_with({}, {"tests/a.test.ts": lines(5)}))
        self.assertEqual(result["systems"], ["tests"])

    def test_double_star_keeps_nested_workspaces_apart(self):
        manifest = json.dumps({"workspaces": ["packages/**"]})
        result = run_base(repo_with({"package.json": manifest, **pkgs("packages/team/a", "packages/team/b",
                                                                      "packages/team/c")}, {
            "packages/team/a/x.ts": lines(5),
            "packages/team/b/x.ts": lines(5),
            "packages/team/c/x.ts": lines(5),
        }))
        self.assertEqual(result["systems"], ["packages/team/a", "packages/team/b", "packages/team/c"])
        self.assertEqual(result["depth"], "deep")

    def test_manifests_come_from_the_reviewed_commit(self):
        manifest = json.dumps({"workspaces": ["packages/*"]})
        root = repo_with({"package.json": manifest, **pkgs("packages/a", "packages/b", "packages/c")}, {
            "packages/a/x.ts": lines(5), "packages/b/x.ts": lines(5), "packages/c/x.ts": lines(5)})
        (root / "package.json").write_text("{}\n", encoding="utf-8")
        self.assertEqual(run_base(root)["depth"], "deep")

    def test_pure_rename_counts_no_lines(self):
        root = repo_with({"src/big.ts": lines(300)}, {})
        git(root, "mv", "src/big.ts", "src/moved.ts")
        git(root, "commit", "-q", "-m", "move")
        result = run_base(root)
        self.assertEqual([(f["path"], f["additions"], f["deletions"]) for f in result["files"]],
                         [("src/moved.ts", 0, 0)])
        self.assertEqual(result["depth"], "quick")

    def test_rename_out_of_a_risk_path_keeps_the_signal(self):
        root = repo_with({"src/auth/check.ts": lines(20)}, {})
        git(root, "mv", "src/auth/check.ts", "src/check.ts")
        git(root, "commit", "-q", "-m", "move")
        result = run_base(root)
        self.assertEqual(result["files"][0]["oldPath"], "src/auth/check.ts")
        self.assertEqual(result["signals"], {"auth": ["src/auth/check.ts"]})
        self.assertIn("security", {lens["id"] for lens in result["lenses"]})
        self.assertEqual(result["depth"], "standard")

    def test_globstar_matches_zero_folders(self):
        manifest = json.dumps({"workspaces": ["packages/**/modules/*"]})
        result = run_base(repo_with({"package.json": manifest, **pkgs("packages/modules/a",
                                                                      "packages/x/modules/b",
                                                                      "packages/x/y/modules/c")}, {
            "packages/modules/a/i.ts": lines(5),
            "packages/x/modules/b/i.ts": lines(5),
            "packages/x/y/modules/c/i.ts": lines(5),
        }))
        self.assertEqual(len(result["systems"]), 3, result["systems"])

    def test_glob_character_class(self):
        manifest = json.dumps({"workspaces": ["packages/[ab]*"]})
        result = run_base(repo_with({"package.json": manifest, **pkgs("packages/api", "packages/bus",
                                                                      "packages/core")}, {
            "packages/api/i.ts": lines(5), "packages/bus/i.ts": lines(5), "packages/core/i.ts": lines(5),
        }))
        self.assertEqual(result["systems"], ["packages", "packages/api", "packages/bus"])

    def test_negated_class_does_not_cross_folders(self):
        self.assertFalse(R.glob_matcher("packages/a[!x]b").match("packages/a/b"))
        self.assertTrue(R.glob_matcher("packages/a[!x]b").match("packages/ayb"))

    def test_deleted_workspaces_keep_their_systems(self):
        manifest = json.dumps({"workspaces": ["packages/*"]})
        root = repo_with({"package.json": manifest, **pkgs("packages/a", "packages/b", "packages/c"),
                          "packages/a/i.ts": lines(5), "packages/b/i.ts": lines(5),
                          "packages/c/i.ts": lines(5)}, {})
        git(root, "rm", "-q", "-r", "packages/a", "packages/b", "packages/c")
        facts = R.facts_from_git(root, "staged", None, CFG)
        result = R.route(facts, LENSES, CFG)
        self.assertEqual(result["systems"], ["packages/a", "packages/b", "packages/c"])
        self.assertEqual(result["depth"], "deep")

    def test_root_file_is_repository(self):
        result = run_base(repo_with({}, {"Makefile": lines(5)}))
        self.assertEqual(result["systems"], ["repository"])

    def test_top_level_folder_without_workspaces(self):
        result = run_base(repo_with({}, {"api/a.ts": lines(5), "web/b.ts": lines(5)}))
        self.assertEqual(sorted(result["systems"]), ["api", "web"])

    def test_line_boundaries_from_git(self):
        for n, depth in ((149, "quick"), (150, "quick"), (151, "standard"),
                         (500, "standard"), (501, "deep")):
            with self.subTest(n=n):
                result = run_base(repo_with({}, {"src/a.ts": lines(n)}))
                self.assertEqual(result["meaningfulLines"], n)
                self.assertEqual(result["depth"], depth)

    def test_working_tree_counts_untracked(self):
        root = repo_with({}, {})
        (root / "src").mkdir()
        (root / "src" / "new.ts").write_text(lines(7), encoding="utf-8")
        (root / "README.md").write_text("x\ny\n", encoding="utf-8")
        facts = R.facts_from_git(root, "working-tree", None, CFG)
        paths = {f["path"]: f["additions"] for f in facts["files"]}
        self.assertEqual(paths, {"README.md": 1, "src/new.ts": 7})

    def test_working_tree_unstaged_rename_counts_once(self):
        root = repo_with({"src/big.ts": lines(300)}, {})
        (root / "src" / "big.ts").rename(root / "src" / "moved.ts")
        facts = R.facts_from_git(root, "working-tree", None, CFG)
        self.assertEqual([(f["path"], f["additions"], f["deletions"], f.get("oldPath"))
                          for f in facts["files"]], [("src/moved.ts", 0, 0, "src/big.ts")])
        staged = subprocess.run(["git", "diff", "--cached", "--name-only"], cwd=root,
                                check=True, capture_output=True, text=True).stdout
        self.assertEqual(staged, "")

    def test_working_tree_keeps_staged_content(self):
        root = repo_with({"a.ts": lines(2)}, {})
        (root / "a.ts").write_text(lines(5), encoding="utf-8")
        git(root, "add", "a.ts")
        R.facts_from_git(root, "working-tree", None, CFG)
        staged = subprocess.run(["git", "diff", "--cached", "--numstat"], cwd=root,
                                check=True, capture_output=True, text=True).stdout
        self.assertEqual(staged.split(), ["3", "0", "a.ts"])

    def test_untracked_folder_symlink_counts_zero(self):
        root = repo_with({}, {})
        target = Path(tempfile.mkdtemp(prefix="target-"))
        (target / "x.js").write_text(lines(50), encoding="utf-8")
        (root / "node_modules").symlink_to(target, target_is_directory=True)
        (root / "a.ts").write_text(lines(3), encoding="utf-8")
        facts = R.facts_from_git(root, "working-tree", None, CFG)
        paths = {f["path"]: f["additions"] for f in facts["files"]}
        self.assertEqual(paths, {"a.ts": 3, "node_modules": 0})

    def test_working_tree_before_the_first_commit(self):
        root = Path(tempfile.mkdtemp(prefix="route-"))
        self.addCleanup(shutil.rmtree, root)
        git(root, "init", "-q", "-b", "main")
        (root / "a.ts").write_text(lines(3), encoding="utf-8")
        (root / "b.ts").write_text(lines(2), encoding="utf-8")
        git(root, "add", "b.ts")
        facts = R.facts_from_git(root, "working-tree", None, CFG)
        self.assertEqual(sorted((f["path"], f["additions"]) for f in facts["files"]), [("a.ts", 3), ("b.ts", 2)])

    def test_working_tree_pathspec(self):
        root = repo_with({"a.ts": lines(1), "b.ts": lines(1)}, {})
        (root / "a.ts").write_text(lines(4), encoding="utf-8")
        (root / "b.ts").write_text(lines(9), encoding="utf-8")
        (root / "c.ts").write_text(lines(9), encoding="utf-8")
        facts = R.facts_from_git(root, "working-tree", None, CFG, ["a.ts"])
        self.assertEqual([(f["path"], f["additions"]) for f in facts["files"]], [("a.ts", 3)])
        out = subprocess.run([sys.executable, str(SCRIPT), "--lenses", str(REPO / "core" / "lenses"), "--working-tree", "--line", "--", "a.ts"],
                             cwd=root, check=True, capture_output=True, text=True).stdout
        self.assertIn("3 meaningful lines", out)

    def test_pathspec_needs_a_git_mode(self):
        proc = subprocess.run([sys.executable, str(SCRIPT), "--lenses", str(REPO / "core" / "lenses"), "--numstat", "-", "--", "a.ts"],
                              input="1\t0\ta.ts\n", capture_output=True, text=True)
        self.assertEqual(proc.returncode, 2)
        self.assertIn("pathspec", proc.stderr)

    def test_pnpm_column_zero_items_and_comments(self):
        manifest = "# workspaces\npackages:\n- apps/*  # apps\n# libs next\n- 'libs/*'\n"
        result = run_base(repo_with({"pnpm-workspace.yaml": manifest, **pkgs("apps/site", "libs/ui")}, {
            "apps/site/a.ts": lines(5), "libs/ui/b.ts": lines(5)}))
        self.assertEqual(result["systems"], ["apps/site", "libs/ui"])

    def test_go_work_trailing_comment(self):
        manifest = "go 1.22\n\nuse (\n\t./svc/api // main\n\t./svc/worker\n)\n"
        result = run_base(repo_with({"go.work": manifest, "svc/api/go.mod": "module a\n",
                                     "svc/worker/go.mod": "module w\n"}, {
            "svc/api/main.go": lines(5), "svc/worker/main.go": lines(5)}))
        self.assertEqual(result["systems"], ["svc/api", "svc/worker"])

    def test_working_tree_runs_no_hook(self):
        root = repo_with({}, {})
        hook = root / ".git" / "hooks" / "post-index-change"
        hook.write_text("#!/bin/sh\ntouch \"$(git rev-parse --show-toplevel)/HOOK-RAN\"\n", encoding="utf-8")
        hook.chmod(0o755)
        (root / "new.ts").write_text(lines(3), encoding="utf-8")
        R.facts_from_git(root, "working-tree", None, CFG)
        self.assertFalse((root / "HOOK-RAN").exists())

    def test_working_tree_writes_no_object(self):
        root = repo_with({}, {})
        (root / "new.ts").write_text("a body no other test writes\n", encoding="utf-8")
        def loose():
            return sorted(p for p in (root / ".git" / "objects").rglob("*") if p.is_file())
        before = loose()
        facts = R.facts_from_git(root, "working-tree", None, CFG)
        self.assertEqual([f["path"] for f in facts["files"]], ["new.ts"])
        self.assertEqual(loose(), before)

    def test_pathspec_is_relative_to_the_caller(self):
        root = repo_with({}, {})
        (root / "a.ts").write_text(lines(1), encoding="utf-8")
        (root / "sub").mkdir()
        (root / "sub" / "a.ts").write_text(lines(200), encoding="utf-8")
        git(root, "add", "-A")
        for mode in ("staged", "working-tree"):
            with self.subTest(mode=mode):
                facts = R.facts_from_git(root / "sub", mode, None, CFG, ["a.ts"])
                self.assertEqual([(f["path"], f["additions"]) for f in facts["files"]], [("sub/a.ts", 200)])
        facts = R.facts_from_git(root / "sub", "staged", None, CFG, [":(top)a.ts"])
        self.assertEqual([f["path"] for f in facts["files"]], ["a.ts"])
        for spec in (":(literal)a.ts", ":(glob)*.ts"):
            with self.subTest(spec=spec):
                facts = R.facts_from_git(root / "sub", "working-tree", None, CFG, [spec])
                self.assertEqual([f["path"] for f in facts["files"]], ["sub/a.ts"])

    def test_diff_relative_config_is_ignored(self):
        root = repo_with({}, {})
        git(root, "config", "diff.relative", "true")
        (root / "auth").mkdir()
        (root / "auth" / "a.ts").write_text(lines(2), encoding="utf-8")
        (root / "other").mkdir()
        (root / "other" / "b.ts").write_text(lines(2), encoding="utf-8")
        git(root, "add", "-A")
        for mode in ("staged", "working-tree"):
            with self.subTest(mode=mode):
                facts = R.facts_from_git(root / "auth", mode, None, CFG)
                self.assertEqual(sorted(f["path"] for f in facts["files"]), ["auth/a.ts", "other/b.ts"])

    def test_alternates_from_the_environment_are_kept(self):
        src = repo_with({}, {"a.ts": lines(3)})
        head = subprocess.run(["git", "rev-parse", "HEAD"], cwd=src, capture_output=True, text=True).stdout.strip()
        root = Path(tempfile.mkdtemp(prefix="route-alt-"))
        git(root, "init", "-q")
        env = {"GIT_ALTERNATE_OBJECT_DIRECTORIES": str(src / ".git" / "objects")}
        old = {k: os.environ.get(k) for k in env}
        os.environ.update(env)
        try:
            git(root, "update-ref", "HEAD", head)
            git(root, "checkout", "-q", "HEAD", "--", ".")
            (root / "new.ts").write_text("export const n = 1\n", encoding="utf-8")
            facts = R.facts_from_git(root, "working-tree", None, CFG)
        finally:
            for k, v in old.items():
                os.environ.pop(k) if v is None else os.environ.__setitem__(k, v)
        self.assertEqual([f["path"] for f in facts["files"]], ["new.ts"])

    def test_dirty_submodule_is_kept(self):
        inner = repo_with({"auth/x.ts": lines(2)}, {})
        root = repo_with({}, {})
        git(root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", str(inner), "auth")
        git(root, "commit", "-q", "-m", "add submodule")
        (root / "auth" / "auth" / "x.ts").write_text(lines(5), encoding="utf-8")
        facts = R.facts_from_git(root, "working-tree", None, CFG)
        self.assertEqual([(f["path"], f["additions"]) for f in facts["files"]], [("auth", 0)])
        self.assertIn("auth", R.route(facts, LENSES, CFG)["signals"])

    def test_staged(self):
        root = repo_with({}, {})
        (root / "a.ts").write_text(lines(3), encoding="utf-8")
        (root / "b.ts").write_text(lines(4), encoding="utf-8")
        git(root, "add", "a.ts")
        facts = R.facts_from_git(root, "staged", None, CFG)
        self.assertEqual([f["path"] for f in facts["files"]], ["a.ts"])

    def test_cli_line(self):
        root = repo_with({}, {"src/auth/session.ts": lines(6)})
        out = subprocess.run([sys.executable, str(SCRIPT), "--lenses", str(REPO / "core" / "lenses"), "--base", "main", "--line"],
                             cwd=root, check=True, capture_output=True, text=True).stdout
        self.assertEqual(out.strip(),
                         "routing (report only): depth=standard; "
                         "lenses=correctness (required), security (path, signal auth); "
                         "signals=auth; 6 meaningful lines in 1 system; "
                         "wide reach=unknown; risk=medium (auth); risk rules=none")

    def test_cli_facts_json(self):
        fx = fixtures()[0]
        with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False) as fh:
            json.dump(fixture_facts(fx), fh)
        out = subprocess.run([sys.executable, str(SCRIPT), "--lenses", str(REPO / "core" / "lenses"), "--facts", fh.name],
                             check=True, capture_output=True, text=True).stdout
        self.assertEqual(json.loads(out)["depth"], "quick")

    def test_cli_numstat_stdin(self):
        root = repo_with({"package.json": json.dumps({"workspaces": ["packages/*"]}),
                          **pkgs("packages/api")}, {})
        tsv = "3\t1\tpackages/api/src/auth/login.ts\n0\t0\tassets/logo.png\n"
        out = subprocess.run([sys.executable, str(SCRIPT), "--lenses", str(REPO / "core" / "lenses"), "--numstat", "-"], input=tsv,
                             cwd=root, check=True, capture_output=True, text=True).stdout
        result = json.loads(out)
        self.assertEqual(result["systems"], ["assets", "packages/api"])
        self.assertEqual(result["meaningfulLines"], 4)
        self.assertIn("auth", result["signals"])

    def test_cli_needs_a_lens_folder(self):
        # The caller names the lenses in effect, so a flavor in the environment changes no result.
        proc = subprocess.run([sys.executable, str(SCRIPT), "--facts", "-"], input="{}", capture_output=True, text=True,
                              env={**os.environ, "GADFLY_OVERLAY": str(REPO)})
        self.assertEqual(proc.returncode, 2)
        self.assertIn("--lenses", proc.stderr)

    def test_numstat_bad_line_fails(self):
        with self.assertRaises(R.RouteError):
            R.parse_tsv("3 1 a.ts\n")

    def test_bad_base_fails_loudly(self):
        root = repo_with({}, {"a.ts": lines(1)})
        proc = subprocess.run([sys.executable, str(SCRIPT), "--lenses", str(REPO / "core" / "lenses"), "--base", "nope", "--line"],
                              cwd=root, capture_output=True, text=True)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("nope", proc.stderr)


class TestLensFrontmatter(unittest.TestCase):
    def test_lens_fields_parse(self):
        security = next(lens for lens in LENSES if lens["id"] == "security")
        self.assertTrue(security["path_patterns"])
        self.assertIn("auth", security["risk_signals"])

    def lens(self, body):
        d = Path(tempfile.mkdtemp(prefix="lens-"))
        (d / "x.md").write_text(f"---\nname: X\n{body}\n---\n", encoding="utf-8")
        return d

    def test_inline_list_with_trailing_comment(self):
        lenses = R.load_lenses([self.lens("risk-signals: [auth]  # sensitive")])
        self.assertEqual(lenses[0]["risk_signals"], ["auth"])

    def test_empty_min_depth_is_unset(self):
        lenses = R.load_lenses([self.lens("min-depth:")])
        self.assertIsNone(lenses[0]["min_depth"])

    def test_scalar_routing_field_fails(self):
        with self.assertRaises(R.RouteError) as ctx:
            R.load_lenses([self.lens("risk-signals: auth")])
        self.assertIn("risk-signals", str(ctx.exception))

    def test_bad_regex_fails(self):
        d = Path(tempfile.mkdtemp(prefix="lens-"))
        (d / "bad.md").write_text("---\nname: Bad\npath-patterns:\n  - '(unclosed'\n---\n", encoding="utf-8")
        with self.assertRaises(R.RouteError) as ctx:
            R.load_lenses([d])
        self.assertIn("bad.md", str(ctx.exception))


class TestGlobLimits(unittest.TestCase):
    """The reviewed repository supplies the workspace globs, so a bad one must fail as a RouteError."""

    def assert_rejected(self, glob):
        with self.assertRaises(R.RouteError) as ctx:
            R.glob_matcher(glob)
        self.assertIn(repr(glob), str(ctx.exception))

    def test_bad_class_range(self):
        self.assert_rejected("packages/[z-a]")

    def test_empty_negated_class(self):
        self.assert_rejected("packages/[!]x]")

    def test_glob_over_the_length_cap(self):
        self.assert_rejected("p" * (R.MAX_GLOB_LENGTH + 1))

    def test_glob_at_the_length_cap_compiles(self):
        self.assertTrue(R.glob_matcher("p" * R.MAX_GLOB_LENGTH).match("p" * R.MAX_GLOB_LENGTH))

    def test_many_wildcards_still_match(self):
        m = R.glob_matcher("products/*/apps/*/packages/*/plugins/*")
        self.assertTrue(m.match("products/p/apps/a/packages/k/plugins/z"))
        self.assertFalse(m.match("products/p/apps/a/packages/k/plugins"))

    def test_globstar_stops_at_a_newline(self):
        self.assertFalse(R.glob_matcher("packages/a**b").match("packages/a\nb"))
        self.assertTrue(R.glob_matcher("packages/a**b").match("packages/a/x/b"))

    def test_hostile_globs_match_in_linear_time(self):
        # A backtracking regex takes hours on each of these.
        cases = [
            ("**/" * 60 + "x", "/".join(["a"] * 2000)),
            ("a" + "**a" * 60 + "b", "a" * 4000),
            ("a" + "*a" * 60 + "b", "a" * 4000),
        ]
        for glob, path in cases:
            with self.subTest(glob=glob[:12]):
                start = time.perf_counter()
                self.assertFalse(R.glob_matcher(glob).match(path))
                self.assertLess(time.perf_counter() - start, 2)

    def test_cli_names_the_bad_glob_and_still_routes(self):
        manifest = json.dumps({"workspaces": ["packages/[z-a]"]})
        root = repo_with({"package.json": manifest}, {"a.ts": lines(1)})
        proc = subprocess.run([sys.executable, str(SCRIPT), "--lenses", str(REPO / "core" / "lenses"), "--base", "main", "--line"],
                              cwd=root, capture_output=True, text=True)
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertIn("packages/[z-a]", proc.stderr)
        self.assertIn("routing (report only)", proc.stdout)


if __name__ == "__main__":
    unittest.main()
