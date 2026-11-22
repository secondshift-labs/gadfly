#!/usr/bin/env python3
"""Tests for scripts/check_package.py.

Each rule gets a failing and a passing fixture (temp dir trees).
Deny-list entries each get a true-hit line and a clean line.
Skill-rules cases port the relevant cases from dotclaude's test-skill-rules.py.
"""
import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent.parent / "scripts" / "check_package.py"


def load_module():
    spec = importlib.util.spec_from_file_location("check_package", SCRIPT)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


MOD = load_module()


# ── fixture helpers ───────────────────────────────────────────────────────────

def tmp():
    return Path(tempfile.mkdtemp(prefix="chkpkg-"))


def write(root, rel, content):
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(content, encoding="utf-8")
    return p


RELEASE_CONFIG = {"packages": {".": {"extra-files": [
    {"type": "json", "path": "package.json", "jsonpath": "$.version"},
    {"type": "json", "path": ".claude-plugin/plugin.json", "jsonpath": "$.version"},
    {"type": "json", "path": ".codex-plugin/plugin.json", "jsonpath": "$.version"},
    {"type": "generic", "path": "skills/*/SKILL.md", "glob": True},
]}}}


def minimal_tree(root, skill_version="3.0.0"):
    """Write the minimum valid package skeleton."""
    write(root, "package.json", f'{{"name":"gadfly","version":"{skill_version}"}}\n')
    write(root, ".claude-plugin/plugin.json", f'{{"name":"gadfly","version":"{skill_version}"}}\n')
    write(root, ".codex-plugin/plugin.json", f'{{"name":"gadfly","version":"{skill_version}"}}\n')
    write(root, ".release-please-manifest.json", f'{{".": "{skill_version}"}}\n')
    write(root, "release-please-config.json", json.dumps(RELEASE_CONFIG) + "\n")
    write(root, "harnesses/codex/runtime.md",
          "---\nharness: codex\nagent-adapters: none\n---\n\n# Codex\n")
    write(root, "harnesses/claude/runtime.md",
          "---\nharness: claude\nagent-adapters: none\n---\n\n# Claude\n")


def skill_md(root, name, description="A short description.", body="Body.\n",
             version="3.0.0", extra_fm=""):
    content = (
        f"---\nname: {name}\nversion: {version} # x-release-please-version\n"
        f"{extra_fm}"
        f"description: >-\n  {description}\n---\n\n# {name}\n\n{body}"
    )
    write(root, f"skills/{name}/SKILL.md", content)


def run(root):
    """Run the checker against root; return (exit_code, stdout_lines)."""
    import io, contextlib
    out = io.StringIO()
    with contextlib.redirect_stdout(out):
        code = MOD.main.__wrapped__(root) if hasattr(MOD.main, "__wrapped__") else _run_main(root)
    return code, out.getvalue().splitlines()


def _run_main(root):
    """Call main() with --root root by patching sys.argv."""
    import sys as _sys
    old = _sys.argv
    _sys.argv = ["check_package.py", "--root", str(root)]
    try:
        import io, contextlib
        code = None
        try:
            code = MOD.main()
        except SystemExit as e:
            code = e.code
        return code if code is not None else 0
    finally:
        _sys.argv = old


def failures_for(root):
    """Return list of failure tuples from running all checks."""
    fails = []
    deny = MOD.load_deny_patterns(root)
    MOD.check_paths(root, fails)
    MOD.check_frontmatter(root, fails)
    MOD.check_slot_link(root, fails)
    MOD.check_adapters(root, fails)
    MOD.check_deny(root, fails)
    MOD.check_cap(root, fails)
    MOD.check_version(root, fails)
    MOD.check_skill_rules(root, deny, fails)
    MOD.check_resolve_grant(root, fails)
    return fails


def rule_fails(root, rule):
    return [f for f in failures_for(root) if f[2] == rule]


class TestResults(unittest.TestCase):
    """The bench ledger and its view: no work names, and the view matches the ledger."""

    def _root(self, ledger="", view=None):
        import shutil
        r = tmp()
        repo = Path(__file__).resolve().parent.parent
        shutil.copy(str(repo / "scripts" / "deny-strings.txt"), str(write(r, "scripts/deny-strings.txt", "")))
        shutil.copy(str(repo / "bench" / "results.py"), str(write(r, "bench/results.py", "")))
        write(r, "bench/cases.txt", "cal-com-10600\n")
        write(r, "bench/results.jsonl", ledger)
        if view is None:
            spec = importlib.util.spec_from_file_location("results", r / "bench" / "results.py")
            results = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(results)
            view = results.render(results.load_ledger(r / "bench" / "results.jsonl"))
        write(r, "bench/RESULTS.md", view)
        return r

    def _fails(self, root):
        fails = []
        MOD.check_results(root, fails)
        return fails

    def test_a_current_view_passes(self):
        self.assertEqual(self._fails(self._root()), [])

    def test_a_stale_view_fails(self):
        fails = self._fails(self._root(view="# hand edited\n"))
        self.assertEqual([f[2] for f in fails], ["results"])
        self.assertIn("results.py render", fails[0][3])

    def test_a_work_name_in_the_ledger_fails(self):
        r = self._root()
        write(r, "bench/results.jsonl", '{"notes": "seen on core-platform"}\n')
        fails = self._fails(r)
        self.assertIn(("bench/results.jsonl", 1, "deny"), [f[:3] for f in fails])

    def test_a_work_name_in_the_view_fails(self):
        r = self._root()
        write(r, "bench/RESULTS.md", (r / "bench" / "RESULTS.md").read_text() + "traackr\n")
        self.assertIn("deny", [f[2] for f in self._fails(r)])

    def test_no_ledger_is_no_failure(self):
        self.assertEqual(self._fails(tmp()), [])


