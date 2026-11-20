#!/usr/bin/env python3
"""Control pairs for core/scripts/route.py: a change that routing should catch, beside a lookalike it should not.

Each pair builds two small git repositories and routes each change with no model call.
A pair marked model-only is one that paths cannot show. The script routes it quick, and
core/references/routing.md leaves the raise to the model. These tests pin that limit, so
that a later change to it is a deliberate one.
"""
import json
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import route_test as T  # noqa: E402

R, CFG, LENSES, lines = T.R, T.CFG, T.LENSES, T.lines


def route(base, change, deletes=()):
    root = T.repo_with(base, change)
    if deletes:
        T.git(root, "rm", "-q", *deletes)
        T.git(root, "commit", "-q", "-m", "delete")
    result = R.route(R.facts_from_git(root, "base", "main", CFG), LENSES, CFG)
    return result["depth"], {lens["id"] for lens in result["lenses"]}, set(result["signals"])


class TestControlPairs(unittest.TestCase):
    def test_auth(self):
        self.assertEqual(route({}, {"src/auth/session.ts": lines(6)}),
                         ("standard", {"correctness", "security", "simplicity"}, {"auth"}))
        for path in ("src/author.ts", "src/tokenizer.ts"):
            self.assertEqual(route({}, {path: lines(6)}), ("quick", {"correctness", "simplicity"}, set()), path)

    def test_public_contract(self):
        depth, lenses, signals = route({}, {"api/openapi.yaml": lines(4)})
        self.assertEqual((depth, signals), ("standard", {"public-contract"}))
        self.assertLessEqual({"security", "architecture"}, lenses)
        self.assertEqual(route({}, {"src/internal/types.ts": lines(4)}), ("quick", {"correctness", "simplicity"}, set()))

    def test_shared_type_is_model_only(self):
        ws = {"package.json": json.dumps({"workspaces": ["packages/*"]}),
              **T.pkgs("packages/contracts", "packages/api", "packages/web"),
              "packages/api/use.ts": "import {R} from 'contracts'\n",
              "packages/web/use.ts": "import {R} from 'contracts'\n"}
        self.assertEqual(route(ws, {"packages/contracts/src/result.ts": lines(2)})[0], "quick")

    def test_migration(self):
        depth, _, signals = route({}, {"db/migrations/0042_add_col.sql": lines(3)})
        self.assertEqual((depth, signals), ("standard", {"data-migrations"}))
        self.assertEqual(route({}, {"src/migrate-copy.ts": lines(5)}), ("quick", {"correctness", "simplicity"}, set()))

    def test_doc_about_a_risk_area_still_fires(self):
        # A known false positive, kept on purpose: a docs exemption would also silence real
        # source under docs/ and Markdown that ships as source, such as a skill file. A
        # false positive costs depth; a false negative costs the risk review.
        for path, signal in (("docs/migration-guide.md", "data-migrations"),
                             ("migrations/README.md", "data-migrations"),
                             ("skills/auth/SKILL.md", "auth")):
            depth, _, signals = route({}, {path: lines(30)})
            self.assertEqual((depth, signals), ("standard", {signal}), path)

    def test_deletion_is_model_only(self):
        used = route({"src/api.ts": lines(20), "src/caller.ts": "import {f} from './api'\n"}, {},
                     deletes=["src/api.ts"])
        dead = route({"src/unused.ts": lines(18)}, {}, deletes=["src/unused.ts"])
        self.assertEqual(used, ("quick", {"correctness", "simplicity"}, set()))
        self.assertEqual(dead, ("quick", {"correctness", "simplicity"}, set()))

    def test_generated(self):
        depth, _, signals = route({}, {"api/generated/messages.proto": lines(30)})
        self.assertEqual((depth, signals), ("standard", {"public-contract"}))
        self.assertEqual(route({}, {"src/generated/table.ts": lines(900), "src/labels.json": lines(10)}),
                         ("quick", {"correctness", "simplicity"}, set()))

    def test_user_interface(self):
        self.assertEqual(route({}, {"src/components/Dialog.tsx": lines(8)}),
                         ("standard", {"correctness", "accessibility", "simplicity"}, set()))
        self.assertEqual(route({}, {"src/util/format.ts": lines(8)}), ("quick", {"correctness", "simplicity"}, set()))


if __name__ == "__main__":
    unittest.main()
