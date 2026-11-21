# Codex harness

## Overview

This folder adapts gadfly to Codex. [runtime.md](./runtime.md) is the prose that a skill reads at its first step in Codex. It maps the skills' Claude Code mechanics onto Codex, and it names native Codex agents as the first choice for a review job.

`review-agent.py` is the fallback that `runtime.md` names for when native agents are unavailable. It is a command-line launcher that runs one agent contract (`reviewer`, `verifier` or `codebase-reviewer`) as a fresh `codex exec` job under a read-only permission profile, and it keeps the job's files in a job directory. `models.toml` and `permissions.json` are its two config files.

## Interface

### Command line

```sh
python3 "<root>/harnesses/codex/review-agent.py" \
  --role <role> --root <root> --cwd <dir> --prompt <file> --output <new-dir> [--timeout <seconds>]
```

| Flag | Type | Required | Meaning |
|---|---|---|---|
| `--role` | `reviewer`, `verifier` or `codebase-reviewer` | yes | Selects the table in `models.toml` and the contract `agents/<role>.md` under `--root`. `[review-agent.py:main --role]` |
| `--root` | path | yes | The gadfly root. The script reads `harnesses/codex/models.toml`, `harnesses/codex/permissions.json` and the contract under this path, not beside its own file. `[review-agent.py:main --root]` |
| `--cwd` | path | yes | The folder that the job reviews. The child receives it as `--cd`. `[review-agent.py:main --cwd]` |
| `--prompt` | path | yes | The task brief. Its text goes at the end of the prompt, under a `## Task brief` heading. `[review-agent.py:main --prompt]` |
| `--output` | path | yes | The job directory. The script creates it. `[review-agent.py:main --output]` |
| `--timeout` | integer | no, default `900` | Seconds allowed for the whole child run. `[review-agent.py:main --timeout]` |

### Functions

- `toml(value)` renders a dict as an inline TOML table and any other value with `json.dumps`. Its one use is the `-c permissions=` override. `[review-agent.py:toml]`
- `prepare(args)` returns `(cmd, prompt)`: the child's argument list and the full prompt. It reads the config and the contract, runs the model and `sandbox_mode` checks, and writes nothing. `[review-agent.py:prepare]`
- `main()` parses the flags, validates, runs the child, and returns the exit code. `[review-agent.py:main]`

### Exit codes

- `0`: the child exited with 0 and `report.md` holds non-blank text. `[review-agent.py:main success]`
- `1`: the child failed or left no report (`failed`), the run timed out or was interrupted (`interrupted`), or the script caught an `OSError`, a `ValueError` or a `subprocess.CalledProcessError`. The last case prints `codex-review-agent: <message>` on stderr. `[review-agent.py:main]`
- `2`: a flag error. It comes from `parser.parse_args()`, which runs before the `try`, so argparse reports it itself. `[review-agent.py:main parser]`
- An exception that `main` does not catch, such as a `KeyError` for a missing config key, ends the run with a traceback and status 1. `[review-agent.py:main]`

### Job directory

Everything below is inside `--output`.

| Entry | Written by | Holds |
|---|---|---|
| `request.md` | the script | The full prompt that the child reads on stdin. `[review-agent.py:main request.md]` |
| `runtime/` | the script | A folder with mode `0o700`, passed to the child as `TMPDIR`. `[review-agent.py:main TMPDIR]` |
| `events.jsonl` | the child | The child's stdout. `[review-agent.py:main events.jsonl]` |
| `stderr.log` | the child | The child's stderr. `[review-agent.py:main stderr.log]` |
| `report.md` | the child | The path given to `--output-last-message`. The script only reads it. `[review-agent.py:prepare --output-last-message]` |
| `status.json` | the script | One JSON line with `role`, `cwd`, `state` and `pid`, plus `returncode` after a normal child exit. An `interrupted` status has no `returncode`. `state` is `running`, `complete`, `failed` or `interrupted`. `[review-agent.py:main status]` |

After a normal child exit the script prints `<role>: <state>; recover output at <output>` on stdout. `[review-agent.py:main]`

### Child command

`prepare` builds this command, in this order. The prompt goes to the child's stdin. `[review-agent.py:prepare cmd]`

```text
codex exec --ephemeral --json --cd <cwd> --model <model>
  -c model_reasoning_effort="<effort>"
  -c approval_policy="never"
  -c approvals_reviewer="user"
  -c default_permissions="gadfly-review"
  -c permissions={"gadfly-review"={"extends"=":read-only", "filesystem"={"<path>"="deny", ...}, "network"={"enabled"=false}}}
  -c agents.enabled=false
  -c mcp_servers={}
  -c features.apps=false
  -c features.plugins=false
  -c features.hooks=true
  -c project_doc_fallback_filenames=["CLAUDE.md"]
  -c project_doc_max_bytes=131072
  --output-last-message <output>/report.md -
```

The prompt is a fixed preamble that names the role and forbids spawning agents, changing files, writing to services and publishing, then the contract body, then the task brief. `[review-agent.py:prepare prompt]`

### Config files

- `models.toml` has one table per agent: `[reviewer]`, `[verifier]` and `[codebase-reviewer]`. Each has `model` and `model_reasoning_effort`. The selected role's `model` becomes `--model`, and its `model_reasoning_effort` becomes the `-c model_reasoning_effort=` override. `[models.toml:[reviewer].model]`, `[review-agent.py:prepare choice]`
- `permissions.json` has one key, `deny`, a list of rule strings. The script turns its `Read(<path>)` rules into the `filesystem` map of the permission profile. `[permissions.json:deny]`, `[review-agent.py:prepare denies]`
- `runtime.md` tells a native Codex agent run to read `models.toml` as well. That path is prose, and no code here enforces it.

