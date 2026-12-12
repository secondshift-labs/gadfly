#!/usr/bin/env python3
"""Tests for the risk verdict: core/scripts/risk.py, and how core/scripts/route.py runs it.

The unit tests prove the rule-file reader, the glob matcher and the verdict. The git tests
build small repositories and prove where the rules are read from and which lines count.
"""
import importlib.util
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest import mock

REPO = Path(__file__).resolve().parent.parent
SCRIPTS = REPO / "core" / "scripts"
ROUTE = SCRIPTS / "route.py"


def load(name):
    sys.path.insert(0, str(SCRIPTS))
    try:
        spec = importlib.util.spec_from_file_location(name, SCRIPTS / f"{name}.py")
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        return mod
    finally:
        sys.path.remove(str(SCRIPTS))


K = load("risk")
R = load("route")
CFG = R.load_config()
LENSES = R.load_lenses([REPO / "core" / "lenses"])

RULES = """\
schema: 1
test_paths:
  - "**/test/**"
  - "**/*Test.kt"
size:
  max_lines: 1500
  max_files: 40
  basis: total
rules:
  - id: R1
    tier: high
    axis: consequence
    reason: Changes authentication or authorization code
    paths:
      - "**/security/**"
  - id: R2
    tier: high
    axis: proneness
    reason: Edits a migration that has already run
    paths:
      - "**/db/migration/**"
    added_line_patterns:
      - '\\balter\\s+table\\b'
judgement_lines:
  - id: H3
    axis: consequence
"""

RUBRIC = """\
# Risk rubric

- H3 Production database changes applied by hand
- M1 Touches shared UI components
"""


RULES_2 = """\
schema: 2
size:
  max_lines: 800
rules:
  - id: R1
    tier: high
    axis: consequence
    reason: Changes authentication or authorization code
    paths: ["**/security/**"]
  - id: M4
    tier: medium
    axis: consequence
    reason: Changes production config
    paths: ["config/prd/**"]
judgement_lines:
  - id: H3
    axis: consequence
  - id: M1
    tier: medium
    axis: proneness
"""


class TestYaml(unittest.TestCase):
    def test_schema_one_example(self):
        data = K.parse_yaml(RULES)
        self.assertEqual(data["schema"], 1)
        self.assertEqual(data["test_paths"], ["**/test/**", "**/*Test.kt"])
        self.assertEqual(data["size"], {"max_lines": 1500, "max_files": 40, "basis": "total"})
        self.assertEqual(data["rules"][1]["added_line_patterns"], ["\\balter\\s+table\\b"])
        self.assertEqual(data["judgement_lines"], [{"id": "H3", "axis": "consequence"}])

    def test_comments_and_quotes(self):
        data = K.parse_yaml("# head\na: 'x # not a comment' # a comment\nb: \"q\\\"d\"\nc: it's plain\n")
        self.assertEqual(data, {"a": "x # not a comment", "b": 'q"d', "c": "it's plain"})

    def test_list_at_key_indent_and_flow_list(self):
        data = K.parse_yaml("paths:\n- a/**\n- b\nmore: [\"c\", 'd', e]\n")
        self.assertEqual(data, {"paths": ["a/**", "b"], "more": ["c", "d", "e"]})

    def test_single_quote_escape(self):
        self.assertEqual(K.parse_yaml("a: 'it''s'\n"), {"a": "it's"})

    def test_unsupported_yaml_fails(self):
        for text in ("a: &x 1\n", "a: {b: 1}\n", "a: >\n  folded\n", "a: b\n  c\n",
                     "a: 1\na: 2\n", "\ta: 1\n", "a: \"open\n", "a: !tag x\n"):
            with self.subTest(text=text), self.assertRaises(K.RiskError):
                K.parse_yaml(text)


class TestRubric(unittest.TestCase):
    def test_ids_open_a_list_item_or_heading(self):
        text = "- H3 one\n* **M1** two\n## H9 three\nH10 four\nnot H5 here\n- H12x counts: any non-digit ends the id\n- H3 again\n"
        self.assertEqual(K.rubric_ids(text), ["H3", "M1", "H9", "H10", "H12"])

    def test_ids_open_a_plus_item_or_a_numbered_item(self):
        text = "+ H3 one\n1. **M1** two\n12) H9 three\n1.H4 has no space\n"
        self.assertEqual(K.rubric_ids(text), ["H3", "M1", "H9"])


class TestLoadRules(unittest.TestCase):
    def test_valid_rules(self):
        rules = K.load_repo_rules(RULES, RUBRIC)
        self.assertEqual([r["id"] for r in rules["rules"]], ["R1", "R2"])
        self.assertEqual(rules["judgementLines"], ["H3"])
        self.assertEqual(rules["size"], {"maxLines": 1500, "maxFiles": 40, "basis": "total"})

    def test_schema_two(self):
        rules = K.load_repo_rules(RULES_2, RUBRIC)
        self.assertEqual([(r["id"], r["tier"]) for r in rules["rules"]], [("R1", "high"), ("M4", "medium")])
        self.assertEqual(rules["size"], {"maxLines": 800, "maxFiles": 40, "basis": "excl_generated"})
        self.assertEqual(rules["judgementLines"], ["H3", "M1"])

    def test_defaults(self):
        rules = K.load_repo_rules("schema: 1\n", None)
        self.assertEqual(rules["rules"], [])
        self.assertEqual(rules["size"], {"maxLines": 1500, "maxFiles": 40, "basis": "total"})

    def test_invalid_files(self):
        rule = "rules:\n  - id: R1\n    tier: high\n    axis: consequence\n    reason: r\n    paths: [a]\n"
        cases = {
            "unknown top-level key": "schema: 1\nextra: 1\n",
            "unsupported schema": "schema: 3\n",
            "unsupported schema true": "schema: true\n",
            "must have tier high": "schema: 1\n" + rule.replace("tier: high", "tier: low"),
            "schema 1 must have tier high": "schema: 1\n" + rule.replace("tier: high", "tier: medium"),
            "schema 2 must have tier medium or high": "schema: 2\n" + rule.replace("tier: high", "tier: low"),
            "schema 2 judgement tier": "schema: 2\njudgement_lines:\n  - id: H3\n    axis: proneness\n    tier: low\n",
            "schema 2 basis": "schema: 2\nsize:\n  basis: some\n",
            "judgement line ids must be unique": "schema: 2\njudgement_lines:\n  - id: H3\n    axis: proneness\n"
                                                 "  - id: H3\n    axis: proneness\n    tier: medium\n",
            "axis": "schema: 1\n" + rule.replace("consequence", "speed"),
            "non-empty paths": "schema: 1\n" + rule.replace("paths: [a]", "paths: []"),
            "mapping in paths": "schema: 1\n" + rule.replace("paths: [a]", "paths: [include: src/**]"),
            "mapping after a glob": "schema: 1\n" + rule.replace("paths: [a]", "paths: [a, 'b', include: src/**]"),
            "bare key in paths": "schema: 1\n" + rule.replace("paths: [a]", "paths: [src/**:]"),
            "block mapping in paths": "schema: 1\n" + rule.replace("paths: [a]", "paths:\n      - include: src/**"),
            "number in paths": "schema: 1\n" + rule.replace("paths: [a]", "paths: [1]"),
            "unique": "schema: 1\n" + rule + rule[len("rules:\n"):],
            "max_lines": "schema: 1\nsize:\n  max_lines: 0\n",
            "basis": "schema: 1\nsize:\n  basis: some\n",
            "basis excl_generated": "schema: 1\nsize:\n  basis: excl_generated\n",
            "bad pattern": "schema: 1\n" + rule + "    added_line_patterns: ['(']\n",
            "not in risk.md": "schema: 1\njudgement_lines:\n  - id: H7\n    axis: proneness\n",
            "collide": "schema: 1\n" + rule + "judgement_lines:\n  - id: R1\n    axis: proneness\n",
        }
        for want, text in cases.items():
            with self.subTest(want=want), self.assertRaises(K.RiskError):
                K.load_repo_rules(text, RUBRIC)

    def test_rubric_without_ids_fails_only_for_a_judgement_line(self):
        judged = "schema: 1\njudgement_lines:\n  - id: H3\n    axis: proneness\n"
        with self.assertRaisesRegex(K.RiskError, "no H<n>/M<n> ids"):
            K.load_repo_rules(judged, "| H3 | a table |\n")
        # With no judgement line, the rules hold whatever shape the rubric has.
        rule = "rules:\n  - id: R1\n    tier: high\n    axis: consequence\n    reason: r\n    paths: [a]\n"
        rules = K.load_repo_rules("schema: 1\n" + rule, "| H3 | a table |\n")
        self.assertEqual([r["id"] for r in rules["rules"]], ["R1"])

    def test_a_judgement_line_in_a_numbered_rubric(self):
        judged = "schema: 1\njudgement_lines:\n  - id: H3\n    axis: proneness\n"
        self.assertEqual(K.load_repo_rules(judged, "1. H3 one\n2. M1 two\n")["judgementLines"], ["H3"])


