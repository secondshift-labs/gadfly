#!/usr/bin/env python3
"""Offline checks of the isolated-review process contract."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[1]


def line(s):
    if not s.startswith('PASS') or os.environ.get('GADFLY_TEST_VERBOSE'):
        print(s)


def module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


runner = module('review_agent', ROOT / 'harnesses/codex/review-agent.py')


class Runtime(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name)

    def args(self, role='reviewer'):
        brief = self.base / 'brief.md'
        brief.write_text('Check price.py with the Python checklist.')
        return argparse.Namespace(role=role, root=ROOT, cwd=self.base,
                                  prompt=brief, output=self.base / 'output')

    def test_runner_explicit_models_and_contract(self):
        (self.base / '.ssh').mkdir()
        with patch.dict(os.environ, {'HOME': str(self.base)}):
            reviewer, brief = runner.prepare(self.args())
            verifier, verification = runner.prepare(self.args('verifier'))
        self.assertNotEqual(reviewer[reviewer.index('--model') + 1], verifier[verifier.index('--model') + 1])
        self.assertIn('approval_policy="never"', reviewer)
        self.assertIn('default_permissions="gadfly-review"', reviewer)
        self.assertNotIn('--sandbox', reviewer)
        self.assertIn('Do not spawn agents', brief)
        self.assertIn('## Process', brief)
        self.assertIn('try to refute', verification)
        self.assertNotIn('model: sonnet', verification)
        self.assertTrue(any(str(self.base / '.ss') in a for a in reviewer))

    def test_runner_linux_denies_parent_dirs_of_file_rules(self):
        for d in ('.aws', '.kube', '.docker', '.config/gh'):
            (self.base / d).mkdir(parents=True)
        with patch.dict(os.environ, {'HOME': str(self.base)}), patch.object(runner.sys, 'platform', 'linux'):
            cmd, _ = runner.prepare(self.args())
        profile = next(a for a in cmd if a.startswith('permissions='))
        for d in ('.aws', '.kube', '.docker', '.config/gh'):
            self.assertIn(f'"{self.base / d}"="deny"', profile)
        self.assertNotIn(f'"{self.base}"="deny"', profile)

    def test_runner_refuses_legacy_project_override(self):
        config = self.base / '.codex/config.toml'
        config.parent.mkdir()
        config.write_text('sandbox_mode="danger-full-access"\n')
        with self.assertRaisesRegex(ValueError, 'legacy sandbox_mode'):
            runner.prepare(self.args())

    def test_job_failure_keeps_diagnostics_and_does_not_overwrite(self):
        repo = self.base / 'repo'
        repo.mkdir()
        subprocess.run(['git', 'init', '-q', str(repo)], check=True)
        binary = self.base / 'bin'
        binary.mkdir()
        fake = binary / 'codex'
        fake.write_text('#!/bin/sh\ncat >/dev/null\necho provider-unavailable >&2\nexit 7\n')
        fake.chmod(0o755)
        brief = self.base / 'brief.md'
        brief.write_text('Review the change.')
        output = self.base / 'job'
        command = [sys.executable, str(ROOT / 'harnesses/codex/review-agent.py'), '--role', 'reviewer',
                   '--root', str(ROOT), '--cwd', str(repo),
                   '--prompt', str(brief), '--output', str(output)]
        env = os.environ | {'HOME': str(self.base), 'PATH': str(binary) + ':' + os.environ['PATH']}
        result = subprocess.run(command, env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 1)
        self.assertEqual(json.loads((output / 'status.json').read_text())['state'], 'failed')
        self.assertIn('provider-unavailable', (output / 'stderr.log').read_text())
        before = (output / 'request.md').read_bytes()
        result = subprocess.run(command, env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 1)
        self.assertEqual((output / 'request.md').read_bytes(), before)

    def test_runner_codebase_reviewer_role(self):
        (self.base / '.ssh').mkdir()
        with patch.dict(os.environ, {'HOME': str(self.base)}):
            cmd, prompt = runner.prepare(self.args('codebase-reviewer'))
        self.assertEqual(cmd[cmd.index('--model') + 1], 'gpt-6-astra')
        self.assertIn('You are a codebase reviewer', prompt)

    def test_runner_codebase_reviewer_model_differs_from_verifier(self):
        tmp_root = self.base / 'root'
        (tmp_root / 'harnesses/codex').mkdir(parents=True)
        (tmp_root / 'agents').mkdir()
        (tmp_root / 'harnesses/codex/models.toml').write_text(
            '[reviewer]\nmodel = "gpt-6-astra"\nmodel_reasoning_effort = "high"\n\n'
            '[verifier]\nmodel = "gpt-shared"\nmodel_reasoning_effort = "high"\n\n'
            '[codebase-reviewer]\nmodel = "gpt-shared"\nmodel_reasoning_effort = "high"\n'
        )
        (tmp_root / 'harnesses/codex/permissions.json').write_text('{"deny": []}')
        for role in ('reviewer', 'verifier', 'codebase-reviewer'):
            (tmp_root / 'agents' / f'{role}.md').write_text(f'---\nname: {role}\n---\n\nContract body.\n')
        brief = self.base / 'brief.md'
        brief.write_text('Brief.')
        args = argparse.Namespace(role='codebase-reviewer', root=tmp_root, cwd=self.base,
                                  prompt=brief, output=self.base / 'output')
        with self.assertRaisesRegex(ValueError, 'codebase-reviewer and verifier models must differ'):
            runner.prepare(args)


class Result(unittest.TextTestResult):
    def addSuccess(self, test):
        super().addSuccess(test)
        line(f'PASS  {test.id()}')


if __name__ == '__main__':
    result = unittest.TextTestRunner(resultclass=Result, verbosity=0).run(
        unittest.defaultTestLoader.loadTestsFromTestCase(Runtime))
    print(f'codex-runtime: {result.testsRun - len(result.failures) - len(result.errors)}/{result.testsRun} passing')
    sys.exit(not result.wasSuccessful())
