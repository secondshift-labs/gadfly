# The queue's recorded comparison

This folder holds what the queue skill's script printed for a fixed queue. `internal/queue/compare_test.go` requires the same bytes from the Go code, against the same stand-in `gh` and at the same time.

## What was recorded

- **The script:** `scripts/pr-queue` of the queue skill with its two modules, `lib/classify.js` and `lib/report.js`, as they are at commit `d49be89`, the commit that added them. They did not change between that commit and the recording. The skill's folder was `skills/pr-queue` then, and is `skills/gadfly-pr-queue` now.
- **The tools:** Node v26.10.0 and jq 1.6.
- **The time:** 2026-08-28T12:00:00Z. The script reads the time from `date`, so the recording puts the stand-in [bin/date](./bin/date) first on `PATH`. The Go test hands the same time to the code.
- **The organizations:** `GITHUB_ORGS='acme acme-internal'`.
- **The order of the pull requests:** `LC_ALL=C`. The script orders the keys of the pull requests with `sort -u`, in the machine's locale. The Go code orders them by bytes on every machine, which is what `C` gives the script.

## The files

| File | What it holds |
|---|---|
| [bin/gh](./bin/gh) | The stand-in `gh`. It answers `auth status`, the viewer's login, the three searches and the detail calls from the files in `gh/`, and it calls nothing on the network. |
| `gh/viewer.txt` | The login that `gh` prints for the viewer. |
| `gh/search-*.json` | The answer of each search: the pull requests that ask for the viewer's review, the ones that the viewer reviewed, and the viewer's own. |
| `gh/details-*.json` | The answer of each detail call, named by the first pull request of the call. A call's list is in the order that `gh`'s filter gives, which is the order of the aliases as text: `p0`, `p1`, `p10`. |
| `reviews.golden.json`, `mine.golden.json`, `all.golden.json` | What `pr-queue reviews`, `mine` and `all` printed. |
| `report.golden`, `report_reviews.golden`, `report_mine.golden` | What `pr-queue report`, `report reviews` and `report mine` printed. |
| `calls.golden` | The calls that the stand-in `gh` received in one run of `pr-queue all`, each argument on a line with its number. |

Every name in the answers is made up: the organizations, the repositories, the logins, the titles and the ticket keys. Keep it so. Do not refresh the answers from a real queue.

## What the answers cover

Twenty-nine pull requests wait on the viewer, so their details take two calls. Among them are each bucket; a pull request that nobody asked the viewer about; one whose author is gone; a title with `<`, `&` and quotes, and one with an emoji and the control token `NOTE-PENDING`; a login long enough to drop a field from its line; pull requests with the same head time, whose order is then the order of the calls; repositories whose names sort differently by bytes and by a locale; and one from outside the organizations, which the classifier drops. Nine are the viewer's own, with each signal.

## Recording again

The script is gone from the repository. Commit `6cb3d8e` is the last that holds it. To record again, bring it back from there, run the recording, and remove it again:

```
git checkout 6cb3d8e -- skills/gadfly-pr-queue/scripts
sh internal/queue/testdata/record.sh
git rm -r -q -f skills/gadfly-pr-queue/scripts
```

These files are the only record of what the script printed. A golden file is never edited by hand.