## Invariants

- `--timeout` MUST be from 1 to 1800. Otherwise the run fails with `timeout must be between 1 and 1800 seconds`. `[review-agent.py:main --timeout]`
- `--cwd` MUST exist and MUST be inside a git work tree. The script resolves it strictly and runs `git -C <cwd> rev-parse --show-toplevel`. `[review-agent.py:main --cwd]`
- `--output` MUST resolve to a path outside that git top level. Otherwise the run fails with `output must be outside the reviewed repository`. `[review-agent.py:main --output]`
- `--output` MUST NOT exist yet. The script creates it with `mkdir(parents=True, mode=0o700, exist_ok=False)`. `[review-agent.py:main --output]`
- Every check, including all of `prepare`, runs before the first write. A run that a check refuses leaves no job directory. `[review-agent.py:main]`
- On every run, whatever the role, `[reviewer].model` and `[codebase-reviewer].model` MUST each differ from `[verifier].model`. The errors are `reviewer and verifier models must differ` and `codebase-reviewer and verifier models must differ`. `[review-agent.py:prepare]`, `[models.toml:[verifier].model]`
- `models.toml` MUST hold all three tables, each with `model`. The selected role's table MUST also hold `model_reasoning_effort`, which the script reads from no other table. `permissions.json` MUST hold `deny`. A missing one raises `KeyError`, which `main` does not catch. `[review-agent.py:prepare choices]`, `[review-agent.py:prepare deny]`
- The `--role` choices are fixed in code. A new table in `models.toml` cannot be selected until `--role` lists it. `[review-agent.py:main --role]`
- The contract body is the text after the second `---` in `agents/<role>.md`, so the code assumes that the file opens with frontmatter and that the frontmatter holds no other `---`. `[review-agent.py:prepare contract]`
- The run is refused when a config file has a top-level `sandbox_mode` key. The files checked are `config.toml` under `CODEX_HOME` (default `~/.codex`), `/etc/codex/config.toml`, and `.codex/config.toml` in `--cwd` and in each of its parent folders. The error is `<path> uses legacy sandbox_mode; migrate it before using the review profile`. The script only reads these files. `[review-agent.py:prepare CODEX_HOME]`
- Only a `deny` rule of the form `Read(<path>)` reaches the child. The script drops a trailing `/**`, expands `~`, and maps the path to `"deny"`. It skips every other rule form, which today is every `Bash(...)` rule in `permissions.json`. `[review-agent.py:prepare denies]`, `[permissions.json:deny]`
- On Linux (`sys.platform` starts with `linux`), a `Read(<path>)` rule is kept only when it ends in `/**` and the expanded path is an existing folder. On any other platform every `Read(<path>)` rule is kept, with no check that the path exists. `[review-agent.py:prepare sys.platform]`
- The permission profile is fixed in code: it is named `gadfly-review`, extends `:read-only`, and sets `network.enabled` to false. The approval and feature overrides in the child command are fixed in code as well. Neither config file can change them. `[review-agent.py:prepare profile]`
- The child starts in its own session (`start_new_session=True`), so its pid is also its process group id. On `subprocess.TimeoutExpired` or `KeyboardInterrupt` during the run, the script sends `SIGTERM` to that group, waits up to 5 seconds, sends `SIGKILL` if the child is still alive, records `interrupted`, and returns 1. `[review-agent.py:main os.killpg]`
- `state` is `complete` only when the child's return code is 0 and `report.md` exists with non-blank text. Any other normal exit is `failed`. `[review-agent.py:main success]`
- Each status write goes to `.status.tmp` and then replaces `status.json`. `[review-agent.py:main save]`
- The first status write comes after the child starts. When the child cannot start, such as when `codex` is not on `PATH`, the job directory holds `request.md`, `runtime/` and empty logs, with no `status.json`, and the script returns 1. `[review-agent.py:main subprocess.Popen]`
- The script imports `tomllib`, so it needs Python 3.11 or later. `[review-agent.py:tomllib]`

## Side Effects

- **Disk writes:** inside `--output`: the folder itself, `request.md`, `runtime/`, `events.jsonl`, `stderr.log`, `.status.tmp` and `status.json`. The child writes `report.md`. The one write outside it is any missing parent folder of `--output`, which `mkdir(parents=True)` creates with the default mode. `[review-agent.py:main --output]`
- **Disk reads:** `harnesses/codex/models.toml`, `harnesses/codex/permissions.json` and `agents/<role>.md` under `--root`, the `--prompt` file, the `config.toml` files that the `sandbox_mode` check names, and `report.md` after the child exits. `[review-agent.py:prepare]`
- **Subprocesses:** `git -C <cwd> rev-parse --show-toplevel`, with its output captured, and then the `codex exec` child. `[review-agent.py:main subprocess.run]`, `[review-agent.py:main subprocess.Popen]`
- **Signals:** `SIGTERM` and then `SIGKILL` to the child's process group, only on a timeout or an interrupt. `[review-agent.py:main os.killpg]`
- **Environment:** the script reads `CODEX_HOME`. The child gets the parent's environment with `TMPDIR` set to `<output>/runtime`. The script's own environment does not change. `[review-agent.py:prepare CODEX_HOME]`, `[review-agent.py:main TMPDIR]`
- **Output streams:** one status line on stdout after a normal child exit, and `codex-review-agent: <message>` on stderr for a caught error. `[review-agent.py:main]`
- **Network:** the script opens no connection itself, and it sets `network.enabled` to false in the child's profile. What the `codex` binary does with the network is not visible in this code. `[review-agent.py:prepare profile]`

## Verification

- Run: `mise run check`
- The tests for `review-agent.py` are in `tests/codex_runtime_test.py`, and `mise run check` runs them.
