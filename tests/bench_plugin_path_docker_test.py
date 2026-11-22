"""Which folder a bench arm loads gadfly from, checked with the real claude in the agent image.

A session loads gadfly from the folder that plugins/known_marketplaces.json names. It rewrites
that record from settings.json during its own startup, so the first session after the settings
name a new rev can load the old one, even while its init event names the new folder. These tests
pin that `login.sh --plugin-only` makes the first session load the new rev, for the Claude Code
version the image carries.

They need GADFLY_DOCKER_TESTS=1, a Docker daemon, and the agent image (BENCH_IMAGE, default
gadfly-bench:<HEAD sha12>). `mise run check` skips them. No folder is logged in and the container
has no network, so claude stops with "Not logged in" after the init event and spends no quota.

    GADFLY_DOCKER_TESTS=1 python3 -m unittest tests.bench_plugin_path_docker_test -v
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(REPO / "bench"))
import config  # noqa: E402


def image():
    if os.environ.get("BENCH_IMAGE"):
        return os.environ["BENCH_IMAGE"]
    sha = subprocess.run(["git", "-C", str(REPO), "rev-parse", "--short=12", "HEAD"],
                         capture_output=True, text=True, check=True).stdout.strip()
    return f"gadfly-bench:{sha}"


def image_ready():
    if os.environ.get("GADFLY_DOCKER_TESTS") != "1" or shutil.which("docker") is None:
        return False
    return subprocess.run(["docker", "image", "inspect", image()], capture_output=True, timeout=60).returncode == 0


@unittest.skipUnless(image_ready(), "set GADFLY_DOCKER_TESTS=1 with a running Docker daemon and the agent image built")
class PluginPathDockerTest(unittest.TestCase):
    def setUp(self):
        # Resolved, so the paths in the init event match the paths the settings hold.
        self.tmp = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.rev_a = self.plugin_copy("rev-a")
        self.rev_b = self.plugin_copy("rev-b")
        # Both copies carry one plugin version, like v3.3.0 and 88bcb77. Only the skill set tells them apart.
        probe = self.rev_b / "skills" / "zz-probe"
        probe.mkdir()
        (probe / "SKILL.md").write_text("---\nname: zz-probe\ndescription: present only in rev B\n---\nprobe\n")
        (self.tmp / "work").mkdir()

    def plugin_copy(self, name):
        root = self.tmp / name
        for part in (".claude-plugin", "skills"):
            shutil.copytree(REPO / part, root / part)
        return root

    def in_image(self, cfg, *argv):
        return subprocess.run(
            ["docker", "run", "--rm", "--init", "--pull", "never", "--network", "none",
             "--mount", f"type=bind,src={self.tmp},dst={self.tmp}",
             "-e", f"CLAUDE_CONFIG_DIR={cfg}", "-w", str(self.tmp / "work"), image(), *argv],
            capture_output=True, text=True, timeout=180)

    def point_settings_at(self, cfg, root):
        cfg.mkdir(exist_ok=True)
        settings = config.settings_for("plugin-at-rev", str(root))
        (cfg / "settings.json").write_text(json.dumps(settings, indent=2) + "\n")

    def gadfly_at_init(self, cfg):
        p = self.in_image(cfg, "claude", "-p", "--output-format", "stream-json", "--verbose", "hi")
        for line in p.stdout.splitlines():
            event = json.loads(line)
            if event.get("subtype") == "init":
                self.assertEqual(event.get("apiKeySource"), "none")
                paths = [x["path"] for x in event.get("plugins", []) if x.get("name") == "gadfly"]
                skills = sorted(s for s in event.get("skills", []) if s.startswith("gadfly:"))
                return paths, skills
        self.fail(f"no init event; stdout={p.stdout[-2000:]!r} stderr={p.stderr[-2000:]!r}")

    def assert_loads_rev_b(self, cfg):
        paths, skills = self.gadfly_at_init(cfg)
        self.assertEqual(paths, [str(self.rev_b)])
        self.assertIn("gadfly:zz-probe", skills)

    def register(self, cfg, root):
        for argv in (("marketplace", "add", str(root)), ("install", "gadfly@gadfly")):
            p = self.in_image(cfg, "claude", "plugin", *argv)
            self.assertEqual(p.returncode, 0, p.stdout + p.stderr)

    def test_registering_the_new_rev_makes_the_first_session_load_it(self):
        cfg = self.tmp / "cfg-installed"
        cfg.mkdir()
        self.register(cfg, self.rev_a)
        cache = cfg / "plugins" / "cache" / "gadfly" / "gadfly"
        (version,) = [d.name for d in cache.iterdir()]
        self.assertFalse((cache / version / "skills" / "zz-probe").exists())
        self.point_settings_at(cfg, self.rev_b)
        self.register(cfg, self.rev_b)
        record = json.loads((cfg / "plugins" / "known_marketplaces.json").read_text())
        self.assertEqual(record["gadfly"]["installLocation"], str(self.rev_b))
        self.assert_loads_rev_b(cfg)

    def test_a_folder_with_no_install_record_loads_the_rev_its_settings_name(self):
        cfg = self.tmp / "cfg-fresh"
        self.point_settings_at(cfg, self.rev_b)
        self.assertFalse((cfg / "plugins").exists())
        self.assert_loads_rev_b(cfg)


if __name__ == "__main__":
    unittest.main()
