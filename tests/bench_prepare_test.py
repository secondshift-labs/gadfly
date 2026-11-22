"""bench/prepare.py: build the CRB clone and the case checkouts a first run reads."""
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
PREPARE = REPO / "bench" / "prepare.py"

# Stand-ins for the harness modules, with the interface of the harness that has crb.py --materialize.
# Each records its calls in a log next to the bench copy. STUB_FAIL names a case whose build fails,
# and STUB_EMPTY a case whose build leaves a checkout that require rejects.
CRB = '''
import json, os
from pathlib import Path
import corpus
REPO = Path(__file__).resolve().parents[2]
CHECKOUTS = REPO / "evals" / "corpus" / "checkouts"
MANIFESTS = [REPO / "evals" / "corpus" / n for n in ("crb-pilot.json", "crb-large.json")]
LOG = REPO.parent / "calls.jsonl"
def log(*call):
    with LOG.open("a") as f:
        f.write(json.dumps(list(call)) + "\\n")
def clone():
    log("clone")
    return REPO / "evals" / ".workspace" / "crb"
def manifest_cases(manifests):
    return {c["id"]: c for m in manifests for c in json.loads(Path(m).read_text())["cases"]}
def materialize_all(manifests, names=None, checkouts=None):
    log("materialize_all", [Path(m).name for m in manifests], names)
    bad = 0
    for name in names:
        if name == os.environ.get("STUB_FAIL"):
            print(f"{name:28} FAILED   fetch refused")
            bad += 1
            continue
        (CHECKOUTS / name / ".git").mkdir(parents=True)
        if name != os.environ.get("STUB_EMPTY"):
            (CHECKOUTS / name / ".git" / "built").write_text(name)
        print(f"{name:28} built")
    return 1 if bad else 0
'''
CORPUS = '''
import json
from pathlib import Path
LOG = Path(__file__).resolve().parents[3] / "calls.jsonl"
class CheckoutMissing(Exception):
    pass
def require(dest, case):
    with LOG.open("a") as f:
        f.write(json.dumps(["require", case["id"]]) + "\\n")
    if not (Path(dest) / ".git" / "built").is_file():
        raise CheckoutMissing(f"{dest} does not hold the checkout {case['id']} pins")
    return Path(dest)
'''
# The f4e3f8d harness: no materialize_all, and a require that takes no case.
OLD_CRB = '''
from pathlib import Path
REPO = Path(__file__).resolve().parents[2]
LOG = REPO.parent / "calls.jsonl"
def clone():
    LOG.open("a").write('["clone"]\\n')
'''
OLD_CORPUS = '''
def require(dest):
    return dest
'''


class PrepareTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        # The harness resolves its own path, and on macOS /var is a link to /private/var.
        self.tmp = Path(tmp.name).resolve()
        self.bench = self.tmp / "copy" / "bench"
        self.harness = self.bench / "evals" / "harness"
        self.harness.mkdir(parents=True)
        (self.harness / "crb.py").write_text(CRB)
        (self.harness / "corpus.py").write_text(CORPUS)
        corpus = self.bench / "evals" / "corpus"
        corpus.mkdir()
        (corpus / "crb-pilot.json").write_text(json.dumps(
            {"cases": [{"id": "cal-com-1", "mode": "pr"}, {"id": "sentry-2", "mode": "pr"}]}))
        (corpus / "crb-large.json").write_text(json.dumps(
            {"cases": [{"id": "sentry-2-pad", "mode": "padded"}, {"id": "greptile-3", "mode": "pr"}]}))
        self.checkouts = corpus / "checkouts"

    def prepare(self, *cases, bench=None, **env):
        cases_file = self.tmp / "cases.txt"
        # No final newline, to check that the last case still counts.
        cases_file.write_text("\n".join(cases))
        return subprocess.run([sys.executable, str(PREPARE), "--bench-dir", str(bench or self.bench),
                               "--cases", str(cases_file)], capture_output=True, text=True, timeout=60,
                              env={**os.environ, **env})

    def calls(self):
        log = self.tmp / "copy" / "calls.jsonl"
        return [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []

    def test_clones_crb_then_builds_and_checks_every_case_padded_included(self):
        p = self.prepare("cal-com-1", "sentry-2-pad", "greptile-3")
        self.assertEqual(p.returncode, 0, p.stderr)
        names = ["cal-com-1", "sentry-2-pad", "greptile-3"]
        self.assertEqual(self.calls(), [["clone"],
                                        ["materialize_all", ["crb-pilot.json", "crb-large.json"], names],
                                        *(["require", n] for n in names)])
        self.assertIn("sentry-2-pad                 built", p.stdout)
        self.assertIn("3/3 cases checked", p.stdout)

    def test_a_failed_build_is_named_and_exits_2(self):
        p = self.prepare("cal-com-1", "sentry-2-pad", STUB_FAIL="sentry-2-pad")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("sentry-2-pad", p.stderr)
        self.assertIn("FAILED", p.stdout)

    def test_a_checkout_that_require_rejects_is_named_and_exits_2(self):
        p = self.prepare("cal-com-1", "greptile-3", STUB_EMPTY="greptile-3")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("greptile-3", p.stderr)
        self.assertNotIn("cal-com-1", p.stderr)

    def test_a_case_in_no_manifest_is_refused_before_any_build(self):
        p = self.prepare("cal-com-1", "nope-9")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("nope-9", p.stderr)
        self.assertEqual(self.calls(), [])

    def test_a_harness_without_the_builder_is_refused_before_any_write(self):
        (self.harness / "crb.py").write_text(OLD_CRB)
        (self.harness / "corpus.py").write_text(OLD_CORPUS)
        p = self.prepare("cal-com-1")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("crb.py --materialize", p.stderr)
        self.assertIn("bench/source.json", p.stderr)
        self.assertEqual(self.calls(), [])
        self.assertFalse(self.checkouts.exists())

    def test_a_missing_bench_copy_names_the_fetch(self):
        p = self.prepare("cal-com-1", bench=self.tmp / "nowhere" / "bench")
        self.assertEqual(p.returncode, 2, p.stderr)
        self.assertIn("mise run bench:fetch", p.stderr)
        self.assertNotIn("Traceback", p.stderr)


if __name__ == "__main__":
    unittest.main()
