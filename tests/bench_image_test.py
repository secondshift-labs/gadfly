"""bench/image: the image pins its base and Claude Code, and build.sh tags only a committed Dockerfile."""
import json
import os
import re
import shutil
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
IMAGE = REPO / "bench" / "image"
DOCKERFILE = (IMAGE / "Dockerfile").read_text()


class TestPins(unittest.TestCase):
    def test_the_base_is_pinned_by_digest(self):
        self.assertRegex(DOCKERFILE, r"(?m)^FROM python:3\.12[^\s@]*@sha256:[0-9a-f]{64}$")

    def test_claude_code_is_one_exact_version_with_a_checksum_per_arch(self):
        self.assertRegex(DOCKERFILE, r"(?m)^ARG CLAUDE_VERSION=\d+\.\d+\.\d+$")
        for arch in ("ARM64", "X64"):
            self.assertRegex(DOCKERFILE, rf"(?m)^ARG CLAUDE_SHA256_LINUX_{arch}=[0-9a-f]{{64}}$")
        self.assertIn("sha256sum -c", DOCKERFILE)

    def test_the_autoupdater_and_the_connectors_are_off(self):
        self.assertRegex(DOCKERFILE, r"DISABLE_AUTOUPDATER=1")
        self.assertRegex(DOCKERFILE, r"ENABLE_CLAUDEAI_MCP_SERVERS=false")

    def test_it_runs_as_uid_1000_with_git_and_jq(self):
        self.assertRegex(DOCKERFILE, r"useradd [^\n]*--uid 1000")
        self.assertRegex(DOCKERFILE, r"(?m)^USER bench$")
        self.assertRegex(DOCKERFILE, r"install -y --no-install-recommends git jq")


FAKE_DOCKER = """#!/bin/sh
echo "$@" >> "$DOCKER_LOG"
"""


class TestBuild(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.repo = self.tmp / "gadfly"
        shutil.copytree(IMAGE, self.repo / "bench" / "image")
        git = ["git", "-C", str(self.repo), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.hooksPath=/dev/null"]
        subprocess.run(["git", "init", "-q", str(self.repo)], check=True)
        subprocess.run(git + ["add", "-A"], check=True)
        subprocess.run(git + ["commit", "-q", "-m", "x"], check=True)
        self.sha = subprocess.run(git + ["rev-parse", "--short=12", "HEAD"], capture_output=True, text=True,
                                  check=True).stdout.strip()
        self.docker = self.tmp / "docker"
        self.docker.write_text(FAKE_DOCKER)
        self.docker.chmod(self.docker.stat().st_mode | stat.S_IEXEC)
        self.log = self.tmp / "docker.log"

    def build(self):
        return subprocess.run([str(self.repo / "bench" / "image" / "build.sh")], capture_output=True, text=True,
                              env={**os.environ, "GADFLY_BENCH_DOCKER": str(self.docker),
                                   "DOCKER_LOG": str(self.log)}, timeout=60)

    def test_tags_the_image_with_the_commit(self):
        p = self.build()
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(p.stdout.strip(), f"gadfly-bench:{self.sha}")
        self.assertEqual(self.log.read_text().split(),
                         ["build", "-t", f"gadfly-bench:{self.sha}", str(self.repo / "bench" / "image")])

    def test_refuses_an_uncommitted_dockerfile(self):
        with (self.repo / "bench" / "image" / "Dockerfile").open("a") as f:
            f.write("# edit\n")
        p = self.build()
        self.assertEqual(p.returncode, 1, p.stderr)
        self.assertIn("uncommitted changes", p.stderr)
        self.assertFalse(self.log.exists())


if __name__ == "__main__":
    unittest.main()