class TestGlob(unittest.TestCase):
    def test_matches(self):
        cases = [
            ("**/auth/**", "auth/x.ts", True),
            ("**/auth/**", "a/b/auth/c/d.ts", True),
            ("**/auth/**", "a/authz/c.ts", False),
            ("**/*.sql", "x.sql", True),
            ("**/*.sql", "db/m/1.sql", True),
            ("*.sql", "db/1.sql", False),
            ("db/?.sql", "db/1.sql", True),
            ("db/?.sql", "db/12.sql", False),
            ("docs/policy/**", "docs/policy/risk.md", True),
            ("docs/policy/**", "docs/policy", False),
            ("a[1].txt", "a[1].txt", True),
            ("a[1].txt", "a1.txt", False),
            ("**/Jenkinsfile*", "Jenkinsfile.prod", True),
        ]
        for glob, path, want in cases:
            with self.subTest(glob=glob, path=path):
                self.assertIs(K.glob_match(glob, path), want)

    def test_long_globstar_chain_is_fast(self):
        glob = "**/" * 30 + "x"
        self.assertFalse(K.glob_match(glob, "a/" * 200 + "y"))


class TestCeilingOff(unittest.TestCase):
    def test_valid(self):
        self.assertEqual(K.load_ceiling("schema: 1\nturn_off:\n  - auth\n  - destructive-sql\n", CFG),
                         {"off": ["auth", "destructive-sql"], "tiers": {}})

    def test_tiers(self):
        text = "schema: 1\nturn_off: [auth]\ntiers:\n  deployment: high\n  destructive-sql: medium\n  size: high\n"
        self.assertEqual(K.load_ceiling(text, CFG)["tiers"],
                         {"deployment": "high", "destructive-sql": "medium", "size": "high"})

    def test_invalid_files(self):
        cases = {
            "nope": "schema: 1\nturn_off: [auth, nope]\n",
            "risk-rules": "schema: 1\nturn_off: [risk-rules]\n",
            "size": "schema: 1\nturn_off: [size]\n",
            "unknown top-level key": "schema: 1\nturn_off: [auth]\nextra: 1\n",
            "unsupported schema": "turn_off: [auth]\n",
            "list of names": "schema: 1\nturn_off: auth\n",
            "tiers names 'risk-rules'": "schema: 1\ntiers:\n  risk-rules: medium\n",
            "tiers names 'nope'": "schema: 1\ntiers:\n  nope: high\n",
            "a tier is medium or high": "schema: 1\ntiers:\n  auth: low\n",
            "both turned off and given a tier": "schema: 1\nturn_off: [auth]\ntiers:\n  auth: high\n",
            "tiers must be a mapping": "schema: 1\ntiers: [auth]\n",
        }
        for want, text in cases.items():
            with self.subTest(want=want), self.assertRaisesRegex(K.RiskError, want):
                K.load_ceiling(text, CFG)


class TestConfigTiers(unittest.TestCase):
    def test_a_built_in_tier_must_be_medium_or_high(self):
        base = json.loads((SCRIPTS / "routing.json").read_text(encoding="utf-8"))
        bad = {
            "riskSignals.auth": lambda c: c["riskSignals"]["auth"].update(tier="low"),
            "destructive-sql must have tier medium or high": lambda c: c["risk"]["ceiling"][0].update(tier="low"),
            "risk.sizeTier": lambda c: c["risk"].update(sizeTier="severe"),
            "risk.ruleFilesTier": lambda c: c["risk"].pop("ruleFilesTier"),
            "sizeExcludeKinds names locked": lambda c: c["risk"].update(sizeExcludeKinds=["locked"]),
        }
        for where, edit in bad.items():
            with self.subTest(where=where), tempfile.TemporaryDirectory() as tmp:
                cfg = json.loads(json.dumps(base))
                edit(cfg)
                path = Path(tmp) / "routing.json"
                path.write_text(json.dumps(cfg), encoding="utf-8")
                with self.assertRaisesRegex(R.RouteError, where):
                    R.load_config(path)


def files(*specs):
    return [{"path": p, "additions": a, "deletions": d, "kind": R.classify(p, CFG)} for p, a, d in specs]


class TestPathSignals(unittest.TestCase):
    def signals(self, path):
        return set(R.detect_signals(files((path, 1, 0)), CFG))

    def test_framework_paths_fire(self):
        cases = {
            "db/migrate/20261201_add_admins.rb": "data-migrations",
            "alembic/versions/ab12_add.py": "data-migrations",
            "svc/alembic/versions/ab12_add.py": "data-migrations",
            "app/migrations/0001_initial.py": "data-migrations",
            "src/main/resources/db/migration/V1__init.sql": "data-migrations",
            "src/main/resources/db/changelog/db.changelog-master.yaml": "data-migrations",
            "src/authentication/login.ts": "auth",
            "src/auth/login.ts": "auth",
            "src/session/store.ts": "auth",
            "src/authorization/check.go": "authorization",
            "src/authz/check.go": "authorization",
            "src/permission/check.go": "authorization",
            ".env": "secrets",
            ".env.production": "secrets",
            "deploy/.env.local": "secrets",
        }
        for path, signal in cases.items():
            with self.subTest(path=path):
                self.assertIn(signal, self.signals(path))

    def test_near_misses_do_not_fire(self):
        for path in ("db/migrate.rb", "src/migrate-copy.ts", "alembic.ini", "alembic/env.py", "docs/alembic.md",
                     "CHANGELOG.md", "docs/changelog/1.0.md", "authority.md", "src/author/name.go",
                     "src/authoring/editor.ts", "src/authenticity.ts", "src/sessionStorage.ts", "src/authorizer.ts",
                     "src/permissionless.ts", ".env.example", "config/.env.sample", ".env.template", ".env.dist",
                     ".env.production.example", ".env.development.sample",
                     ".envrc", "src/env.ts", "src/dotenv.ts"):
            with self.subTest(path=path):
                self.assertEqual(self.signals(path), set())


