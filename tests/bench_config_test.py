import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
CONFIG = REPO / "bench" / "config.py"


class ConfigCase(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.home = self.tmp / "home"
        self.home.mkdir()

    def folder(self, name="cfg", login=True):
        d = self.tmp / name
        d.mkdir(exist_ok=True)
        if login:
            (d / ".credentials.json").write_text("{}")
        return d

    def config(self, *args, **env):
        return subprocess.run([sys.executable, str(CONFIG), *args], capture_output=True, text=True,
                              env={**os.environ, "HOME": str(self.home), **env}, timeout=60)

    def build(self, d, kind, *extra):
        return self.config("build", "--dir", str(d), "--kind", kind, *extra)

    def settings(self, d):
        return json.loads((d / "settings.json").read_text())


class TestBuild(ConfigCase):
    def test_two_checkouts_leave_one_directory(self):
        d = self.folder()
        for root in (self.tmp / "one", self.tmp / "two"):
            p = self.build(d, "plugin-from-checkout", "--plugin-root", str(root))
            self.assertEqual(p.returncode, 0, p.stderr)
        two = str(self.tmp / "two")
        self.assertEqual(self.settings(d), {
            "extraKnownMarketplaces": {"gadfly": {"source": {"source": "directory", "path": two}}},
            "enabledPlugins": {"gadfly@gadfly": True},
            "permissions": {"additionalDirectories": [two],
                            "allow": [f"Bash(python3 {two}/core/scripts/route.py:*)",
                                      "Bash(gadfly skills get gadfly-review-local)",
                                      "Bash(gadfly method resolve:*)"]},
        })

    def test_settings_are_written_whole(self):
        d = self.folder()
        (d / "settings.json").write_text(json.dumps({
            "extraKnownMarketplaces": {"gadfly-bench": {"source": {"source": "directory", "path": "/old"}}},
            "enabledPlugins": {"gadfly@gadfly-bench": True, "x@other": True},
            "permissions": {"additionalDirectories": ["/old"]}, "env": {"FOO": "1"}}))
        p = self.build(d, "plugin-at-rev", "--plugin-root", str(self.tmp / "rev"))
        self.assertEqual(p.returncode, 0, p.stderr)
        s = self.settings(d)
        self.assertEqual(set(s), {"extraKnownMarketplaces", "enabledPlugins", "permissions"})
        self.assertEqual(list(s["extraKnownMarketplaces"]), ["gadfly"])
        self.assertEqual(s["enabledPlugins"], {"gadfly@gadfly": True})
        self.assertEqual(s["permissions"]["additionalDirectories"], [str(self.tmp / "rev")])

    def test_judge_and_skill_folder_name_no_plugin_and_no_directories(self):
        for kind in ("judge", "skill-folder"):
            with self.subTest(kind=kind):
                d = self.folder(kind)
                (d / "settings.json").write_text(json.dumps({"enabledPlugins": {"gadfly@gadfly": True}}))
                p = self.build(d, kind)
                self.assertEqual(p.returncode, 0, p.stderr)
                self.assertEqual(self.settings(d), {})

    def test_agents_are_removed_unless_copied_for_a_skill_folder(self):
        src = self.tmp / "agents-src"
        src.mkdir()
        (src / "reviewer.md").write_text("reviewer\n")
        for kind, extra in (("judge", ()), ("plugin-from-checkout", ("--plugin-root", "/g"))):
            with self.subTest(kind=kind):
                d = self.folder(kind)
                (d / "agents").mkdir()
                (d / "agents" / "stale.md").write_text("x")
                p = self.build(d, kind, *extra)
                self.assertEqual(p.returncode, 0, p.stderr)
                self.assertFalse((d / "agents").exists())
        d = self.folder("skill")
        (d / "agents").mkdir()
        (d / "agents" / "stale.md").write_text("x")
        p = self.build(d, "skill-folder", "--agents-from", str(src))
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(sorted(f.name for f in (d / "agents").iterdir()), ["reviewer.md"])

    def test_the_login_and_the_plugin_record_are_kept(self):
        d = self.folder()
        (d / "plugins").mkdir()
        (d / "plugins" / "installed_plugins.json").write_text("{}")
        p = self.build(d, "plugin-from-checkout", "--plugin-root", "/g")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertTrue((d / ".credentials.json").is_file())
        self.assertTrue((d / "plugins" / "installed_plugins.json").is_file())

    def test_a_folder_with_no_login_is_refused(self):
        d = self.folder(login=False)
        p = self.build(d, "judge")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("no login", p.stderr)
        self.assertIn(f"CLAUDE_CONFIG_DIR={d} claude", p.stderr)
        self.assertIn("mise run bench:login", p.stderr)
        self.assertFalse((d / "settings.json").exists())

    def test_the_primary_config_folder_is_refused(self):
        primary = self.home / ".claude"
        primary.mkdir()
        (primary / ".credentials.json").write_text("{}")
        (self.tmp / "link").symlink_to(primary)
        for d in (primary, self.tmp / "link"):
            with self.subTest(d=d):
                p = self.build(d, "judge")
                self.assertEqual(p.returncode, 2, p.stderr)
                self.assertIn("primary Claude config folder", p.stderr)
        self.assertFalse((primary / "settings.json").exists())

    def test_bad_arguments_are_refused(self):
        d = self.folder()
        for args, message in ((("plugin-at-rev",), "needs --plugin-root"),
                              (("judge", "--plugin-root", "/g"), "takes no --plugin-root"),
                              (("plugin-from-checkout", "--plugin-root", "/g", "--agents-from", "/a"),
                               "--agents-from is for skill-folder"),
                              (("plugin-from-checkout", "--plugin-root", "relative"), "absolute")):
            with self.subTest(args=args):
                p = self.build(d, *args)
                self.assertEqual(p.returncode, 2, p.stderr)
                self.assertIn(message, p.stderr)


class TestExportRev(ConfigCase):
    def setUp(self):
        super().setUp()
        self.repo = self.tmp / "gadfly"
        self.git = ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@t",
                    "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(self.repo)], check=True)
        (self.repo / "core").mkdir()
        (self.repo / "core" / "a.md").write_text("one\n")
        subprocess.run(self.git + ["add", "-A"], check=True)
        subprocess.run(self.git + ["commit", "-q", "-m", "one"], check=True)
        self.sha = subprocess.run(self.git + ["rev-parse", "HEAD"], capture_output=True, text=True,
                                  check=True).stdout.strip()
        (self.repo / "core" / "a.md").write_text("two\n")
        subprocess.run(self.git + ["commit", "-qam", "two"], check=True)

    def export(self, rev):
        return self.config("export-rev", "--rev", rev, "--gadfly-dir", str(self.repo),
                           "--out-root", str(self.tmp / "rev-src"))

    def test_exports_the_rev_once_and_prints_its_folder(self):
        p = self.export(self.sha[:7])
        self.assertEqual(p.returncode, 0, p.stderr)
        out = Path(p.stdout.strip())
        self.assertEqual(out, self.tmp / "rev-src" / self.sha[:12])
        self.assertEqual((out / "core" / "a.md").read_text(), "one\n")
        (out / "core" / "a.md").write_text("kept\n")
        p = self.export(self.sha)
        self.assertEqual((p.returncode, p.stdout.strip()), (0, str(out)), p.stderr)
        self.assertEqual((out / "core" / "a.md").read_text(), "kept\n")
        self.assertEqual([f.name for f in (self.tmp / "rev-src").iterdir()], [self.sha[:12]])

    def test_an_unknown_rev_fails_with_its_name(self):
        p = self.export("no-such-rev")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("no-such-rev", p.stderr)
        self.assertFalse((self.tmp / "rev-src").exists())


if __name__ == "__main__":
    unittest.main()
