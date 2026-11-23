# Gadfly bench regression check

This directory holds the regression check that gates each gadfly release. It runs the gadfly-review-local skill in two configurations against the CRB bench's 16 stored cases, scores the result with the bench's Opus judge, and reports PASS or FAIL by the D5 = A rule.

## At a glance

- The runbook below takes a fresh machine from nothing to a recorded gate in 12 steps.
- Setup costs no quota: about 3 minutes and 3.2 GB for the bench data, plus three browser logins.
- A first gate on a fresh machine runs both arms and costs about 70% of the weekly quota.
- Only one gate runs on a machine at a time, and `bench:prepare` MUST NOT run during a gate.
- A skipped Docker test is not a passing one.

## Documentation

- [Runbook](../docs/bench/runbook.md): a fresh machine to a recorded gate in 12 steps.
- [Reference](../docs/bench/reference.md): setup, the baseline, the bench data, containers, the dry run, the full run, the judge, variants, the pass rule, the ledger, tests and failure causes.