# ── rule 1: paths ─────────────────────────────────────────────────────────────

class TestPaths(unittest.TestCase):
    def test_missing_core_path_fails(self):
        r = tmp()
        minimal_tree(r)
        skill_md(r, "alpha")
        # Reference a core path that doesn't exist
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `core/references/nonexistent.md` now.\n")
        fails = rule_fails(r, "paths")
        self.assertTrue(any("nonexistent.md" in f[3] for f in fails), fails)

    def test_existing_core_path_passes(self):
        r = tmp()
        minimal_tree(r)
        skill_md(r, "alpha")
        write(r, "core/references/real.md", "# real\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `core/references/real.md` now.\n")
        fails = rule_fails(r, "paths")
        self.assertFalse(any("real.md" in f[3] for f in fails), fails)

    def test_skill_sibling_ref_missing_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `references/guide.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertTrue(any("guide.md" in f[3] for f in fails), fails)

    def test_skill_sibling_ref_exists_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/references/guide.md", "# guide\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `references/guide.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertFalse(any("guide.md" in f[3] for f in fails), fails)

    def test_placeholder_path_checks_prefix_only(self):
        """A path with <agent> in it checks only up to the folder before it."""
        r = tmp()
        minimal_tree(r)
        # agents/ exists (empty dir is fine — we check prefix)
        (r / "agents").mkdir(exist_ok=True)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `agents/<agent>.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertFalse(any("<agent>" in f[3] for f in fails), fails)

    def test_skill_dir_shared_path_errors(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `${CLAUDE_SKILL_DIR}/shared/something.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertTrue(any("shared/" in f[3] for f in fails), fails)

    def test_fenced_paths_skipped(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Example:\n\n```\nRead `core/references/no-exist.md`.\n```\n")
        fails = rule_fails(r, "paths")
        self.assertFalse(any("no-exist.md" in f[3] for f in fails), fails)

    def test_slot_file_paths_not_checked(self):
        """Slot files describe the repo under review; their agent/path examples must not be checked."""
        r = tmp()
        minimal_tree(r)
        # A checklist referencing agents/README.md (like skill.md does) must not trigger rule 1
        write(r, "core/checklists/example.md",
              "---\napplies-to:\n  - \"*.md\"\n---\n\n"
              "Agent MUST exist as `agents/x.md`. Verify against `agents/README.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertFalse(fails, fails)


# ── rule 2: frontmatter ───────────────────────────────────────────────────────

class TestFrontmatter(unittest.TestCase):
    def test_lens_missing_fields_fails(self):
        r = tmp()
        minimal_tree(r)
        # Lens missing 'when' and 'required'
        write(r, "core/lenses/style.md", "---\nname: Style\nmodel-tier: default\n---\n\n# Style\n")
        fails = rule_fails(r, "frontmatter")
        self.assertTrue(any("when" in f[3] for f in fails), fails)

    def test_lens_valid_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md",
              "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n---\n\n# Style\n")
        fails = rule_fails(r, "frontmatter")
        self.assertFalse(fails, fails)

    def test_lens_bad_model_tier_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md",
              "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: turbo\n---\n\n# Style\n")
        fails = rule_fails(r, "frontmatter")
        self.assertTrue(any("model-tier" in f[3] for f in fails), fails)

    LENS_HEAD = "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n"
    ROUTING = '{"riskSignals": {"auth": {}, "deployment": {}}}\n'

    def lens_with(self, extra, routing=True):
        r = tmp()
        minimal_tree(r)
        if routing:
            write(r, "core/scripts/routing.json", self.ROUTING)
        write(r, "core/lenses/style.md", self.LENS_HEAD + extra + "---\n\n# Style\n")
        return rule_fails(r, "frontmatter")

    def test_lens_routing_fields_valid_pass(self):
        fails = self.lens_with("path-patterns:\n  - '(^|/)auth/'\n  - '\\.tsx$'\n"
                               "risk-signals: [auth, deployment]\nmin-depth: standard\n")
        self.assertFalse(fails, fails)

    def test_lens_bad_path_regex_fails(self):
        fails = self.lens_with("path-patterns:\n  - '(unclosed'\n")
        self.assertTrue(any("not a valid regex" in f[3] for f in fails), fails)

    def test_lens_bad_regex_after_comment_fails(self):
        fails = self.lens_with("path-patterns:\n  # a comment\n\n  - '(unclosed'\n")
        self.assertTrue(any("not a valid regex" in f[3] for f in fails), fails)

    def test_lens_path_patterns_scalar_fails(self):
        fails = self.lens_with("path-patterns: auth\n")
        self.assertTrue(any("non-empty list" in f[3] for f in fails), fails)

    def test_lens_unknown_risk_signal_fails(self):
        fails = self.lens_with("risk-signals: [auth, billing]\n")
        self.assertTrue(any("'billing'" in f[3] for f in fails), fails)

    def test_lens_risk_signals_without_routing_fails(self):
        fails = self.lens_with("risk-signals: [auth]\n", routing=False)
        self.assertTrue(any("missing" in f[3] for f in fails), fails)

    def test_lens_bad_min_depth_fails(self):
        fails = self.lens_with("min-depth: light\n")
        self.assertTrue(any("min-depth" in f[3] for f in fails), fails)

    def test_checklist_missing_applies_to_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/checklists/rust.md", "---\n# no applies-to\n---\n\n# Rust\n")
        fails = rule_fails(r, "frontmatter")
        self.assertTrue(any("applies-to" in f[3] for f in fails), fails)

    def test_checklist_valid_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/checklists/rust.md",
              "---\napplies-to:\n  - \"*.rs\"\n---\n\n# Rust\n")
        fails = rule_fails(r, "frontmatter")
        self.assertFalse(fails, fails)

    def test_recon_missing_skills_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n# alpha\n")
        write(r, "core/recon/axis.md", "---\nwhen: always\n---\n\n# axis\n")
        fails = rule_fails(r, "frontmatter")
        self.assertTrue(any("skills" in f[3] for f in fails), fails)

    def test_recon_valid_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n# alpha\n")
        write(r, "core/recon/axis.md",
              "---\nskills: [alpha]\nwhen: always\n---\n\n# axis\n")
        fails = rule_fails(r, "frontmatter")
        self.assertFalse(fails, fails)

    def test_absent_slot_folder_fine(self):
        """A missing core/grounding/ is not a failure."""
        r = tmp()
        minimal_tree(r)
        # No core/grounding/ at all
        fails = rule_fails(r, "frontmatter")
        self.assertFalse(fails, fails)


