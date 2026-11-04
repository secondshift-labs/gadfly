---
applies-to:
  - ".github/workflows/*.yml"
  - "action.yml"
  - "action.yaml"
  - "any .sh file that a workflow run step invokes"
---

# GitHub Actions & Shell Review Checklist

Stack-specific review criteria for GitHub Actions workflows, composite actions, and the shell inside them. The reviewer agent loads this when the diff touches `.github/workflows/*.yml`, an `action.yml`, or a `.sh` script those call.

Seeded from hazards measured on real reviews rather than from the docs, so it is deliberately narrower than the docs and MUST grow as the retro records more. An entry here is a *class* of bug that got past a review, not a style preference.

## Stack identification

- `.github/workflows/*.yml` → workflow: read `on:` for the trigger surface, and `permissions:` for whether the default token is scoped down
- `action.yml` / `action.yaml` with `runs.using: composite` → composite action: its steps do **not** share the workflow job step schema, and its inputs behave differently (below)
- `runs.using: docker` / `node20` → a different failure surface again; the shell entries below do not apply
- Reusable workflows (`on: workflow_call`) → the caller decides `permissions` and secrets; a finding about either belongs to the caller, not the callee
- `.sh` invoked from a `run:` step → read the script *and* the invoking step; `set -e` state crosses that boundary in one direction only (below)

## Inputs and expressions

- **Action inputs are always strings, and every non-empty string is truthy.** `if: inputs.verbose` runs the step when the caller passed `"false"`, because the expression evaluator only treats the empty string as false. Compare explicitly — `if: inputs.verbose == 'true'`. This is the single most common composite-action defect: the wrong branch runs and nothing fails, so it survives until someone reads the log.
- **A default does not make an input present.** An input the caller omits is the empty string, not the default, unless the `default:` key is declared in the action's own metadata. A `${{ inputs.x || 'fallback' }}` in the workflow and a `default:` in `action.yml` are not the same mechanism, and only the second is visible to `if:`.
- **Expression interpolation happens before the shell sees the line.** `run: echo "${{ github.event.pull_request.title }}"` splices attacker-controlled text into the script body — a title containing `"; curl …` executes. Pass it through `env:` and reference `"$TITLE"` instead, which the shell quotes rather than the templater.

## Passing values between steps and jobs

- **`echo "x=$(cmd)" >> "$GITHUB_OUTPUT"` cannot fail.** The exit status belongs to `echo`, so a failing `cmd` yields an empty `x` and a green step, and the defect surfaces one job later as an empty input to something that needed a value. `set -e` does not help: it inspects `echo`. Assign first, check the status, then write — `x=$(cmd)` on its own line.
- **Caller-controlled values MUST use the heredoc form.** `echo "body=$VALUE" >> "$GITHUB_OUTPUT"` with a `$VALUE` containing a newline writes a second, attacker-chosen `key=value` line. The same applies to `$GITHUB_ENV`, where the injected key can be `PATH` or `LD_PRELOAD`. Use the delimiter form, and the delimiter MUST be one the value cannot contain (a random one, not `EOF`), or the value closes it early and the injection is back.
- **`needs.<job>.outputs` is unreadable from a job that did not run.** A consumer gated only on `needs:` is *skipped*, not failed, when the producer fails — so a cleanup or reporting job silently does nothing on exactly the runs that needed it. It needs `if: always()` (or `if: !cancelled()`, which is usually the one meant) to observe the failure at all.
- **A job's outputs survive a later step's failure, and a step's do not.** Outputs are collected per step as it completes, so an output set in step 2 is readable after step 3 fails — a fact that cuts both ways, and a finding that assumes either direction has to say which.
- **`continue-on-error: true` on a composite step passes the whole action.** It is supported there, which is the trap: the runner records the step as failed but the action, and therefore the calling job, reports success. Anything downstream reading `steps.<id>.outcome` still sees `failure`, so an advisory step MUST be paired with a consumer that reads `outcome` — otherwise the step is not advisory, it is ignored.

## Artifacts

- **`actions/upload-artifact` fails on a duplicate name.** Since v4 the default is `overwrite: false`, and a second upload under a name already used in that run is a hard failure, not a merge. A matrix leg that names its artifact without the matrix key in it fails every leg but the first.
- **`if-no-files-found: ignore` hides the miss entirely.** The default is `warn`, which at least prints. Setting `ignore` turns a glob that matched nothing — a renamed output directory, a build that did not run — into a green step and an empty download, and the download side has no way to tell that from a genuinely empty result.

## Shell semantics inside `run:`

- **`set -uo pipefail` inside a script does not clear an inherited `-e`.** `set -e` can only be turned off by `set +e`; naming the other two options does not reset the first. A script written to check statuses itself, invoked from a step whose shell already carries `-e`, exits at the first non-zero command instead — so the error handling it does contain never runs. Read the invoking step's `shell:` before judging a script's error handling: `bash` runs with `-e`, `bash {0}` does not.
- **`< <(...)` hides the right-hand side's exit status from both `set -e` and `pipefail`.** Process substitution is not a pipeline, so `while read …; do …; done < <(cmd)` treats a failing `cmd` as an empty input and the loop body simply never runs. Neither option catches it — the status is only reachable via `wait $!` or by writing to a temporary file first. A loop that "found nothing" is the symptom.
- **A pipeline's status is its last command's without `pipefail`.** `cmd | tee log` is green when `cmd` dies, and `set -e` sees only `tee`. The default `shell: bash` sets `pipefail`; a `shell: sh`, `shell: bash {0}`, or a script with its own `#!/bin/sh` does not.