class TestVerdict(unittest.TestCase):
    def verdict(self, fs, signals=None, added=None, repo=None, status="none", fail=None):
        lines = added or {}
        return K.verdict(fs, signals or {}, lambda f: [lines.get(f["path"], [])], CFG,
                         "docs/policy", repo, status, fail)

    def test_no_hit_is_low(self):
        v = self.verdict(files(("src/a.ts", 3, 1)))
        self.assertEqual(v["tier"], "low")
        self.assertEqual(v["reasons"], [])

    def test_signal_is_medium(self):
        v = self.verdict(files(("src/auth/a.ts", 3, 1)), signals={"auth": ["src/auth/a.ts"]})
        self.assertEqual(v["tier"], "medium")
        self.assertEqual((v["reasons"][0]["id"], v["reasons"][0]["tier"]), ("auth", "medium"))
        self.assertEqual(v["reasons"][0]["source"], "ceiling")
        self.assertEqual(v["reasons"][0]["evidence"], ["src/auth/a.ts"])

    def test_built_in_tiers(self):
        self.assertEqual({sig["tier"] for sig in CFG["riskSignals"].values()}, {"medium"})
        self.assertEqual([(r["id"], r["tier"]) for r in CFG["risk"]["ceiling"]], [("destructive-sql", "high")])
        self.assertEqual((CFG["risk"]["ruleFilesTier"], CFG["risk"]["sizeTier"]), ("high", "medium"))

    def test_the_highest_tier_that_fired_wins(self):
        v = self.verdict(files(("src/auth/a.ts", 1, 0), ("db/1.sql", 1, 0)), signals={"auth": ["src/auth/a.ts"]},
                         added={"db/1.sql": ["DROP TABLE users;"]})
        self.assertEqual(v["tier"], "high")
        self.assertEqual([(r["id"], r["tier"]) for r in v["reasons"]], [("auth", "medium"), ("destructive-sql", "high")])

    def test_turned_off_entries_do_not_fire(self):
        v = K.verdict(files(("src/auth/a.ts", 1, 0), ("db/1.sql", 1, 0)), {"auth": ["src/auth/a.ts"]},
                      lambda f: [["DROP TABLE users;"]], CFG, "docs/policy", None, "found", None,
                      off=["auth", "destructive-sql"])
        self.assertEqual(v["tier"], "low")

    def test_a_repo_changes_a_built_in_tier(self):
        v = K.verdict(files(("deploy/a.yml", 1, 0), ("db/1.sql", 1, 0), ("a.ts", 1501, 0)), {"deployment": ["deploy/a.yml"]},
                      lambda f: [["DROP TABLE users;"]], CFG, "docs/policy", None, "found", None,
                      tiers={"deployment": "high", "destructive-sql": "medium", "size": "high"})
        self.assertEqual([(r["id"], r["tier"]) for r in v["reasons"]],
                         [("deployment", "high"), ("destructive-sql", "medium"), ("size", "high")])
        self.assertEqual(CFG["risk"]["ceiling"][0]["tier"], "high")

    def test_destructive_sql(self):
        cases = {
            "DROP TABLE users;": True,
            "truncate orders": True,
            "TRUNCATE TABLE orders;": True,
            "SELECT TRUNCATE(total / 100, 2) FROM ledger;": False,
            "SELECT truncate (total, 2) FROM ledger;": False,
            "DELETE FROM sessions;": True,
            "ALTER TABLE t DROP c;": True,
            "ALTER TABLE t DROP CONSTRAINT k;": False,
            "alter table t drop constraint k, drop c;": True,
            "alter table a add b int; alter table c drop d;": True,
            "ALTER TABLE t ALTER COLUMN c DROP DEFAULT;": False,
            "ALTER TABLE t DROP  CONSTRAINT k;": False,
            "ALTER TABLE t DROP\t\tDEFAULT;": False,
            "CREATE TABLE t (id int);": False,
            "ALTER TABLE t ADD COLUMN c int;": False,
            "DELETE FROM sessions WHERE id = 1;": False,
            "DELETE FROM sessions -- every row": True,
            "DELETE FROM sessions": True,
            "delete from t\twhere id = 1": False,
            "DELETE FROM t" + " " * 250 + "WHERE id = 1;": True,
            "DELETE FROM t /*" + "x" * 250 + "*/ WHERE id = 1;": False,
            "DELETE /* maintenance */ FROM staging;": True,
            "SELECT 1; -- DROP TABLE staging": False,
            "SELECT 'DROP TABLE staging';": False,
            "SELECT 'it''s a DROP TABLE staging';": False,
            "SELECT 'TRUNCATE' -- DROP TABLE staging": False,
            "DELETE FROM t -- where id = 1": True,
            "DELETE FROM t /* where id = 1 */;": True,
            "DELETE FROM t; SELECT 'where';": True,
            "DELETE FROM t WHERE note = '--';": False,
            'SELECT 1 AS "truncate";': False,
            'SELECT 1 AS "a""truncate";': False,
            'DROP TABLE "invoices";': True,
            'SELECT "\\""; DROP TABLE t; SELECT "x";': True,
            "SELECT '\\''; DROP TABLE t; SELECT 'x';": True,
            "SELECT 'a\\'b' FROM t;": False,
            "/*!50001 DROP VIEW IF EXISTS old_report */;": True,
            "/*+ DROP TABLE t */": True,
            "/*+ -- */ DROP TABLE t;": True,
            "/*+ ' */ DROP TABLE t; ' */": True,
            "SELECT 1 /*!40101 , 2 */; /* DROP TABLE t */": True,
            "DELETE orders FROM orders JOIN carts ON orders.cart_id = carts.id;": True,
            "DELETE o FROM orders o JOIN carts c ON o.cart_id = c.id WHERE c.stale = 1;": False,
            "DELETE orders, carts FROM orders INNER JOIN carts ON orders.cart_id = carts.id;": True,
            "DELETE orders, carts FROM orders JOIN carts ON orders.cart_id = carts.id WHERE carts.stale = 1;": False,
            "DELETE LOW_PRIORITY orders FROM orders JOIN carts ON orders.cart_id = carts.id;": True,
            "DELETE o.* FROM orders o JOIN carts c ON o.cart_id = c.id;": True,
            "SELECT 'delete' FROM carts;": False,
            "SELECT 'delete me' FROM carts;": False,
            "SELECT 'delete old', note FROM carts;": False,
            "SELECT /* delete */ note FROM carts;": False,
            "SELECT $$delete me$$ FROM carts;": False,
            "SELECT $msg$delete me$msg$ FROM carts;": False,
            "SELECT $$delete me$$::text FROM carts;": False,
            "SELECT $msg$delete me$msg$::text FROM carts;": False,
            "SELECT 'delete me'::text FROM carts;": False,
            "DELETE `order-items` FROM `order-items` JOIN carts ON 1;": True,
            "DELETE tmp$orders, `cart-lines` FROM tmp$orders JOIN `cart-lines` ON 1;": True,
            "DELETE [orders] FROM [orders] JOIN carts ON 1;": True,
            "DELETE #tmp FROM #tmp JOIN carts ON 1;": True,
            "DELETE @t FROM @t JOIN carts ON 1;": True,
            "SELECT 1; DELETE [orders] FROM [orders] JOIN carts ON 1;": True,
            "WITH s AS (SELECT 1) DELETE [orders] FROM [orders] JOIN carts ON 1;": True,
            # A known miss: the UPDATE patterns read only a statement that opens with UPDATE.
            "WITH s AS (SELECT 1) UPDATE t SET a = 1;": False,
            "DELETE tmp$orders FROM tmp$orders JOIN carts ON 1 WHERE carts.stale = 1;": False,
            "DELETE users;": True,
            "DELETE dbo.users": True,
            "DELETE users WHERE id = 1;": False,
            "DELETE TOP (100) FROM users;": True,
            "DELETE TOP (100) FROM users WHERE stale = 1;": False,
            "ALTER TABLE o ADD FOREIGN KEY (u) REFERENCES users (id) ON DELETE CASCADE;": False,
            "ALTER TABLE o ADD FOREIGN KEY (u) REFERENCES users (id)\n  ON DELETE SET NULL;": False,
            "CREATE TRIGGER trg AFTER DELETE ON users FOR EACH ROW EXECUTE FUNCTION f();": False,
            "GRANT SELECT, DELETE ON users TO app;": False,
            "UPDATE users SET name = 'x';": True,
            "update ONLY users set name = 'x'": True,
            "UPDATE users u SET name = 'x';": True,
            "UPDATE users SET a = b.a FROM b;": True,
            "UPDATE TOP (10) users SET a = 1;": True,
            "UPDATE users SET name = 'x' WHERE id = 1;": False,
            "UPDATE users SET name = 'x' -- WHERE id = 1": True,
            "UPDATE users SET admin = 1 WHERE id = 1;": True,
            "UPDATE users SET is_admin = true WHERE id = 1;": True,
            "UPDATE users SET isAdmin = 1 WHERE id = 1;": True,
            "UPDATE users SET name = 'x', role = 'owner' WHERE id = 1;": True,
            "UPDATE users SET role_id = 3 WHERE id = 1;": True,
            "UPDATE accounts SET is_superuser = 1 WHERE id = 1;": True,
            "UPDATE users SET is_staff = 1 WHERE id = 1;": True,
            "UPDATE users SET name = 'x' WHERE role = 'admin';": False,
            "UPDATE users SET parole = 1, payroll = 2, badminton = 3 WHERE id = 1;": False,
            "UPDATE users SET note = 'role = admin' WHERE id = 1;": False,
            "INSERT INTO t (id, n) VALUES (1, 'x') ON CONFLICT (id) DO UPDATE SET n = EXCLUDED.n;": False,
            "INSERT INTO t (id, n) VALUES (1, 'x') ON DUPLICATE KEY UPDATE n = 'x';": False,
            "CREATE TRIGGER trg BEFORE UPDATE ON t FOR EACH ROW BEGIN SET NEW.at = NOW(); END": False,
            "SELECT * FROM users FOR UPDATE;": False,
            "SELECT 'update users set role = 1';": False,
            "UPDATE invoices SET amount = (SELECT MAX(amount) FROM prices WHERE active = TRUE);": True,
            "UPDATE t SET a = f(g(x) + (SELECT 1 FROM u WHERE b)) WHERE id = 1;": False,
            "UPDATE t SET a = f(g(h(x))) WHERE id = 1;": False,
            # A known false positive: a group four deep stops the search for the WHERE.
            "UPDATE t SET a = f(g(h(k(x)))) WHERE id = 1;": True,
            "UPDATE t SET a = (SELECT 1 FROM u WHERE b), role_id = 2 WHERE id = 1;": True,
            'UPDATE users SET "role_id" = 2 WHERE id = 3;': True,
            "UPDATE users SET `role_id` = 2 WHERE id = 3;": True,
            "UPDATE users SET [role_id] = 2 WHERE id = 3;": True,
            "UPDATE users u SET u.is_admin = 1 WHERE u.id = 3;": True,
            "UPDATE users SET label = CASE WHEN role_id = 3 THEN 'a' ELSE 'b' END WHERE id = 1;": False,
            "UPDATE users SET label = 'a', n = f(role_id = 3) WHERE id = 1;": False,
            'SELECT 1 AS "where"; DELETE FROM t;': True,
            'UPDATE users SET "isAdmin" = 1 WHERE id = 1;': True,
            "UPDATE users SET `isAdmin` = 1 WHERE id = 1;": True,
            "UPDATE users SET (role_id, label) = (1, 2) WHERE id = 1;": True,
            "UPDATE users SET a = 1, (label, role) = (2, 3) WHERE id = 1;": True,
            "UPDATE users SET (label, note) = (1, 2) WHERE id = 1;": False,
            "UPDATE t SET label = [where];": True,
            "UPDATE t SET label = `where`;": True,
            "DELETE t [where];": True,
            "UPDATE SET name = excluded.name;": False,
            "UPDATE SET role = excluded.role;": False,
            "UPDATE t SET n = [last where seen];": True,
            "UPDATE t SET n = `last where seen`;": True,
            "UPDATE\n    SET n = excluded.n;": False,
            "UPDATE users SET roleId = 2 WHERE id = 1;": True,
            "UPDATE users SET permissionLevel = 2 WHERE id = 1;": True,
            "UPDATE users SET (label, roleId) = (1, 2) WHERE id = 1;": True,
            "UPDATE users SET roleplay = 2 WHERE id = 1;": False,
            "SELECT [truncate] FROM t;": False,
            "SELECT a[1] FROM t; DROP TABLE t;": True,
            "SELECT ARRAY['[', ']']; DROP TABLE archive; SELECT 'done';": True,
            "SELECT `a'b`; DROP TABLE t; SELECT 'x';": True,
            "SELECT a[ ; DROP TABLE t; ] FROM t;": True,
            "UPDATE users SET permissions |= 4 WHERE id = 17;": True,
            "UPDATE users SET permissions['reports'] = 'true' WHERE id = 17;": True,
            "UPDATE users SET label = 'a' WHERE role_id >= 3;": False,
            "SET NOCOUNT ON;\nGO\nUPDATE users SET a = 1;": True,
            "SET NOCOUNT ON;\nGO\nDELETE TOP (10) FROM users;": True,
            "SET NOCOUNT ON;\nGO\nUPDATE users SET a = 1 WHERE id = 1;": False,
            "SET NOCOUNT ON\nGO\nUPDATE teams SET nickname = NULL": True,
            "SET NOCOUNT ON\r\nGO\r\nUPDATE teams SET nickname = NULL\r": True,
            "SET NOCOUNT ON\n  go  \nDELETE TOP (10) FROM users": True,
            "SELECT 1 AS go\nFROM t WHERE x = 1;": False,
            "UPDATE teams SET permissions[1] = 7 WHERE id = 5;": True,
            "UPDATE teams SET permissions[i] = 7 WHERE id = 5;": True,
            "UPDATE teams SET roles[1:2] = '{}' WHERE id = 5;": True,
            "UPDATE [dbo].[users] SET [role_id] = 2 WHERE id = 3;": True,
            'DELETE FROM t WHERE "where" = 1;': False,
        }
        for line, want in cases.items():
            with self.subTest(line=line):
                v = self.verdict(files(("db/1.sql", 1, 0)), added={"db/1.sql": line.split("\n")})
                self.assertEqual(v["tier"], "high" if want else "low")

    def test_sql_block_comment_over_several_lines(self):
        cases = {
            ("/*", "DROP TABLE users;", "*/"): False,
            ("/* the close never comes", "DROP TABLE users;"): True,
            ("SELECT 'it", "DROP TABLE users; -- '"): True,
            ("SELECT '\\' /*';", "DROP TABLE users;", "*/"): True,
            ("/*!50001 --", "DROP TABLE t;", "*/"): True,
            ("DELETE FROM sessions", "WHERE expires_at < now();"): False,
            ("DELETE", "FROM t;"): True,
            ("DELETE FROM a WHERE id = 1;", "DELETE FROM b;"): True,
            ("/*!50001 SELECT 1", "-- x */ DROP TABLE t;", "*/"): True,
            ("/*+ SET_VAR(a=1)", "-- */ DROP TABLE t;", "*/"): True,
        }
        for lines, want in cases.items():
            with self.subTest(lines=lines):
                v = self.verdict(files(("db/1.sql", 1, 0)), added={"db/1.sql": list(lines)})
                self.assertEqual(v["tier"], "high" if want else "low")

    def test_repo_sql_rules_see_comments(self):
        repo = K.load_repo_rules("schema: 1\nrules:\n  - id: R1\n    tier: high\n    axis: consequence\n"
                                 "    reason: r\n    paths: ['**/*.sql']\n    added_line_patterns: ['nolock']\n",
                                 None)
        v = self.verdict(files(("db/1.sql", 1, 0)), added={"db/1.sql": ["SELECT 1 -- nolock"]}, repo=repo,
                         status="found")
        self.assertEqual([r["id"] for r in v["reasons"]], ["R1"])

    def test_a_statement_over_two_lines_names_its_first_line(self):
        v = self.verdict(files(("db/1.sql", 1, 0)), added={"db/1.sql": ["SELECT 1;", "DELETE", "FROM t;"]})
        self.assertEqual(v["reasons"][0]["evidence"], ["DELETE"])

    def test_ceiling_patterns_stay_linear(self):
        for line in ("alter table x " * 40000, "delete from x " * 40000 + "where", "delete a," * 100000,
                     "delete a " * 100000 + "from x where", "/* " * 100000, "'" * 100001,
                     '"' * 100001, "' -- " * 100000, "'\\'" * 100000, "update x " + "set " * 100000 + "where",
                     "update x set " + "a_" * 100000 + "where", "update x set " + "a " * 100000 + "where",
                     "update x set " + "(" * 100000, "update x set a = " + "(b)" * 50000 + ", c", "update x set " + "a, " * 100000,
                     "update x set (" + "a, " * 100000 + ") = 1", "update x set " + "(a, " * 100000):
            start = time.monotonic()
            self.verdict(files(("db/1.sql", 1, 0)), added={"db/1.sql": [line]})
            self.assertLess(time.monotonic() - start, 5, line[:20])
            # The verdict stops at the first pattern that fires, which can hide a slow one after it.
            for pattern in CFG["risk"]["ceiling"][0]["addedLinePatterns"]:
                start = time.monotonic()
                K.line_pattern(pattern).search(line)
                self.assertLess(time.monotonic() - start, 5, (pattern[:30], line[:20]))

    def test_ceiling_patterns_compile_on_python_3_9(self):
        # macOS ships Python 3.9, which has no possessive quantifier and no atomic group.
        for rule in CFG["risk"]["ceiling"]:
            for pattern in rule["addedLinePatterns"]:
                with self.subTest(pattern=pattern):
                    self.assertNotRegex(pattern, r"[*+?}]\+|\(\?>")

    def test_sql_extension_in_any_case(self):
        for path in ("db/1.sQl", "db/1.SQL", "1.sql"):
            with self.subTest(path=path):
                v = self.verdict(files((path, 1, 0)), added={path: ["DROP TABLE users;"]})
                self.assertEqual(v["tier"], "high")

    def test_repo_globs_keep_their_case(self):
        repo = K.load_repo_rules("schema: 1\nrules:\n  - id: R1\n    tier: high\n    axis: consequence\n"
                                 "    reason: r\n    paths: ['**/Auth/**']\n", None)
        v = self.verdict(files(("src/auth/a.ts", 1, 0)), repo=repo, status="found")
        self.assertEqual(v["tier"], "low")

    def test_sql_rule_ignores_other_extensions(self):
        v = self.verdict(files(("notes.txt", 1, 0)), added={"notes.txt": ["DROP TABLE users;"]})
        self.assertEqual(v["tier"], "low")

    def test_rule_file_edit_is_high(self):
        for path in ("docs/policy/risk-rules.yml", "docs/policy/risk.md", "docs/policy/blast-radius-map.yml",
                     "docs/policy/risk-ceiling.yml"):
            with self.subTest(path=path):
                v = self.verdict(files((path, 1, 1)))
                self.assertEqual([(r["id"], r["tier"]) for r in v["reasons"]], [("risk-rules", "high")])

    def test_rule_file_moved_away_is_high(self):
        fs = [{"path": "old/risk-rules.yml", "oldPath": "docs/policy/risk-rules.yml",
               "additions": 0, "deletions": 0, "kind": "source"}]
        self.assertEqual(self.verdict(fs)["tier"], "high")

    def test_repo_path_and_line_rules(self):
        repo = K.load_repo_rules(RULES, RUBRIC)
        v = self.verdict(files(("app/security/a.kt", 1, 0), ("app/db/migration/V2.sql", 1, 0)),
                         added={"app/db/migration/V2.sql": ["alter table t add c int;"]},
                         repo=repo, status="found")
        self.assertEqual([(r["id"], r["source"], r["tier"]) for r in v["reasons"]],
                         [("R1", "repo", "high"), ("R2", "repo", "high")])
        self.assertEqual(v["reasons"][1]["evidence"], ["alter table t add c int;"])

    def test_schema_two_medium_rule(self):
        repo = K.load_repo_rules(RULES_2, RUBRIC)
        v = self.verdict(files(("config/prd/app.yml", 1, 0)), repo=repo, status="found")
        self.assertEqual((v["tier"], v["reasons"][0]["id"], v["reasons"][0]["tier"]), ("medium", "M4", "medium"))
        v = self.verdict(files(("config/prd/app.yml", 1, 0), ("a/security/x.kt", 1, 0)), repo=repo, status="found")
        self.assertEqual(v["tier"], "high")

    def test_size_limit(self):
        repo = K.load_repo_rules("schema: 1\ntest_paths: ['**/test/**']\nsize:\n  max_lines: 10\n"
                                 "  max_files: 3\n  basis: excl_tests\n", None)
        small = self.verdict(files(("a.ts", 5, 0), ("test/a.ts", 50, 0)), repo=repo, status="found")
        self.assertEqual(small["tier"], "low")
        big = self.verdict(files(("a.ts", 11, 0)), repo=repo, status="found")
        self.assertEqual(big["reasons"][0]["id"], "size")
        many = self.verdict(files(*[(f"f{i}", 0, 0) for i in range(4)]), repo=repo, status="found")
        self.assertEqual(many["reasons"][0]["id"], "size")
        self.assertEqual(big["reasons"][0]["reason"], "The change is larger than the size limit, which docs/policy/risk-rules.yml can set")

    def test_default_size_limit_without_repo_rules(self):
        self.assertEqual(self.verdict(files(("a.ts", 1500, 0)))["tier"], "low")
        v = self.verdict(files(("a.ts", 1501, 0)))
        self.assertEqual([(r["id"], r["source"], r["tier"]) for r in v["reasons"]], [("size", "ceiling", "medium")])
        self.assertEqual(v["tier"], "medium")
        self.assertEqual(v["reasons"][0]["evidence"], ["1501 changed lines (excl_generated) exceed 1500"])
        # A reader of the published reason has no rule file to find the limit in, so the reason says where it is set.
        self.assertIn("which docs/policy/risk-rules.yml can set", v["reasons"][0]["reason"])

    def test_default_size_leaves_out_locks_generated_and_vendored_files(self):
        left_out = [("pnpm-lock.yaml", 5000, 0), ("vendor/lib.js", 5000, 0), ("gen/api.ts", 5000, 0)]
        self.assertEqual(self.verdict(files(*left_out, ("src/a.ts", 10, 0)))["tier"], "low")
        many = [(f"vendor/{i}.js", 1, 0) for i in range(41)] + [(f"x/package-lock.json", 1, 0)]
        self.assertEqual(self.verdict(files(*many))["tier"], "low")

    def test_a_file_moved_into_vendor_still_counts(self):
        # Its old name was source, and the change takes that source away.
        moved = [{"path": f"vendor/m{i}.ts", "oldPath": f"src/m{i}.ts", "additions": 0, "deletions": 0,
                  "kind": "vendored"} for i in range(41)]
        self.assertEqual(self.verdict(moved)["tier"], "medium")

    def test_a_supplied_kind_is_kept(self):
        labeled = [{"path": "api_client.py", "additions": 1600, "deletions": 0, "kind": "generated"}]
        self.assertEqual(self.verdict(labeled)["tier"], "low")

    def test_default_size_counts_tests(self):
        v = self.verdict(files(("src/a.test.ts", 1501, 0)))
        self.assertEqual((v["tier"], v["reasons"][0]["id"]), ("medium", "size"))
        v = self.verdict(files(*[(f"tests/t{i}.py", 1, 0) for i in range(41)]))
        self.assertEqual(v["reasons"][0]["evidence"], ["41 changed files exceed 40"])

    def test_failure_without_hit_is_unknown(self):
        v = self.verdict(files(("a.ts", 1, 0)), status="failed", fail="risk-rules.yml: bad")
        self.assertEqual(v["tier"], "unknown")
        self.assertEqual(v["failures"], ["risk-rules.yml: bad"])

    def test_failure_with_high_hit_stays_high(self):
        v = self.verdict(files(("db/1.sql", 1, 0)), added={"db/1.sql": ["DROP TABLE users;"]},
                         status="failed", fail="risk-rules.yml: bad")
        self.assertEqual(v["tier"], "high")

    def test_failure_with_medium_hit_is_unknown(self):
        # The rules that failed could have held a high rule, so a medium hit cannot settle the verdict.
        v = self.verdict(files(("src/auth/a.ts", 1, 0)), signals={"auth": ["src/auth/a.ts"]},
                         status="failed", fail="risk-rules.yml: bad")
        self.assertEqual((v["tier"], [r["id"] for r in v["reasons"]]), ("unknown", ["auth"]))

    def test_unread_added_lines_is_unknown(self):
        def boom(_f):
            raise K.RiskError("diff failed")
        v = K.verdict(files(("db/1.sql", 1, 0)), {}, boom, CFG, "docs/policy", None, "none", None)
        self.assertEqual(v["tier"], "unknown")
        self.assertEqual(v["failures"], ["rule destructive-sql: diff failed"])


    def test_one_unread_file_keeps_another_files_hit(self):
        def lines(f):
            if f["path"] == "db/b.sql":
                raise K.RiskError("a binary diff shows no added lines")
            return [["DROP TABLE users;"]]
        v = K.verdict(files(("db/a.sql", 1, 0), ("db/b.sql", 1, 0)), {}, lines, CFG, "docs/policy", None, "none", None)
        self.assertEqual(v["tier"], "high")
        self.assertEqual(v["reasons"][0]["paths"], ["db/a.sql"])
        self.assertEqual(v["failures"], ["rule destructive-sql: a binary diff shows no added lines"])