# ── rule 3: slot-link ─────────────────────────────────────────────────────────

class TestSlotLink(unittest.TestCase):
    def test_link_to_slot_file_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md",
              "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n---\n\n# Style\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "See [style lens](core/lenses/style.md).\n")
        fails = rule_fails(r, "slot-link")
        self.assertTrue(fails, fails)

    def test_link_to_slot_folder_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md",
              "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n---\n\n# Style\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Lenses live in `core/lenses/`.\n")
        fails = rule_fails(r, "slot-link")
        self.assertFalse(fails, fails)

    def test_placeholder_path_to_slot_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md",
              "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n---\n\n# Style\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "See `core/lenses/<name>.md`.\n")
        fails = rule_fails(r, "slot-link")
        self.assertFalse(fails, fails)

    def test_slot_file_linking_itself_ok(self):
        """A slot file may reference its own path without triggering the rule."""
        r = tmp()
        minimal_tree(r)
        # checklist file links to a different checklist — the slot file IS being scanned
        write(r, "core/checklists/node.md",
              "---\napplies-to:\n  - \"*.js\"\n---\n\n# Node\n\nSee also `core/checklists/node.md`.\n")
        fails = rule_fails(r, "slot-link")
        # slot-link skips the file when it IS the slot file
        self.assertFalse(fails, fails)


# ── rule 4: adapters ──────────────────────────────────────────────────────────

class TestAdapters(unittest.TestCase):
    def test_missing_agent_adapters_frontmatter_fails(self):
        r = tmp()
        minimal_tree(r)
        # Overwrite claude runtime without agent-adapters
        write(r, "harnesses/claude/runtime.md", "---\nharness: claude\n---\n\n# Claude\n")
        fails = rule_fails(r, "adapters")
        self.assertTrue(any("agent-adapters" in f[3] for f in fails), fails)

    def test_agent_adapters_none_passes(self):
        r = tmp()
        minimal_tree(r)
        fails = rule_fails(r, "adapters")
        self.assertFalse(fails, fails)

    def test_missing_pi_adapter_for_agent_fails(self):
        r = tmp()
        minimal_tree(r)
        # Pi harness with pattern, but no adapter files
        write(r, "harnesses/pi/runtime.md",
              "---\nharness: pi\nagent-adapters: harnesses/pi/agents/<agent>.md\n---\n\n# Pi\n")
        write(r, "agents/reviewer.md",
              "---\nname: reviewer\n---\n\n# reviewer\n")
        # No harnesses/pi/agents/reviewer.md
        fails = rule_fails(r, "adapters")
        self.assertTrue(any("reviewer" in f[3] for f in fails), fails)

    def test_pi_adapter_exists_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "harnesses/pi/runtime.md",
              "---\nharness: pi\nagent-adapters: harnesses/pi/agents/<agent>.md\n---\n\n# Pi\n")
        write(r, "agents/reviewer.md",
              "---\nname: reviewer\n---\n\n# reviewer\n")
        write(r, "harnesses/pi/agents/reviewer.md",
              "---\nname: reviewer\npackage: gadfly\n---\n\nRead the contract.\n")
        fails = rule_fails(r, "adapters")
        self.assertFalse(fails, fails)


# ── rule 5: deny ─────────────────────────────────────────────────────────────

