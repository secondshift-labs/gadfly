#!/usr/bin/env python3
"""The frontmatter reader of scripts/check_package.py against the cases of tests/fixtures/frontmatter.json.

internal/flavor reads the same file in its own test, with the Go reader. So the two readers give one value
for every plain key of every case, which is what a flavor's top file and an override's record hold.
"""
import importlib.util
import json
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SCRIPT = ROOT / "scripts" / "check_package.py"
CASES = ROOT / "tests" / "fixtures" / "frontmatter.json"


def load_module():
    spec = importlib.util.spec_from_file_location("check_package", SCRIPT)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


MOD = load_module()


class FrontmatterParity(unittest.TestCase):
    def test_each_case_gives_its_plain_values(self):
        cases = json.loads(CASES.read_text())["cases"]
        self.assertTrue(cases)
        for case in cases:
            with self.subTest(case["about"]):
                parsed = MOD.parse_frontmatter(case["text"])
                self.assertEqual(parsed is not None, case["has"])
                for key, value in case["plain"].items():
                    self.assertEqual(parsed.get(key), value)


if __name__ == "__main__":
    unittest.main()