class TestLoupeRisk(unittest.TestCase):
    def verdict(self, reasons=(), failures=(), tier=None, status="none", error=None):
        tier = tier or ("high" if reasons else "unknown" if failures else "low")
        return {"tier": tier, "reasons": list(reasons), "failures": list(failures),
                "rules": {"status": status, "dir": "docs/policy", "rev": "a" * 40, "error": error}}

    def reason(self, rid, paths, evidence=None, text="Changes auth", tier="high"):
        return {"id": rid, "tier": tier, "source": "ceiling", "reason": text, "paths": paths,
                "evidence": evidence or paths}

    def test_low_has_no_reasons(self):
        self.assertEqual(K.loupe_risk(self.verdict()), {"tier": "low", "reasons": []})

    def test_high_names_rule_reason_and_path(self):
        v = self.verdict([self.reason("auth", ["src/auth/a.ts"]),
                          self.reason("R1", ["a/x.kt", "a/y.kt", "a/z.kt"], text="Security code")])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["auth: Changes auth (`src/auth/a.ts`)",
                                                      "R1: Security code (`a/x.kt` and 2 more)"])

    def test_high_reasons_lead(self):
        # loupe keeps 10 reasons, so the cut MUST fall on the medium ones.
        v = self.verdict([self.reason(f"m{i}", [f"p{i}"], tier="medium") for i in range(10)]
                         + [self.reason("destructive-sql", ["db/1.sql"], text="Drops")])
        out = K.loupe_risk(v)["reasons"]
        self.assertEqual((len(out), out[0], out[1]), (10, "destructive-sql: Drops (`db/1.sql`)", "m0: Changes auth (`p0`)"))

    def test_line_rule_names_the_file_not_the_line(self):
        v = self.verdict([self.reason("destructive-sql", ["db/1.sql"], ["DROP TABLE `users`;"], "Drops")])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["destructive-sql: Drops (`db/1.sql`)"])

    def test_size_reason_keeps_its_count(self):
        v = self.verdict([{"id": "size", "tier": "medium", "source": "ceiling", "reason": "Too big", "paths": [],
                           "evidence": ["1501 changed lines (total) exceed 1500"]}])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["size: Too big (1501 changed lines (total) exceed 1500)"])

    def test_limits(self):
        many = [self.reason(f"R{i}", [f"p{i}"], text="x" * 300 + "\nmore") for i in range(12)]
        out = K.loupe_risk(self.verdict(many))["reasons"]
        self.assertEqual(len(out), 10)
        for r in out:
            self.assertLessEqual(len(r), 200)
            self.assertNotIn("\n", r)

    def test_finding_id_shape_is_left_out(self):
        v = self.verdict([self.reason("R1", ["db/f-001.sql"], text="Migration"),
                          self.reason("R2", ["a.ts"], text="See f-1234")])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["R1: Migration", "R2 (`a.ts`)"])

    def test_long_reason_without_paths_keeps_its_evidence(self):
        v = self.verdict([{"id": "size", "tier": "medium", "source": "ceiling", "paths": [], "reason": "Too big " + "x" * 170,
                           "evidence": ["1501 changed lines (total) exceed 1500"]}])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["size (1501 changed lines (total) exceed 1500)"])

    def test_reason_that_cannot_publish_keeps_its_evidence(self):
        v = self.verdict([{"id": "size", "tier": "medium", "source": "ceiling", "paths": [],
                           "reason": "The change is larger than the size limit, which policy/f-123/risk-rules.yml can set",
                           "evidence": ["1501 changed lines (total) exceed 1500"]}])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["size (1501 changed lines (total) exceed 1500)"])

    def test_html_is_escaped(self):
        v = self.verdict([self.reason("R1", ["a.ts"], text="Changes <tenant> auth, a\\<b>")])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["R1: Changes \\<tenant\\> auth, a\\\\\\<b\\> (`a.ts`)"])

    def test_text_from_the_change_cannot_inject_markdown(self):
        v = self.verdict([self.reason("R1", ["db/[x](https://e.example)`.sql"], text="Moves *money*")],
                         failures=["rule R2: db/[y](https://e.example).sql is binary"])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["R1: Moves \\*money\\* (``db/[x](https://e.example)`.sql``)"])
        v = self.verdict(failures=["rule R2: db/[y](https://e.example).sql is binary",
                                   "rule R3: www.attacker.example.sql is binary"])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["`rule R2: db/[y](https://e.example).sql is binary`",
                                                      "`rule R3: www.attacker.example.sql is binary`"])
        long = K.loupe_risk(self.verdict(failures=["`" + "x" * 300]))["reasons"][0]
        self.assertLessEqual(len(long), 200)
        self.assertTrue(long.startswith("`` `x") and long.endswith("... ``"), long)

    def test_a_path_too_long_to_fit_is_left_out_whole(self):
        v = self.verdict([self.reason("R1", ["a/" * 120 + "x.sql"], text="Moves money")])
        self.assertEqual(K.loupe_risk(v)["reasons"], ["R1: Moves money"])

    def test_unknown_names_the_failures(self):
        v = self.verdict(failures=["docs/policy/risk-rules.yml: bad"], status="failed",
                         error="docs/policy/risk-rules.yml: bad")
        self.assertEqual(K.loupe_risk(v), {"tier": "unknown",
                                           "reasons": ["`risk rules failed: docs/policy/risk-rules.yml: bad`"]})

    def test_unknown_leads_with_its_failures(self):
        v = self.verdict([self.reason(f"m{i}", [f"p{i}"], tier="medium") for i in range(10)],
                         failures=["rule destructive-sql: a binary diff shows no added lines"], tier="unknown")
        out = K.loupe_risk(v)["reasons"]
        self.assertEqual((len(out), out[0]), (10, "`rule destructive-sql: a binary diff shows no added lines`"))

    def test_route_writes_the_object(self):
        root = repo_with({}, {"src/auth/a.ts": "a\n"})
        out = root / "risk.json"
        run(root, "--base", "main", "--line", "--risk-out", str(out))
        self.assertEqual(json.loads(out.read_text()), {
            "tier": "medium",
            "reasons": ["auth: Authentication or session validation changes (`src/auth/a.ts`)"]})


