# Bench samples

Real files from the WSL bench machine, for test fixtures. They come from one public CRB case, `cal-com-10600`, run 1 of the `gadfly-candidate-2d6ab2a4ae60` arm in the gate label `gadfly-bench-20261117-215501`. This folder MUST be removed before `benchmark` merges.

- `run-1.json`: the harness run record from `variance/gadfly-candidate-2d6ab2a4ae60/cal-com-10600/delegated/run-1.json`.
- `launcher-record.json`: the launcher record `20261117T215503-a0241c50.json` from the run store for that run.
- `launcher-events-head50.jsonl`: the first 50 lines of that record's events file. The whole file has 161 lines.
- `judge-evaluations.json`: the judge's `evaluations.json` for the whole label, from `results/claude-opus-4-5-20251101-batched-cli/`.
- `label-listing.txt`: `find -maxdepth 4` of the label folder under `crb-run/`.

The home folder in every path is rewritten to `/home/user`. Nothing else is changed.