class TestDeny(unittest.TestCase):
    def _deny_hit(self, text, expected_hit=True):
        r = tmp()
        # Need deny-strings.txt in the fixture
        import shutil
        shutil.copy(
            str(Path(__file__).resolve().parent.parent / "scripts" / "deny-strings.txt"),
            str(write(r, "scripts/deny-strings.txt", "")),
        )
        write(r, "skills/alpha/SKILL.md",
              f"---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n{text}\n")
        fails = rule_fails(r, "deny")
        if expected_hit:
            self.assertTrue(fails, f"expected deny hit for: {text!r}")
        else:
            self.assertFalse(fails, f"expected no deny hit for: {text!r}, got: {fails}")

    def setUp(self):
        # Copy the real deny-strings.txt into each test's fixture root
        self.deny_src = Path(__file__).resolve().parent.parent / "scripts" / "deny-strings.txt"

    def _root_with_deny(self):
        r = tmp()
        import shutil
        dest = r / "scripts" / "deny-strings.txt"
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(str(self.deny_src), str(dest))
        return r

    def _check(self, text, expected_hit):
        r = self._root_with_deny()
        write(r, "skills/alpha/check.md", text + "\n")
        fails = rule_fails(r, "deny")
        if expected_hit:
            self.assertTrue(fails, f"expected deny hit for: {text!r}")
        else:
            self.assertFalse(fails, f"expected no deny hit for: {text!r}, got: {fails}")

    # \btraackr\b
    def test_traackr_hit(self):
        self._check("The traackr platform.", True)

    def test_traackr_clean(self):
        self._check("The tracking platform.", False)

    # \bdotclaude\b
    def test_dotclaude_hit(self):
        self._check("See dotclaude for details.", True)

    def test_dotclaude_clean(self):
        self._check("See the upstream repository.", False)

    # \btype40\b
    def test_type40_hit(self):
        self._check("Run type40 install.", True)

    def test_type40_clean(self):
        self._check("Run the installer.", False)

    # The retired harness name is refused in bench/ and tests/ too, where the other names are not.
    def test_type40_in_bench_hit(self):
        r = self._root_with_deny()
        write(r, "bench/run.sh", "type40 run\n")
        self.assertTrue(rule_fails(r, "deny"))

    def test_type40_in_tests_hit(self):
        r = self._root_with_deny()
        write(r, "tests/bench_test.py", "type40 run\n")
        self.assertTrue(rule_fails(r, "deny"))

    def test_type40_in_the_deny_tests_clean(self):
        r = self._root_with_deny()
        write(r, "tests/check_package_test.py", "type40 run\n")
        self.assertFalse(rule_fails(r, "deny"))

    def test_other_names_in_bench_clean(self):
        r = self._root_with_deny()
        write(r, "bench/run.sh", "DOTCLAUDE_REVIEWED=1\n")
        self.assertFalse(rule_fails(r, "deny"))

    # application-platform
    def test_application_platform_hit(self):
        self._check("The application-platform module.", True)

    def test_application_platform_clean(self):
        self._check("The application module.", False)

    # \bcore-platform\b
    def test_core_platform_hit(self):
        self._check("The core-platform service.", True)

    def test_core_platform_clean(self):
        self._check("The core service.", False)

    # \bdata-platform\b
    def test_data_platform_hit(self):
        self._check("The data-platform service.", True)

    def test_data_platform_clean(self):
        self._check("The data service.", False)

    # \b(ECO|PROM|PLAT)-[0-9]+
    def test_work_ticket_key_hit(self):
        self._check("Measured on PROM-1.", True)
        self._check("See ECO-2 and PLAT-3.", True)

    def test_work_ticket_key_clean(self):
        self._check("Measured on ABC-296, an economy of PLATforms, PSR-4.", False)

    # \bhive\b
    def test_hive_hit(self):
        self._check("Query the hive service.", True)

    def test_hive_clean(self):
        self._check("Query the archive service.", False)

    # mcp__hive
    def test_mcp_hive_hit(self):
        self._check("Call mcp__hive__list_components.", True)

    def test_mcp_hive_clean(self):
        self._check("Call the list-components tool.", False)

    # /Users/
    def test_users_path_hit(self):
        self._check("Path: /Users/someone/projects", True)

    def test_users_path_clean(self):
        self._check("Path: ~/projects", False)

    # ledger\.py
    def test_ledger_py_hit(self):
        self._check("Run ledger.py to record.", True)

    def test_ledger_py_clean(self):
        self._check("Run the ledger tool to record.", False)

    # \bErik\b
    def test_erik_hit(self):
        self._check("Author: Erik", True)

    def test_erik_clean(self):
        self._check("Author: the engineer", False)

    # \bHaris\b
    def test_haris_hit(self):
        self._check("Author: Haris", True)

    def test_haris_clean(self):
        self._check("Author: the engineer", False)

    # pickup — slash form
    def test_pickup_slash_hit(self):
        self._check("Invoke /pickup to start.", True)

    def test_pickup_slash_clean(self):
        # /pickups does NOT match (longer path word)
        self._check("No /pickups available.", False)

    # pickup — backtick form
    def test_pickup_backtick_hit(self):
        self._check("Use `pickup` to pick up PRs.", True)

    def test_pickup_backtick_clean(self):
        # Plain prose does not hit
        self._check("Pick up the PR from the queue.", False)

    # pickup — 's form
    def test_pickup_apostrophe_hit(self):
        self._check("See pickup's output.", True)

    # implement — slash form
    def test_implement_slash_hit(self):
        self._check("Run /implement for the task.", True)

    def test_implement_slash_clean(self):
        # Plain prose must NOT hit
        self._check("Should implement this feature.", False)

    # implement — backtick form
    def test_implement_backtick_hit(self):
        self._check("Use `implement` skill.", True)

    def test_implement_backtick_clean(self):
        # 'implementation' in backticks must not match the backtick form
        self._check("See `implementation` guide.", False)

    # personal-voice
    def test_personal_voice_slash_hit(self):
        self._check("Invoke /personal-voice.", True)

    def test_personal_voice_clean(self):
        self._check("Use your personal voice in writing.", False)

    # round-table
    def test_round_table_slash_hit(self):
        self._check("Run /round-table now.", True)

    def test_round_table_clean(self):
        self._check("Gather around the round table.", False)

    def test_test_file_excluded(self):
        """Test files are excluded from the general deny scan."""
        r = self._root_with_deny()
        # Write a file inside a tests/ folder — should be excluded
        write(r, "tests/something_test.py", "# dotclaude traackr\n")
        fails = rule_fails(r, "deny")
        self.assertFalse(fails, fails)


# ── rule 6: cap ───────────────────────────────────────────────────────────────