# ── through route.py, in git repositories ────────────────────────────────────

def git(cwd, *args):
    return subprocess.run(["git", *args], cwd=cwd, check=True, capture_output=True, text=True).stdout


def write(root, tree):
    for rel, text in tree.items():
        p = root / rel
        if text is None:
            p.unlink()
            continue
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(text, encoding="utf-8")


def scratch_dir():
    """A temporary folder that is removed when the module's tests end."""
    root = Path(tempfile.mkdtemp(prefix="risk-"))
    unittest.addModuleCleanup(shutil.rmtree, root)
    return root


def repo_with(base_files, change_files):
    """Make a repo whose `main` holds base_files and whose HEAD on `change` writes change_files."""
    root = scratch_dir()
    git(root, "init", "-q", "-b", "main")
    git(root, "config", "user.email", "t@example.com")
    git(root, "config", "user.name", "t")
    git(root, "config", "commit.gpgsign", "false")
    write(root, {"README.md": "x\n", **base_files})
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "base")
    git(root, "checkout", "-q", "-b", "change")
    write(root, change_files)
    git(root, "add", "-A")
    git(root, "commit", "-q", "--allow-empty", "-m", "change")
    return root


def unborn_repo(staged_files):
    """Make a repo with no commit yet, whose index holds staged_files."""
    root = scratch_dir()
    git(root, "init", "-q", "-b", "main")
    write(root, staged_files)
    git(root, "add", "-A")
    return root


def run(root, *args, stdin=None):
    proc = subprocess.run([sys.executable, str(ROUTE), "--lenses", str(REPO / "core" / "lenses"), *args],
                          cwd=root, input=stdin, capture_output=True, text=True)
    if proc.returncode != 0:
        raise AssertionError(proc.stderr)
    return proc.stdout


def risk_of(root, *args, stdin=None):
    return json.loads(run(root, *args, stdin=stdin))["risk"]


POLICY = {"docs/policy/risk-rules.yml": RULES, "docs/policy/risk.md": RUBRIC}


class TestFixture(unittest.TestCase):
    def test_a_test_repo_is_removed_when_its_tests_end(self):
        probe = (
            "import sys, unittest\n"
            "sys.path.insert(0, sys.argv[1])\n"
            "from risk_test import repo_with\n"
            "made = []\n"
            "class Probe(unittest.TestCase):\n"
            "    def test(self):\n"
            "        made.append(repo_with({}, {}))\n"
            "result = unittest.TestResult()\n"
            "unittest.defaultTestLoader.loadTestsFromTestCase(Probe).run(result)\n"
            "assert result.wasSuccessful(), result.errors + result.failures\n"
            "print(made[0])\n")
        out = subprocess.run([sys.executable, "-B", "-c", probe, str(REPO / "tests")], capture_output=True, text=True)
        self.assertEqual(out.returncode, 0, out.stderr)
        self.assertFalse(Path(out.stdout.strip()).exists())