class TestCap(unittest.TestCase):
    def _cap_root(self):
        r = tmp()
        minimal_tree(r)
        # Need a skill so the tree is valid
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n# alpha\n")
        return r

    def test_cap_under_passes(self):
        r = self._cap_root()
        write(r, "core/notes.md",
              "# notes\n\n<!-- cap: 50 -->\n\n" + " ".join(["word"] * 10) + "\n\n<!-- /cap -->\n")
        fails = rule_fails(r, "cap")
        self.assertFalse(fails, fails)

    def test_cap_over_fails(self):
        r = self._cap_root()
        write(r, "core/notes.md",
              "# notes\n\n<!-- cap: 10 -->\n\n" + " ".join(["word"] * 50) + "\n\n<!-- /cap -->\n")
        fails = rule_fails(r, "cap")
        self.assertTrue(any("50 words" in f[3] and "10-word cap" in f[3] for f in fails), fails)

    def test_cap_unclosed_fails(self):
        r = self._cap_root()
        write(r, "core/notes.md",
              "# notes\n\n<!-- cap: 50 -->\n\nword word word\n")
        fails = rule_fails(r, "cap")
        self.assertTrue(any("never closed" in f[3] for f in fails), fails)

    def test_cap_orphan_close_fails(self):
        r = self._cap_root()
        write(r, "core/notes.md",
              "# notes\n\nword word\n\n<!-- /cap -->\n")
        fails = rule_fails(r, "cap")
        self.assertTrue(any("never opened" in f[3] for f in fails), fails)

    def test_cap_non_integer_fails(self):
        r = self._cap_root()
        write(r, "core/notes.md",
              "# notes\n\n<!-- cap: six -->\n\nword word\n\n<!-- /cap -->\n")
        fails = rule_fails(r, "cap")
        self.assertTrue(any("not a whole number" in f[3] for f in fails), fails)

    def test_cap_in_fence_is_example(self):
        r = self._cap_root()
        write(r, "core/notes.md",
              "# notes\n\n```markdown\n<!-- cap: 5 -->\n"
              + " ".join(["word"] * 80)
              + "\n<!-- /cap -->\n```\n")
        fails = rule_fails(r, "cap")
        self.assertFalse(fails, fails)

    def test_cap_nearmiss_inline_fails(self):
        r = self._cap_root()
        write(r, "core/notes.md",
              "# notes\n\ntext <!-- cap: 50 --> more\n")
        fails = rule_fails(r, "cap")
        self.assertTrue(any("reads as a cap marker" in f[3] for f in fails), fails)

    def test_cap_absent_passes(self):
        r = self._cap_root()
        write(r, "core/notes.md", "# notes\n\nOrdinary prose.\n")
        fails = rule_fails(r, "cap")
        self.assertFalse(fails, fails)


# ── rule 7: version ───────────────────────────────────────────────────────────

class TestVersion(unittest.TestCase):
    def test_all_match_passes(self):
        r = tmp()
        minimal_tree(r)
        skill_md(r, "alpha", version="3.0.0")
        fails = rule_fails(r, "version")
        self.assertFalse(fails, fails)

    def test_skill_version_mismatch_fails(self):
        r = tmp()
        minimal_tree(r)  # writes 3.0.0 everywhere
        # Write skill with different version
        skill_md(r, "alpha", version="1.0.0")
        fails = rule_fails(r, "version")
        self.assertTrue(fails, fails)
        self.assertTrue(any("mismatch" in f[3] for f in fails), fails)

    def test_plugin_json_mismatch_fails(self):
        r = tmp()
        minimal_tree(r)
        # Overwrite .claude-plugin/plugin.json with different version
        write(r, ".claude-plugin/plugin.json", '{"name":"gadfly","version":"99.0.0"}\n')
        fails = rule_fails(r, "version")
        self.assertTrue(fails, fails)

    def test_skill_version_without_marker_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n# alpha\n")
        fails = rule_fails(r, "version")
        self.assertTrue(any("x-release-please-version" in f[3] for f in fails), fails)

    def test_manifest_mismatch_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, ".release-please-manifest.json", '{".": "3.0.1"}\n')
        fails = rule_fails(r, "version")
        self.assertTrue(any("mismatch" in f[3] for f in fails), fails)

    def test_missing_manifest_fails(self):
        r = tmp()
        minimal_tree(r)
        (r / ".release-please-manifest.json").unlink()
        fails = rule_fails(r, "version")
        self.assertTrue(any(".release-please-manifest.json" in f[3] for f in fails), fails)

    def test_manifest_without_version_fails(self):
        for text in ('{}\n', '{".": null}\n', '{".": "three"}\n'):
            r = tmp()
            minimal_tree(r)
            write(r, ".release-please-manifest.json", text)
            fails = rule_fails(r, "version")
            self.assertTrue(any(".release-please-manifest.json" in f[3] for f in fails), (text, fails))

    def test_versioned_file_missing_from_release_config_fails(self):
        r = tmp()
        minimal_tree(r)
        skill_md(r, "alpha")
        config = json.loads(json.dumps(RELEASE_CONFIG))
        config["packages"]["."]["extra-files"] = config["packages"]["."]["extra-files"][:3]
        write(r, "release-please-config.json", json.dumps(config))
        fails = rule_fails(r, "version")
        self.assertTrue(any("skills/alpha/SKILL.md is versioned" in f[3] for f in fails), fails)

    def test_json_extra_file_needs_version_jsonpath(self):
        r = tmp()
        minimal_tree(r)
        config = json.loads(json.dumps(RELEASE_CONFIG))
        config["packages"]["."]["extra-files"][0]["jsonpath"] = "$.name"
        write(r, "release-please-config.json", json.dumps(config))
        fails = rule_fails(r, "version")
        self.assertTrue(any("package.json is versioned" in f[3] for f in fails), fails)

    def test_case_sensitive_skill_md_name(self):
        """core/checklists/skill.md must NOT be counted as a SKILL.md."""
        r = tmp()
        minimal_tree(r)
        # skill.md (lowercase) with different version — should not trigger version rule
        write(r, "core/checklists/skill.md",
              "---\napplies-to:\n  - \"*.md\"\nversion: 0.0.1\n---\n\n# skill\n")
        fails = rule_fails(r, "version")
        self.assertFalse(fails, fails)


# ── rule 8: skill-rules ───────────────────────────────────────────────────────

class TestSkillRules(unittest.TestCase):
    def _deny(self, r):
        import shutil
        dest = r / "scripts" / "deny-strings.txt"
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(
            str(Path(__file__).resolve().parent.parent / "scripts" / "deny-strings.txt"),
            str(dest),
        )

    def _fails(self, r):
        deny = MOD.load_deny_patterns(r)
        fails = []
        MOD.check_skill_rules(r, deny, fails)
        return fails

    def test_literal_description_fails(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: |\n  Line one.\n  Line two.\n---\n\n# alpha\n")
        fails = self._fails(r)
        self.assertTrue(any("literal" in f[3] for f in fails), fails)

    def test_folded_description_passes(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha")
        fails = self._fails(r)
        self.assertFalse(fails, fails)

    def test_description_over_cap_fails(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", description=" ".join(["word"] * 250))
        fails = self._fails(r)
        self.assertTrue(any("over the" in f[3] and "cap" in f[3] for f in fails), fails)

    def test_description_at_cap_passes(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", description=" ".join(["word"] * 100))
        fails = self._fails(r)
        self.assertFalse(fails, fails)

    def test_fork_with_fanout_and_consume_fails(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", extra_fm="context: fork\n",
                 body="Spawn three reviewer agents.\n\nAfter the agents return, merge their findings.\n")
        fails = self._fails(r)
        self.assertTrue(any("context: fork" in f[3] for f in fails), fails)

    def test_fork_single_agent_frontmatter_passes(self):
        """A fork that delegates entirely via agent: frontmatter is legal."""
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", extra_fm="context: fork\nagent: reviewer\n",
                 body="Delegates entirely to one agent via frontmatter.\n")
        fails = self._fails(r)
        self.assertFalse(fails, fails)

    def test_missing_trailing_newline_fails(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        # Write without trailing newline
        p = write(r, "skills/alpha/SKILL.md",
                  "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n# alpha\n\nNo newline.")
        p.write_bytes(p.read_bytes())  # already no newline
        fails = self._fails(r)
        self.assertTrue(any("does not end with a newline" in f[3] for f in fails), fails)

    def test_trailing_newline_passes(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha")
        fails = self._fails(r)
        self.assertFalse(fails, fails)

    def test_emoji_in_body_fails(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", body="Ship it \U0001F680 now.\n")
        fails = self._fails(r)
        self.assertTrue(any("emoji" in f[3] for f in fails), fails)

    # A skill's text is in its guide, skill-guides/<name>.md, and its SKILL.md is a stub. The rules read both files.

    def test_emoji_in_a_guide_fails_and_names_the_guide(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", body="Run the guide.\n")
        write(r, "skill-guides/alpha.md", "---\nname: alpha\ndescription: Do a thing\n---\n\n# alpha\n\nShip it \U0001F680 now.\n")
        fails = self._fails(r)
        self.assertEqual([(f[0], f[1]) for f in fails if "emoji" in f[3]], [("skill-guides/alpha.md", 8)], fails)

    def test_a_guide_without_a_trailing_newline_fails(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", body="Run the guide.\n")
        write(r, "skill-guides/alpha.md", "---\nname: alpha\ndescription: Do a thing\n---\n\n# alpha\n\nNo newline.")
        fails = self._fails(r)
        self.assertTrue(any(f[0] == "skill-guides/alpha.md" and "does not end with a newline" in f[3] for f in fails), fails)

    def test_a_fork_in_the_stub_with_fanout_in_the_guide_fails(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", extra_fm="context: fork\n", body="Run the guide.\n")
        write(r, "skill-guides/alpha.md", "---\nname: alpha\ndescription: Do a thing\n---\n\n# alpha\n\n"
              "Spawn three reviewer agents.\n\nAfter the agents return, merge their findings.\n")
        fails = self._fails(r)
        self.assertTrue(any("context: fork" in f[3] for f in fails), fails)

    def test_a_clean_guide_passes(self):
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", body="Run the guide.\n")
        write(r, "skill-guides/alpha.md", "---\nname: alpha\ndescription: Do a thing\n---\n\n# alpha\n\n"
              "Spawn three reviewer agents.\n\nAfter the agents return, merge their findings.\n")
        fails = self._fails(r)
        self.assertFalse(fails, fails)

    def test_a_guide_names_its_skills_files_by_a_path_under_the_skills_folder(self):
        """references/ and scripts/ in a guide resolve against skills/<name>/, as they do in a SKILL.md."""
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", body="Run the guide.\n")
        write(r, "skills/alpha/references/notes.md", "Notes.\n")
        guide = "---\nname: alpha\nsummary: Do a thing\ndescription: x\n---\n\n# alpha\n\nRead [the notes](references/{}).\n"
        write(r, "skill-guides/alpha.md", guide.format("notes.md"))
        fails = []
        MOD.check_paths(r, fails)
        self.assertFalse(fails, fails)
        write(r, "skill-guides/alpha.md", guide.format("gone.md"))
        fails = []
        MOD.check_paths(r, fails)
        self.assertTrue(any(f[0] == "skill-guides/alpha.md" and "path not found: references/gone.md" in f[3] for f in fails), fails)

    def test_typographic_marks_pass(self):
        """Dingbats and check marks in prose are not emoji."""
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", body="Ran lint ✓, ran tests ✓. Arrows → and stars ★.\n")
        fails = self._fails(r)
        self.assertFalse(fails, fails)

    def test_emoji_in_code_span_passes(self):
        """An emoji inside a code span is quoted material, not an authored emoji."""
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", body="Do not output `\U0001F680` glyphs.\n")
        fails = self._fails(r)
        self.assertFalse(fails, fails)

    def test_home_skill_in_description_fails(self):
        """A description that names a home skill by its slash form is rejected."""
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", description="Like /pickup but for local reviews.")
        fails = self._fails(r)
        self.assertTrue(any("home skill" in f[3] for f in fails), fails)

    def test_plain_prose_home_skill_word_passes(self):
        """'should implement this' in a description does not hit the home-skill check."""
        r = tmp()
        minimal_tree(r)
        self._deny(r)
        skill_md(r, "alpha", description="Helps teams implement this workflow well.")
        fails = self._fails(r)
        self.assertFalse(fails, fails)


# ── regressions from the cross-vendor review ─────────────────────────────────

LENS_OK = "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n---\n\n"


class TestReviewRegressions(unittest.TestCase):
    def test_slot_file_missing_root_path_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md", LENS_OK + "Read `<root>/core/references/missing.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertTrue(any("missing.md" in f[3] for f in fails), fails)

    def test_slot_file_repo_example_path_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/checklists/skill.md",
              "---\napplies-to:\n  - \"SKILL.md\"\n---\n\nAn agent MUST exist as `agents/x.md`; see `agents/README.md`.\n")
        self.assertFalse(rule_fails(r, "paths"))

    def test_slot_file_naming_another_slot_file_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/a.md", LENS_OK + "See [b](b.md) and `<root>/core/lenses/b.md`.\n")
        write(r, "core/lenses/b.md", LENS_OK + "Body.\n")
        fails = rule_fails(r, "slot-link")
        self.assertEqual(len(fails), 2, fails)

    def test_slot_file_naming_itself_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/a.md", LENS_OK + "This file, `<root>/core/lenses/a.md`.\n")
        self.assertFalse(rule_fails(r, "slot-link"))

    def test_empty_lens_fields_fail(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md", "---\nname:\nwhen:\nrequired:\nmodel-tier:\n---\n\nBody.\n")
        fails = rule_fails(r, "frontmatter")
        for field in ("name", "when", "required", "model-tier"):
            self.assertTrue(any(f"'{field}'" in f[3] for f in fails), (field, fails))

    def test_empty_recon_when_fails(self):
        r = tmp()
        minimal_tree(r)
        skill_md(r, "alpha")
        write(r, "core/recon/x.md", "---\nskills: [alpha]\nwhen: \"\"\n---\n\nBody.\n")
        self.assertTrue(any("'when'" in f[3] for f in rule_fails(r, "frontmatter")))

    def test_manifest_without_version_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, ".claude-plugin/plugin.json", "{}\n")
        fails = rule_fails(r, "version")
        self.assertTrue(any(".claude-plugin/plugin.json" in f[0] for f in fails), fails)

    def test_skill_without_version_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "skills/alpha/SKILL.md", "---\nname: alpha\ndescription: >-\n  A skill.\n---\n\nBody.\n")
        fails = rule_fails(r, "version")
        self.assertTrue(any("skills/alpha/SKILL.md" in f[0] for f in fails), fails)


class TestReReviewRegressions(unittest.TestCase):
    def test_lens_boolean_name_and_when_fail(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md", "---\nname: false\nwhen: false\nrequired: false\nmodel-tier: default\n---\n\nBody.\n")
        fails = rule_fails(r, "frontmatter")
        self.assertTrue(any("'name' must be text" in f[3] for f in fails), fails)
        self.assertTrue(any("'when' must be text" in f[3] for f in fails), fails)

    def test_recon_skills_must_be_names(self):
        r = tmp()
        minimal_tree(r)
        skill_md(r, "alpha")
        write(r, "core/recon/x.md", "---\nskills: [alpha]\nwhen: true\n---\n\nBody.\n")
        self.assertTrue(any("'when' must be text" in f[3] for f in rule_fails(r, "frontmatter")))

    def test_missing_package_json_fails(self):
        r = tmp()
        minimal_tree(r)
        (r / "package.json").unlink()
        fails = rule_fails(r, "version")
        self.assertTrue(any(f[0] == "package.json" and "missing version" in f[3] for f in fails), fails)

    def test_non_semver_versions_fail(self):
        r = tmp()
        minimal_tree(r, skill_version="not-a-version")
        fails = rule_fails(r, "version")
        # package.json, both plugin manifests, and the release-please manifest
        self.assertEqual(sum("not semver" in f[3] for f in fails), 4, fails)


# ── the review material's folder, <core> ──────────────────────────────────────

class TestCorePlaceholder(unittest.TestCase):
    """A skill reads the review material through <core>, which the rules read as <root>/core."""

    def test_missing_core_placeholder_path_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/references/real.md", "# real\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `<core>/references/real.md` and then `<core>/references/gone.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertTrue(any("gone.md" in f[3] for f in fails), fails)
        self.assertFalse(any("real.md" in f[3] for f in fails), fails)

    def test_a_path_through_the_core_placeholder_that_no_resolved_folder_holds_fails(self):
        # With a flavor on top, <core> is a resolved folder, which holds the slot folders and the flow steps
        # and nothing else. A script is in the plugin, under <root>/core/scripts.
        r = tmp()
        minimal_tree(r)
        write(r, "core/scripts/route.py", "print('x')\n")
        write(r, "core/EGM.md", "# core\n")
        write(r, "core/references/real.md", "# real\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Run `<core>/scripts/route.py`, read `<core>/EGM.md`, then `<core>/references/real.md`.\n")
        fails = rule_fails(r, "paths")
        self.assertEqual(len(fails), 2, fails)
        self.assertTrue(all("and nothing else" in f[3] for f in fails), fails)
        # The same files under the plugin's root are fine.
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Run `<root>/core/scripts/route.py`, and read `<core>/references/real.md`.\n")
        self.assertFalse(rule_fails(r, "paths"))

    def test_core_placeholder_path_to_a_slot_file_fails(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md",
              "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n---\n\n# Style\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Read `<core>/lenses/style.md` first.\n")
        self.assertTrue(rule_fails(r, "slot-link"))

    def test_a_slot_folder_under_the_core_placeholder_passes(self):
        r = tmp()
        minimal_tree(r)
        write(r, "core/lenses/style.md",
              "---\nname: Style\nwhen: always\nrequired: false\nmodel-tier: default\n---\n\n# Style\n")
        write(r, "skills/alpha/SKILL.md",
              "---\nname: alpha\nversion: 3.0.0\ndescription: >-\n  Fine.\n---\n\n"
              "Pass `--lenses <core>/lenses` to the script, and list `<core>/<slot>/`.\n")
        self.assertFalse(rule_fails(r, "slot-link"))
        self.assertFalse(rule_fails(r, "paths"))


# ── rule 9: resolve-grant ─────────────────────────────────────────────────────

class TestResolveGrant(unittest.TestCase):
    GRANTS = ("allowed-tools:\n  - Bash(gadfly skills get gadfly-review-pr)\n"
              "  - Bash(gadfly method resolve *)\n  - Read(~/.local/state/gadfly/resolved/**)\n")

    def _skill(self, r, tools):
        write(r, "skills/gadfly-review-pr/SKILL.md",
              "---\nname: gadfly-review-pr\nversion: 3.0.0 # x-release-please-version\n"
              f"description: >-\n  Fine.\n{tools}---\n\n# PR\n")

    def test_a_review_skill_with_both_grants_passes(self):
        r = tmp()
        minimal_tree(r)
        self._skill(r, self.GRANTS)
        self.assertFalse(rule_fails(r, "resolve-grant"))

    def test_a_review_skill_with_no_allowed_tools_fails_for_each_grant(self):
        r = tmp()
        minimal_tree(r)
        self._skill(r, "")
        fails = rule_fails(r, "resolve-grant")
        self.assertEqual(len(fails), 2, fails)
        self.assertTrue(any("Bash(gadfly method resolve *)" in f[3] for f in fails), fails)

    def test_a_review_skill_that_lacks_the_read_grant_fails(self):
        r = tmp()
        minimal_tree(r)
        self._skill(r, "allowed-tools:\n  - Bash(gadfly method resolve *)\n")
        fails = rule_fails(r, "resolve-grant")
        self.assertEqual(len(fails), 1, fails)
        self.assertIn("Read(~/.local/state/gadfly/resolved/**)", fails[0][3])

    def test_a_guide_is_held_to_the_same_rule(self):
        r = tmp()
        minimal_tree(r)
        self._skill(r, self.GRANTS)
        write(r, "skill-guides/gadfly-review-pr.md",
              "---\nname: gadfly-review-pr\nsummary: Review.\ndescription: >-\n  Fine.\n---\n\n# PR\n")
        fails = rule_fails(r, "resolve-grant")
        self.assertEqual({f[0] for f in fails}, {"skill-guides/gadfly-review-pr.md"}, fails)

    def test_another_skill_needs_no_grant(self):
        r = tmp()
        minimal_tree(r)
        skill_md(r, "gadfly-pr-queue")
        self.assertFalse(rule_fails(r, "resolve-grant"))


# ── rule 5, in the hooks and in the Go tests' recorded files ──────────────────

class TestDenyReadsHooksAndRecordedFiles(unittest.TestCase):
    def _root(self):
        import shutil
        r = tmp()
        dest = r / "scripts" / "deny-strings.txt"
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(str(Path(__file__).resolve().parent.parent / "scripts" / "deny-strings.txt"), str(dest))
        return r

    def test_a_hook_that_names_a_work_setting_fails(self):
        r = self._root()
        write(r, "hooks/deny.sh", "#!/bin/bash\n# for the traackr platform\n")
        self.assertTrue(rule_fails(r, "deny"))

    def test_a_recorded_file_that_names_a_work_setting_fails(self):
        r = self._root()
        write(r, "internal/batch/testdata/plan/plan.golden.json", '{"repo": "traackr/widget"}\n')
        fails = rule_fails(r, "deny")
        self.assertTrue(fails)
        self.assertEqual(fails[0][0], "internal/batch/testdata/plan/plan.golden.json")

    def test_a_go_file_outside_testdata_is_not_read(self):
        r = self._root()
        write(r, "internal/batch/plan.go", "// traackr\n")
        write(r, "hooks/deny.sh", "#!/bin/bash\necho ok\n")
        self.assertFalse(rule_fails(r, "deny"))


if __name__ == "__main__":
    unittest.main()