class TestRouteRisk(unittest.TestCase):
    def test_no_rule_files_is_ceiling_only(self):
        root = repo_with({}, {"src/a.ts": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual((risk["tier"], risk["rules"]["status"]), ("low", "none"))

    def test_repo_rule_from_base_fires(self):
        root = repo_with(POLICY, {"app/security/a.kt": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual(risk["tier"], "high")
        self.assertEqual([r["id"] for r in risk["reasons"]], ["R1"])
        self.assertEqual(risk["rules"]["status"], "found")
        self.assertEqual(risk["rules"]["rev"], git(root, "rev-parse", "main").strip())
        self.assertEqual(risk["judgementLines"], ["H3"])

    def test_change_cannot_lower_its_own_risk(self):
        loose = RULES.replace('"**/security/**"', '"nowhere/**"')
        root = repo_with(POLICY, {"docs/policy/risk-rules.yml": loose, "app/security/a.kt": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual([r["id"] for r in risk["reasons"]], ["risk-rules", "R1"])

    def test_rules_added_by_the_change_are_not_used(self):
        root = repo_with({}, {**POLICY, "app/security/a.kt": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual([r["id"] for r in risk["reasons"]], ["risk-rules"])
        self.assertEqual(risk["rules"]["status"], "none")

    def test_an_unreadable_rules_folder_is_unknown(self):
        root = repo_with(POLICY, {"src/a.ts": "a\n"})
        tree = git(root, "rev-parse", "main:docs/policy").strip()
        (root / ".git" / "objects" / tree[:2] / tree[2:]).unlink()
        risk = risk_of(root, "--base", "main")
        self.assertEqual((risk["tier"], risk["rules"]["status"]), ("unknown", "failed"))
        self.assertIn("risk-rules.yml", risk["rules"]["error"])

    def test_invalid_rules_are_unknown(self):
        root = repo_with({"docs/policy/risk-rules.yml": "schema: 3\n"}, {"src/a.ts": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual(risk["tier"], "unknown")
        self.assertEqual(risk["rules"]["status"], "failed")
        self.assertIn("schema", risk["rules"]["error"])

    def test_destructive_sql_on_added_lines_only(self):
        base = {"db/1.sql": "DROP TABLE old;\nCREATE TABLE a (id int);\n"}
        added = repo_with(base, {"db/2.sql": "drop table users;\n"})
        self.assertEqual(risk_of(added, "--base", "main")["reasons"][0]["evidence"], ["drop table users;"])
        removed = repo_with(base, {"db/1.sql": "CREATE TABLE a (id int);\n"})
        self.assertEqual(risk_of(removed, "--base", "main")["tier"], "low")

    def test_sql_comment_does_not_join_hunks(self):
        base = {"db/1.sql": "/* header\nnote */\nSELECT 1;\nSELECT 2;\n/* footer\nend */\n"}
        root = repo_with(base, {"db/1.sql": "/* header v2\nnote */\nSELECT 1;\nDROP TABLE invoices;\nSELECT 2;\n"
                                            "/* footer\nend v2 */\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual((risk["tier"], risk["reasons"][0]["evidence"]), ("high", ["DROP TABLE invoices;"]))

    def test_renamed_sql_counts_only_its_edits(self):
        body = "".join(f"-- line {i}\n" for i in range(20)) + "DROP TABLE old;\n"
        root = repo_with({"db/1.sql": body}, {"db/1.sql": None, "db/archive/1.sql": body + "-- moved\n"})
        self.assertEqual(risk_of(root, "--base", "main")["tier"], "low")

    def test_move_into_a_guarded_path_counts_the_whole_file(self):
        body = "".join(f"-- line {i}\n" for i in range(20)) + "DROP TABLE users;\n"
        root = repo_with({"notes/drop.txt": body}, {"notes/drop.txt": None, "db/1.sql": body + "-- moved\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual((risk["tier"], risk["reasons"][0]["evidence"]), ("high", ["DROP TABLE users;"]))

    def test_untracked_move_into_a_guarded_path_counts_the_whole_file(self):
        body = "".join(f"-- line {i}\n" for i in range(20)) + "DROP TABLE users;\n"
        root = repo_with({"notes/drop.txt": body}, {})
        (root / "notes" / "drop.txt").unlink()
        write(root, {"db/1.sql": body + "-- moved\n"})
        self.assertEqual(risk_of(root, "--working-tree")["tier"], "high")

    def test_working_tree_untracked_sql(self):
        root = repo_with({}, {})
        write(root, {"db/new.sql": "TRUNCATE orders;\n"})
        risk = risk_of(root, "--working-tree")
        self.assertEqual((risk["tier"], risk["rules"]["rev"]), ("high", git(root, "rev-parse", "HEAD").strip()))

    def test_staged_reads_rules_from_head(self):
        root = repo_with(POLICY, {})
        write(root, {"app/security/a.kt": "a\n"})
        git(root, "add", "-A")
        self.assertEqual(risk_of(root, "--staged")["reasons"][0]["id"], "R1")

    def test_staged_before_the_first_commit_has_no_repo_rules(self):
        plain = risk_of(unborn_repo({**POLICY, "src/a.ts": "a\n"}), "--staged")
        self.assertEqual((plain["tier"], plain["rules"]["status"]), ("high", "none"))
        self.assertEqual([r["id"] for r in plain["reasons"]], ["risk-rules"])
        sql = risk_of(unborn_repo({"db/new.sql": "TRUNCATE orders;\n"}), "--staged")
        self.assertEqual((sql["tier"], sql["reasons"][0]["evidence"]), ("high", ["TRUNCATE orders;"]))
        self.assertEqual(risk_of(unborn_repo({"src/a.ts": "a\n"}), "--staged")["tier"], "low")

    def test_working_tree_before_the_first_commit_reads_as_staged_does(self):
        plain = risk_of(unborn_repo({**POLICY, "src/a.ts": "a\n"}), "--working-tree")
        self.assertEqual((plain["tier"], plain["rules"]["status"]), ("high", "none"))
        self.assertEqual([r["id"] for r in plain["reasons"]], ["risk-rules"])
        root = unborn_repo({})
        write(root, {"db/new.sql": "TRUNCATE orders;\n"})
        sql = risk_of(root, "--working-tree")
        self.assertEqual((sql["tier"], sql["reasons"][0]["evidence"]), ("high", ["TRUNCATE orders;"]))

    def test_numstat_needs_a_base_rev(self):
        root = repo_with(POLICY, {"app/security/a.kt": "a\n"})
        tsv = "1\t0\tsrc/a.ts\n"
        risk = risk_of(root, "--numstat", "-", stdin=tsv)
        self.assertEqual((risk["tier"], risk["rules"]["status"]), ("unknown", "not read"))

    def test_numstat_with_base_rev(self):
        root = repo_with(POLICY, {"db/2.sql": "drop table users;\n", "app/security/a.kt": "a\n"})
        tsv = "1\t0\tdb/2.sql\n1\t0\tapp/security/a.kt\n"
        risk = risk_of(root, "--numstat", "-", "--rev", "change", "--base-rev", "main", stdin=tsv)
        self.assertEqual([r["id"] for r in risk["reasons"]], ["destructive-sql", "R1"])

    def test_numstat_reads_the_change_from_git_not_the_file_list(self):
        root = repo_with(POLICY, {"app/security/a.kt": "a\n"})
        risk = risk_of(root, "--numstat", "-", "--rev", "change", "--base-rev", "main", stdin="")
        self.assertEqual([r["id"] for r in risk["reasons"]], ["R1"])

    def test_numstat_with_an_unreadable_head_is_unknown(self):
        root = repo_with(POLICY, {})
        risk = risk_of(root, "--numstat", "-", "--rev", "0" * 40, "--base-rev", "main", stdin="1\t0\tsrc/a.ts\n")
        self.assertEqual(risk["tier"], "unknown")
        self.assertTrue(risk["failures"], risk)

    def test_numstat_rename_away_from_the_rules_is_high(self):
        root = repo_with(POLICY, {"docs/policy/risk-rules.yml": None, "archive/rules.yml": RULES})
        risk = risk_of(root, "--numstat", "-", "--rev", "change", "--base-rev", "main",
                       stdin="0\t0\tarchive/rules.yml\n")
        self.assertEqual([r["id"] for r in risk["reasons"]], ["risk-rules"])

    def test_binary_sql_is_unknown(self):
        root = repo_with({}, {})
        (root / "db").mkdir()
        (root / "db" / "1.sql").write_bytes("DROP TABLE users;\n".encode("utf-16"))
        git(root, "add", "-A")
        git(root, "commit", "-q", "-m", "utf-16")
        risk = risk_of(root, "--base", "main")
        self.assertEqual(risk["tier"], "unknown")
        self.assertIn("binary", risk["failures"][0])

    def test_untracked_binary_sql_is_unknown(self):
        root = repo_with({}, {})
        (root / "db").mkdir()
        (root / "db" / "1.sql").write_bytes("DROP TABLE users;\n".encode("utf-16"))
        self.assertEqual(risk_of(root, "--working-tree")["tier"], "unknown")

    def test_untracked_move_counts_only_its_edits(self):
        body = "".join(f"-- line {i}\n" for i in range(20)) + "DROP TABLE historical;\n"
        root = repo_with({"db/1.sql": body}, {})
        (root / "db" / "1.sql").unlink()
        (root / "db" / "archive").mkdir()
        (root / "db" / "archive" / "1.sql").write_text(body + "-- moved\n", encoding="utf-8")
        self.assertEqual(risk_of(root, "--working-tree")["tier"], "low")

    def test_a_failed_diff_still_reads_the_repo_rules(self):
        root = repo_with(POLICY, {})
        git(root, "checkout", "-q", "--orphan", "other")
        git(root, "rm", "-rq", "--cached", ".")
        write(root, {"app/security/a.kt": "a\n"})
        git(root, "add", "app")
        git(root, "commit", "-q", "-m", "unrelated")
        risk = risk_of(root, "--numstat", "-", "--rev", "other", "--base-rev", "main", stdin="1\t0\tapp/security/a.kt\n")
        self.assertEqual((risk["tier"], risk["reasons"], risk["rules"]["status"]), ("unknown", [], "found"))
        self.assertTrue(any("merge base" in f for f in risk["failures"]), risk["failures"])

    def test_a_broken_manifest_keeps_the_diff(self):
        change = {f"src/f{i}.ts": "a\n" for i in range(28)}
        change.update({"package.json": "{not json", "db/1.sql": "DROP TABLE users;\n"})
        root = repo_with(POLICY, change)
        out = json.loads(run(root, "--numstat", "-", "--rev", "change", "--base-rev", "main", stdin="1\t0\tsrc/f0.ts\n"))
        self.assertEqual(len(out["files"]), 30)
        self.assertEqual((out["risk"]["tier"], out["risk"]["reasons"][0]["id"]), ("high", "destructive-sql"))
        self.assertTrue(any("package.json" in f for f in out["failures"]), out.get("failures"))

    def test_an_unreadable_base_lets_no_file_list_decide_the_risk(self):
        root = repo_with(POLICY, {})
        risk = risk_of(root, "--numstat", "-", "--rev", "change", "--base-rev", "0" * 40,
                       stdin="1\t0\tsrc/auth/login.py\n")
        self.assertEqual((risk["tier"], risk["reasons"]), ("unknown", []))
        self.assertTrue(risk["failures"], risk)

    def test_repo_turns_off_a_built_in_signal(self):
        off = {"docs/policy/risk-ceiling.yml": "schema: 1\nturn_off: [auth]\n"}
        root = repo_with(off, {"src/auth/session.ts": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual((risk["tier"], risk["rules"]["status"], risk["rules"]["off"]), ("low", "found", ["auth"]))
        sha = git(root, "rev-parse", "--short=7", "main").strip()
        line = run(root, "--base", "main", "--line").strip()
        self.assertTrue(line.endswith(f"; risk=low; risk rules=docs/policy at {sha} (off: auth)"), line)

    def test_repo_raises_a_built_in_signal(self):
        tiers = {"docs/policy/risk-ceiling.yml": "schema: 1\ntiers:\n  deployment: high\n"}
        root = repo_with(tiers, {"deploy/app.yml": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual((risk["tier"], risk["rules"]["status"], risk["rules"]["tiers"]),
                         ("high", "found", {"deployment": "high"}))
        sha = git(root, "rev-parse", "--short=7", "main").strip()
        line = run(root, "--base", "main", "--line").strip()
        self.assertTrue(line.endswith(f"; risk=high (deployment); risk rules=docs/policy at {sha} (tiers: deployment=high)"),
                        line)

    def test_a_change_cannot_turn_off_a_signal_for_itself(self):
        root = repo_with({}, {"docs/policy/risk-ceiling.yml": "schema: 1\nturn_off: [auth]\n",
                              "src/auth/session.ts": "a\n"})
        self.assertEqual([r["id"] for r in risk_of(root, "--base", "main")["reasons"]], ["auth", "risk-rules"])

    def test_an_invalid_off_list_keeps_every_built_in(self):
        bad = {"docs/policy/risk-ceiling.yml": "schema: 1\nturn_off: [auth, nope]\n"}
        plain = risk_of(repo_with(bad, {"src/a.ts": "a\n"}), "--base", "main")
        self.assertEqual((plain["tier"], plain["rules"]["status"], plain["rules"]["off"]), ("unknown", "found", []))
        self.assertIn("docs/policy/risk-ceiling.yml", plain["rules"]["offError"])
        self.assertIn("nope", plain["rules"]["offError"])
        auth = risk_of(repo_with(bad, {"src/auth/a.ts": "a\n"}), "--base", "main")
        self.assertEqual((auth["tier"], [r["id"] for r in auth["reasons"]]), ("unknown", ["auth"]))
        sql = risk_of(repo_with(bad, {"db/1.sql": "DROP TABLE users;\n"}), "--base", "main")
        self.assertEqual(sql["tier"], "high")

    def test_unknown_names_the_rules_that_fired(self):
        bad = {"docs/policy/risk-ceiling.yml": "schema: 1\nturn_off: [nope]\n"}
        line = run(repo_with(bad, {"src/auth/a.ts": "a\n"}), "--base", "main", "--line").strip()
        self.assertIn("; risk=unknown (auth); risk rules=docs/policy at ", line)

    def test_a_bad_off_list_keeps_the_repo_rules_in_the_line(self):
        root = repo_with({**POLICY, "docs/policy/risk-ceiling.yml": "schema: 1\nturn_off: [nope]\n"}, {"src/a.ts": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual((risk["tier"], risk["judgementLines"]), ("unknown", ["H3"]))
        sha = git(root, "rev-parse", "--short=7", "main").strip()
        line = run(root, "--base", "main", "--line").strip()
        self.assertIn(f"; risk=unknown; risk rules=docs/policy at {sha} (off failed: docs/policy/risk-ceiling.yml: turn_off names 'nope'", line)

    def test_failed_repo_rules_void_the_off_list(self):
        root = repo_with({"docs/policy/risk-rules.yml": "schema: 3\n",
                          "docs/policy/risk-ceiling.yml": "schema: 1\nturn_off: [auth]\n"}, {"src/auth/a.ts": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual(([r["id"] for r in risk["reasons"]], risk["rules"]["off"]), (["auth"], []))

    def test_an_unreadable_off_list_names_its_path_once(self):
        root = repo_with({"docs/policy/risk-ceiling.yml/x": "a\n"}, {"src/a.ts": "a\n"})
        error = risk_of(root, "--base", "main")["rules"]["offError"]
        self.assertEqual(error.count("risk-ceiling.yml"), 1, error)

    def test_off_list_beside_repo_rules(self):
        root = repo_with({**POLICY, "docs/policy/risk-ceiling.yml": "schema: 1\nturn_off: [auth]\n"},
                         {"src/auth/a.ts": "a\n", "app/security/a.kt": "a\n"})
        risk = risk_of(root, "--base", "main")
        self.assertEqual(([r["id"] for r in risk["reasons"]], risk["judgementLines"]), (["R1"], ["H3"]))

    def test_custom_rules_dir(self):
        root = repo_with({"policy/risk-rules.yml": RULES, "policy/risk.md": RUBRIC},
                         {"app/security/a.kt": "a\n", "docs/policy/risk.md": "x\n"})
        risk = risk_of(root, "--base", "main", "--risk-rules", "policy")
        self.assertEqual([r["id"] for r in risk["reasons"]], ["R1"])
        self.assertEqual(risk["rules"]["dir"], "policy")

    def test_rules_dir_must_stay_inside_the_repo(self):
        root = repo_with({}, {})
        for bad in ("/etc", " /etc", "../x", "a/../../b", "a\\b", "", "~/policy"):
            with self.subTest(bad=bad):
                proc = subprocess.run([sys.executable, str(ROUTE), "--lenses", str(REPO / "core" / "lenses"), "--base", "main", "--risk-rules", bad],
                                      cwd=root, capture_output=True, text=True)
                self.assertEqual(proc.returncode, 2)
                self.assertIn("--risk-rules", proc.stderr)


class TestLine(unittest.TestCase):
    def test_high(self):
        root = repo_with(POLICY, {"src/auth/session.ts": "a\n", "app/security/a.kt": "a\n"})
        sha = git(root, "rev-parse", "--short=7", "main").strip()
        line = run(root, "--base", "main", "--line").strip()
        self.assertTrue(line.endswith(
            f"wide reach=unknown; risk=high (auth, R1); risk rules=docs/policy at {sha}"), line)

    def test_medium_names_its_rules(self):
        root = repo_with({}, {"src/auth/session.ts": "a\n"})
        line = run(root, "--base", "main", "--line").strip()
        self.assertTrue(line.endswith("; risk=medium (auth); risk rules=none"), line)

    def test_low_without_rules(self):
        root = repo_with({}, {"src/a.ts": "a\n"})
        line = run(root, "--base", "main", "--line").strip()
        self.assertTrue(line.endswith("; risk=low; risk rules=none"), line)

    def test_unknown_names_the_failure(self):
        root = repo_with({"docs/policy/risk-rules.yml": "schema: 3\n"}, {"src/a.ts": "a\n"})
        line = run(root, "--base", "main", "--line").strip()
        self.assertTrue(line.endswith("; risk=unknown; risk rules=failed "
                                      "(docs/policy/risk-rules.yml: unsupported schema 3, expected 1 or 2)"), line)

    def test_a_failure_keeps_the_line_one_code_span(self):
        root = repo_with({"docs/policy/risk-rules.yml": "schema: 1\n- x\n"}, {"src/a.ts": "a\n"})
        line = run(root, "--base", "main", "--line").strip()
        self.assertIn("risk rules=failed (", line)
        self.assertNotIn("`", line)
        self.assertNotIn("\n", line)

    def test_rule_ids_keep_the_line_one_code_span(self):
        rules = RULES.replace("id: R1", "id: 'R`1'")
        root = repo_with({"docs/policy/risk-rules.yml": rules, "docs/policy/risk.md": RUBRIC}, {"app/security/a.kt": "a\n"})
        line = run(root, "--base", "main", "--line").strip()
        self.assertIn("risk=high (R'1)", line)
        self.assertNotIn("`", line)

    def test_no_risk_leaves_the_verdict_out(self):
        root = repo_with({}, {"src/auth/a.ts": "a\n"})
        line = run(root, "--base", "main", "--line", "--no-risk").strip()
        self.assertTrue(line.endswith("; wide reach=unknown"), line)
        self.assertNotIn("risk", json.loads(run(root, "--base", "main", "--no-risk")))

    def test_no_risk_resolves_no_risk_source(self):
        root = repo_with({}, {"src/a.ts": "a\n"})
        cwd, out = os.getcwd(), io.StringIO()
        os.chdir(root)
        self.addCleanup(os.chdir, cwd)
        boom = R.RouteError("the risk source was resolved")
        with mock.patch.object(R.RiskSource, "for_git", side_effect=boom), redirect_stdout(out):
            code = R.main(["--lenses", str(REPO / "core" / "lenses"), "--staged", "--no-risk", "--line"])
        self.assertEqual(code, 0)
        self.assertNotIn("risk=", out.getvalue())

    def test_no_risk_refuses_risk_out(self):
        root = repo_with({}, {})
        proc = subprocess.run([sys.executable, str(ROUTE), "--lenses", str(REPO / "core" / "lenses"), "--base", "main", "--no-risk", "--risk-out", str(root / "r.json")],
                              cwd=root, capture_output=True, text=True)
        self.assertEqual(proc.returncode, 2)
        self.assertIn("--risk-out cannot go with --no-risk", proc.stderr)

    def test_bench_parser_keeps_the_risk_fields(self):
        sys.path.insert(0, str(REPO / "bench"))
        try:
            spec = importlib.util.spec_from_file_location("export", REPO / "bench" / "export.py")
            export = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(export)
        finally:
            sys.path.remove(str(REPO / "bench"))
        root = repo_with({}, {"src/auth/a.ts": "a\n"})
        line = run(root, "--base", "main", "--line").strip()
        found = export.ROUTING_LINE.search(f"- Routing: `{line}`\n").group(0)
        self.assertEqual(found, line)


class TestSummaryGuide(unittest.TestCase):
    def test_a_later_summary_call_keeps_the_drafts_risk(self):
        text = (REPO / "skills" / "gadfly-review-pr" / "references" / "summary.md").read_text(encoding="utf-8")
        para = next(line for line in text.splitlines() if line.startswith("**The risk field.**"))
        later = next(s for s in para.split(". ") if "every call after the round's first" in s)
        self.assertIn("whatever the risk setting or the routing outcome", later)
        self.assertIn('MUST send the draft\'s current `risk` from `loupe show --run "$RUN" --json`', later)
        self.assertIn("`--expect-version`", later)
        self.assertNotIn("skip the rest of this paragraph", text)
        self.assertNotIn("without the scratch file", para)

    def test_a_first_call_never_replaces_a_drafts_risk(self):
        text = (REPO / "skills" / "gadfly-review-pr" / "references" / "summary.md").read_text(encoding="utf-8")
        first = next(line for line in text.splitlines() if line.startswith("The round's first call"))
        self.assertIn("the draft has no `risk`", first)
        self.assertIn("`--expect-version`", first)

    def test_a_raised_risk_is_saved_before_findings_are_filed(self):
        text = (REPO / "skills" / "gadfly-review-pr" / "references" / "summary.md").read_text(encoding="utf-8")
        first = next(line for line in text.splitlines() if line.startswith("The round's first call"))
        self.assertIn("before Step 10's `add`", first)
        rows = (REPO / "skills" / "gadfly-review-pr" / "references" / "open-round.md").read_text(encoding="utf-8")
        row = next(line for line in rows.splitlines() if "findings present" in line and "`$SUMMARY_SET` false" in line)
        self.assertIn("raise", row)

    def test_the_raise_reaches_the_sent_tier(self):
        text = (REPO / "skills" / "gadfly-review-pr" / "references" / "summary.md").read_text(encoding="utf-8")
        first = next(line for line in text.splitlines() if line.startswith("The round's first call"))
        self.assertIn("set `tier` to the raised tier", first)
        self.assertIn("MUST NOT write `not-high`", first)
        routing = (REPO / "core" / "references" / "routing.md").read_text(encoding="utf-8")
        self.assertIn('"raised risk to <tier>: <evidence>"', routing)
        self.assertIn("from `unknown` to `high` only", routing)
        self.assertIn("at most to its own tier", routing)

    def test_an_older_loupe_gets_no_new_tier(self):
        text = (REPO / "skills" / "gadfly-review-pr" / "references" / "summary.md").read_text(encoding="utf-8")
        first = next(line for line in text.splitlines() if line.startswith("The round's first call"))
        self.assertIn("`loupe summary --help | grep -qw medium`", first)
        self.assertIn("`risk: not sent, loupe predates low and medium`", first)
        self.assertIn("When the tier to send is `low` or `medium`, also check", first)
        self.assertIn("A `high` or `unknown` tier needs no second check", first)

    def test_a_resumed_draft_rebuilds_its_risk_from_the_capture(self):
        text = (REPO / "skills" / "gadfly-review-pr" / "references" / "open-round.md").read_text(encoding="utf-8")
        self.assertIn(".target.baseSha", text)
        row = next(line for line in text.splitlines() if "findings present" in line and "`$SUMMARY_SET` false" in line)
        self.assertIn("`…-risk.json`", row)
        self.assertIn("Step 6's stat and routing", row)
        self.assertIn("even when the scratchpad holds it", row)


class TestBytecode(unittest.TestCase):
    def test_routing_writes_no_bytecode_beside_the_scripts(self):
        with tempfile.TemporaryDirectory() as tmp:
            scripts = Path(tmp) / "scripts"
            shutil.copytree(SCRIPTS, scripts, ignore=shutil.ignore_patterns("__pycache__"))
            env = {k: v for k, v in os.environ.items() if k != "PYTHONDONTWRITEBYTECODE"}
            facts = json.dumps({"files": [{"path": "a.ts", "additions": 1, "deletions": 0, "system": "."}], "signals": [],
                                "wideReach": "unknown"})
            proc = subprocess.run([sys.executable, str(scripts / "route.py"), "--lenses", str(REPO / "core" / "lenses"),
                                   "--facts", "-", "--no-risk"], input=facts, capture_output=True, text=True, env=env,
                                  cwd=tmp)
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual(list(scripts.rglob("__pycache__")), [])


if __name__ == "__main__":
    unittest.main()
