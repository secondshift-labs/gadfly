# Maintenance scripts

## Overview

`scripts/` holds the tooling that guards the gadfly package and its release. Nothing here runs during a review. The `mise` tasks, the git hooks, and the tests in `tests/` run these files.

- `check_package.py` is the package check. It applies ten rules to the package's Markdown, frontmatter, versions, and skill files, and to the bench's results ledger. It is the first command of `mise run check`. `[mise.toml:tasks.check]`
- `skill_stubs.py` writes each skill's `SKILL.md` from the skill's guide and the text of the stub, and checks that the files in the tree are what it would write. The check is the second command of `mise run check`. `[mise.toml:tasks.check]`
- `check_commit_msg.py` is the commit-msg hook. It refuses a commit subject that is not a Conventional Commit. `[lefthook.yml:commit-msg]`
- `release_gate.py` is the release gate. It refuses a pending release whose method has no recorded regression pass in `bench/passes.txt`.
- `release.sh` is the release command behind `mise run release`. It runs the gate and the package check on the release pull request's branch, then pushes that branch's head to `main` on `origin`. `[mise.toml:tasks.release]`
- `deny-strings.txt` is the deny list that `check_package.py` loads. It is config, not code.

`scripts/` has no tracked subdirectories. `docs/releasing.md` gives the release procedure that the gate and the release command belong to.

## Interface

### `check_package.py`

Command line:

- `python3 scripts/check_package.py [--root <dir>]`. `--root` names the package root to check. Without it, the root is the parent of the script's own folder. `[check_package.py:--root]`
- Exit 0: it prints `check-package: OK (<n> scan directories, 10 rules)`. `[check_package.py:main]`
- Exit 1: it prints one `<file>:<line>: [<rule>] <message>` line per failure, sorted, then a blank line and a `check-package: <N> failure(s) — <rule>:<n>, ...` summary with the rules sorted. A run that ends in an uncaught exception also exits 1, with a traceback. `[check_package.py:main]`
- Exit 2: argparse refuses the arguments, such as an unknown flag, and prints a usage error. `[check_package.py:--root]`
- The report goes to stdout. A usage error and a traceback go to stderr. `[check_package.py:main]`
- The rule tags are `paths`, `frontmatter`, `slot-link`, `adapters`, `deny`, `cap`, `version`, `skill-rules`, and `results`.

Checks. Each one appends `(root-relative path, line, rule, message)` tuples to the `failures` list it is given and returns nothing.

- `check_paths(root, failures)`, rule `paths`: every path that a `*.md` file under `SCAN_DIRS` names with a known prefix must exist. It reads Markdown link targets, single-backtick spans, and `${CLAUDE_SKILL_DIR}/...` text.
- `check_frontmatter(root, failures)`, rule `frontmatter`: each `core/<slot>/*.md` file, for the slots in `SLOT_FOLDERS`, must carry the frontmatter of its slot. It calls `check_lens_routing(root, fm, rel, add)` for a lens's optional routing keys.
- `check_slot_link(root, failures)`, rule `slot-link`: no `*.md` file under `SCAN_DIRS` may link to a slot file or name its path in backticks.
- `check_adapters(root, failures)`, rule `adapters`: each harness with a `runtime.md` must have an adapter file for every `agents/*.md`, or opt out.
- `check_deny(root, failures)`, rule `deny`: no line may match a pattern from `deny-strings.txt`.
- `check_cap(root, failures)`, rule `cap`: each word-capped region in a `*.md` file under `CAP_ROOTS` must be well formed and within its cap. It measures with `cap_regions(text)`.
- `check_version(root, failures)`, rule `version`: the versioned files must exist, hold semver versions, and agree. It calls `check_release_config(root, versioned, failures)`, which checks that `release-please-config.json` bumps each of them.
- `check_skill_rules(root, deny_patterns, failures)`, rule `skill-rules`: each `SKILL.md` must pass the description, fork, final-newline, and emoji rules. The last three also read the skill's guide, `skill-guides/<name>.md`, where the skill's text is.
- `check_results(root, failures)`, rule `results`: when `bench/results.jsonl` exists, no line of it or of `bench/RESULTS.md` may match a deny pattern, which it reports under the rule `deny`. It then runs `bench/results.py check` from the root it checks, and a non-zero exit is a failure. `RESULT_FILES` names the two files.

Helpers. The tests load this module by file path, so its module-level names are its Python surface.

- `raw_frontmatter(text)` returns the text between the opening and closing `---` lines, or `None`.
- `parse_frontmatter(text)` returns a dict whose values are `str`, `bool`, `list[str]`, or `None`. It returns `None` when the file has no frontmatter.
- `description_of(text)` returns `(description, style)`. The style is `folded`, `literal`, `inline`, or `None`.
- `cap_regions(text)` returns `(regions, errors)`. A region is `(open_line, cap, words)`. Each error starts with `line N:`.
- `check_resolve_grant(root, failures)`, rule `resolve-grant`: the guide and the stub of each of the three review skills must name `Bash(gadfly method resolve *)` and `Read(~/.local/state/gadfly/resolved/**)` in `allowed-tools`. A review with no one to approve is refused both without them, and then cannot resolve its flavor. `[check_package.py:check_resolve_grant]` `[check_package.py:RESOLVE_GRANTS]`
- `load_deny_patterns(root)` returns the compiled patterns from `<root>/scripts/deny-strings.txt`, or `[]` when the file is absent.
- `skill_dirs_in(skills_root)` returns the sorted folders, at any depth, that hold a file named exactly `SKILL.md`.
- `risk_signal_names(root)` returns the names under `riskSignals` in `ROUTING_CONFIG`, or `None` when that file is absent.
- `is_slot_path(root, path)` is true for a file directly inside a `core/<slot>/` folder.
- `is_test_file(path)` is true for a name that ends in `.test.js` or `_test.py`, a name that starts with `test_`, or a path with a part named `tests`.
- `strip_path_noise(p)` drops a `#fragment`, a trailing `:<line>`, trailing punctuation, and a trailing `/`.
- `blank(value)` is true for `None`, `""`, `[]`, and `{}`. `text_value(value)` is true for a string that is not empty after `strip()`.
- `is_emoji(ch)` is true for a character inside `EMOJI_RANGES`.
- `outside_fences(text, drop_fenced=False)` returns the text, without its fenced lines when `drop_fenced` is true. Nothing in `check_package.py` calls it.
- `_resolve_path(raw, file_path, root, skill_dir)` is private. It returns `(path_to_check, prefix_only, error_message)`. `check_paths` uses the path and the error only.
- `main()` takes no parameter. It reads the arguments through argparse and returns 0 or 1.

Constants:

- `GUIDES_DIR` is `skill-guides`. `SCAN_DIRS` is `skills`, `skill-guides`, `core`, `agents`, `harnesses`. `CAP_ROOTS` is `core`, `skills`, `skill-guides`, `agents`.
- `SLOT_FOLDERS` is `lenses`, `checklists`, `recon`, `grounding`, `after-review`.
- `ALL_ROOT_PREFIXES` is `<root>/`, `<core>/`, `${CLAUDE_PLUGIN_ROOT}/`, `core/`, `harnesses/`, `skills/`, `agents/`. `CORE_PREFIX` is `<core>/`, the folder that a skill reads the review material through: it is `<root>/core` with the default flavor alone, which the package's own files are, so every rule reads the one form as the other. `CORE_FOLDERS` is what a resolved folder holds under its core: the five slot folders and `references`. A path through `<core>/` to anything else, such as a script, fails the `paths` rule, because a review with a flavor on top would not find it. `[check_package.py:CORE_PREFIX]` `[check_package.py:CORE_FOLDERS]` `[check_package.py:strip_path_noise]` `[check_package.py:_resolve_path]` `SKILL_PREFIXES` is `references/`, `scripts/`, `${CLAUDE_SKILL_DIR}/`.
- `LENS_REQUIRED` is `name`, `when`, `required`, `model-tier`. `LENS_MODEL_TIERS` is `default`, `second-opinion`. `LENS_DEPTHS` is `quick`, `standard`, `deep`. `RECON_REQUIRED` is `skills`, `when`.
- `ROUTING_CONFIG` is `core/scripts/routing.json`.
- `DESCRIPTION_WORD_CAP` is 200. `RELEASE_MARKER` is `x-release-please-version`. `SEMVER_RE` accepts `MAJOR.MINOR.PATCH` with an optional pre-release and build part.
- `WIDE_SCAN_DIRS` is `bench`, `tests`. `WIDE_EXEMPT` is `tests/check_package_test.py`. `WIDE_DENY` is the source text of the one deny pattern that also applies there.
- The module-level patterns are `FENCE_RE`, `LINK_ANY`, `SKILL_DIR_REF`, `BACKTICK_RE`, `FM_RE`, `VERSION_LINE_RE`, `DESC_STYLE_RE`, `DESC_FOLDED_RE`, `FORK_RE`, `NAME_RE`, `SPAWN_RE`, `CONSUME_RE`, `MERGE_RE`, `CAP_OPEN_RE`, `CAP_CLOSE_RE`, `CAP_NEARMISS_RE`, `CODE_SPAN_RE` and `PLACEHOLDER_RE`.
- `GLOB_CHARS` is `*`, `?`, `{` and `…`. `EMOJI_RANGES` is U+1F300 to U+1FAFF and U+1F000 to U+1F2FF.

### `skill_stubs.py`

```text
python3 scripts/skill_stubs.py [--write] [--root DIR]
```

- A skill has one source, its guide: `skill-guides/<name>.md`. The guide's frontmatter is what a harness reads about the skill, and its body is what `gadfly skills get <name>` prints. `skills/<name>/SKILL.md` is a stub, and this script writes it. `[skill_stubs.py:stubs]`
- With no option it checks. It prints `skill-stubs: OK (<N> stubs)` and exits 0 when every `SKILL.md` is what it would write. Otherwise it names each file that differs, with the command that writes them, and exits 1. It writes nothing. `[skill_stubs.py:main]`
- `--write` writes each `SKILL.md` that differs, makes the skill's folder when it is not there, and prints one line for each file that it wrote. `[skill_stubs.py:main]`
- `--root DIR` reads and writes under another folder than this repository. The tests use it. `[skill_stubs.py:main]`
- A guide or a stub text that it cannot read exits 2, with one line that names the file. `[skill_stubs.py:Refused]`
- `parse_guide(text, path)` returns the frontmatter as each key's own lines, the body, and the title, which is the guide's first heading of the first level outside a fenced block. It refuses a file that is not in the one form of a guide, which `internal/skills/EGM.md` lists. `[skill_stubs.py:parse_guide]` `[skill_stubs.py:KEYS]`
- `blocks(template, path)` reads `skill-stubs/stub.md` as five blocks, each from a line `<!-- block: <name> -->` to the next: `load`, `values`, `arguments`, `root` and `folder`. `[skill_stubs.py:blocks]`
- `render(name, fields, body, title, parts, version)` returns the stub's text. `[skill_stubs.py:render]`

### `check_commit_msg.py`

- `python3 scripts/check_commit_msg.py [--title] <commit message file>` takes one file argument. `--title` checks a pull request title, which a squash merge makes the commit subject. `[check_commit_msg.py:main]`
- Exit 0: the subject passes or is exempt. Exit 1: it prints one `commit-msg: <problem>: <subject>` line per problem to stderr. Exit 2: the argument count is wrong, and it prints a usage line to stderr. `[check_commit_msg.py:main]`
- lefthook runs it as the `commit-msg` hook and passes the message file. The `pr-title` workflow runs it with `--title` twice: on the bare title, and on the title followed by ` (#<number>)`, the suffix that GitHub adds to a squash commit's subject, so the length limit counts the suffix. `[lefthook.yml:commit-msg]` `[.github/workflows/pr-title.yml]`
- `TYPES` is `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`.
- `MAX` is 72. `EXEMPT` is the prefixes `fixup! `, `squash! `, `amend! `, and `Merge `.
- `SUBJECT` is the compiled subject pattern.
- `subject_of(text)` returns the first non-blank line that does not start with `#`, without trailing whitespace, or `""`.
- `problems(subject)` returns a list of problem messages. The list is empty for a subject that passes or is exempt.
- `main(argv)` takes the full argument list, program name included, and returns the exit code.

### `release_gate.py`

- `python3 scripts/release_gate.py [--repo REPO] [--ref REF]`. `--repo` defaults to `.`. `--ref` defaults to `HEAD`. `[release_gate.py:--repo]` `[release_gate.py:--ref]`
- It prints one `release-gate: <message>`, to stdout on exit 0 and to stderr otherwise. For wrong arguments the output is argparse's usage error instead. `[release_gate.py:main]`
- Exit 0: no release is pending, or a recorded pass covers the release. Exit 1: the gate refuses. Exit 2: the manifest cannot be read or has no `.` version, a required git command fails, or the arguments are wrong. `[release_gate.py:gate]` `[release_gate.py:main]`
- `MANIFEST` is `.release-please-manifest.json`. `PASSES` is `bench/passes.txt`.
- `METHOD_PATHS` is `skills`, `skill-guides`, `core`, `agents`, `harnesses`, `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, and the exclusions `:(exclude)skills/gadfly-review-batch`, `:(exclude)skill-guides/gadfly-review-batch.md` and `:(exclude,glob)**/EGM.md`.
- `VERSIONED_JSON` is `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`. `SKILL_MD` matches `skills/<name>/SKILL.md`.
- `SKILL_VERSION_LINE` and `JSON_VERSION_LINE` match the diff lines that count as version lines. `RECORD` matches one line of `bench/passes.txt`.
- `gate(repo, ref)` returns `(code, message)`.
- `parse_records(text)` returns `(records, errors)`. A record is `(sha, date, label)`.
- `non_version_changes(repo, base, release)` returns the changed method lines that are not version lines, each as `<file>: <diff line>`.
- `is_version_line(path, line)` is true for a version line in a file that release-please bumps.
- `git(repo, *args, check=True)` runs `git -C <repo> <args>` and returns the completed process. It raises `GitError` when `check` is true and git fails.
- `main(argv=None)` parses the flags, calls `gate`, turns a `GitError` into exit 2, and returns the exit code.

### `release.sh`

- `scripts/release.sh [--dry-run]`. It reads only its first argument. The `release` task in `mise.toml` runs `scripts/release.sh`. `[release.sh:--dry-run]` `[mise.toml:tasks.release]`
- Exit 0: it pushed, or the dry run finished. Exit 1: `die` printed `release: <reason>` to stderr. Exit 2: the argument is not `--dry-run`. Any other failing command ends the script with that command's status. `[release.sh:die]`
- `BRANCH` is `release-please--branches--main`. `DRY_RUN` is 0 or 1.
- It runs these steps in order:
  1. `git fetch --quiet --tags origin main "$BRANCH"`.
  2. It resolves `head` from `refs/remotes/origin/$BRANCH`.
  3. `git merge-base --is-ancestor refs/remotes/origin/main "$head"`.
  4. It reads `version` from the `.` key of `.release-please-manifest.json` at `$head`, with an inline `python3 -c` program.
  5. It stops if `refs/tags/v$version` exists.
  6. `python3 "$(dirname "$0")/release_gate.py" --ref "$head"`.
  7. It extracts `git archive "$head"` into a `mktemp -d` folder with `tar -x`.
  8. `python3 "$(dirname "$0")/check_package.py" --root "$tree"`.
  9. With `--dry-run`, it prints what it would do and exits 0.
  10. `git push origin "$head:refs/heads/main"`.

### `deny-strings.txt`

- It holds one Python regular expression per line. `load_deny_patterns` skips blank lines and lines that start with `#`, and compiles each other line with `re.IGNORECASE`. `[check_package.py:load_deny_patterns]`
- It lists the names that tie shared text to a home or work setting. This contract does not repeat the patterns.

## Invariants

### Package check as a whole

- `main` runs all nine checks on every run, in this order: `check_paths`, `check_frontmatter`, `check_slot_link`, `check_adapters`, `check_deny`, `check_cap`, `check_version`, `check_skill_rules`, `check_results`. No check stops another. `main` sorts the failures before it prints them. `[check_package.py:main]`
- The `9` in the OK line is a literal. The code does not count the rules. `[check_package.py:main]`
- Exit code 1 means rule failures or a crash, and `release.sh` reports either one as a failed package check. `main` has no exception handler, so some inputs end the run with a traceback and status 1 instead of a failure line: a Markdown file that is not UTF-8, a malformed `ROUTING_CONFIG`, an invalid pattern in `deny-strings.txt`, a list-valued `model-tier`, and an `agent-adapters` value that is not a string. `[check_package.py:main]` `[check_package.py:risk_signal_names]` `[check_package.py:load_deny_patterns]` `[check_package.py:check_frontmatter]` `[check_package.py:check_adapters]`
- No rule reads Markdown outside `SCAN_DIRS`, `CAP_ROOTS`, and `WIDE_SCAN_DIRS`. Files under `scripts/`, under `docs/`, and at the package root are not checked for paths, slot links, deny patterns, or caps. `[check_package.py:SCAN_DIRS]` `[check_package.py:CAP_ROOTS]` `[check_package.py:WIDE_SCAN_DIRS]`
- A missing folder is skipped without a failure. The version rule is the exception: a missing versioned file, manifest, or release-please config is a failure, so a `--root` that does not exist exits 1. `[check_package.py:check_version]` `[check_package.py:check_release_config]`
- The deny list is read from `<root>/scripts/deny-strings.txt`, so `--root` decides which copy applies. With no deny file, or an empty one, the `deny` rule scans nothing and the home-skill check has no patterns. `[check_package.py:load_deny_patterns]` `[check_package.py:check_deny]`
- A line whose first non-blank characters are three backticks or three tildes toggles the fenced state. The fence type and length are not matched. `check_paths` and `check_slot_link` skip fenced lines. `[check_package.py:FENCE_RE]`
- `${CLAUDE_PLUGIN_ROOT}`, `${CLAUDE_SKILL_DIR}`, and `${GADFLY_OVERLAY}` are matched as text in Markdown. The script reads no environment variable. `[check_package.py:_resolve_path]`

### Frontmatter

- Frontmatter MUST start at the first character of the file with a `---` line and close with a `---` line that ends in a newline. Otherwise the file counts as having none. `[check_package.py:FM_RE]`
- `parse_frontmatter` reads a subset of YAML: top-level `key: value` lines, block lists of indented `- item` lines, bracketed lists split on commas, `true` and `false`, folded `>` values, and quoted strings. It does not read numbers, nested mappings, or `|` blocks. `[check_package.py:parse_frontmatter]`
- `core/scripts/route.py` reads lens frontmatter on its own, and its comments name this parser as the one to match for bracketed lists and empty values. A change to either parser MUST keep them in step. `[core/scripts/route.py:read_frontmatter]`
- `LENS_DEPTHS` repeats the depth names in `core/scripts/route.py`. `[check_package.py:LENS_DEPTHS]` `[core/scripts/route.py:DEPTHS]`
- Only a `*.md` file directly inside `core/<slot>/` is a slot file. A slot file with no frontmatter fails. `[check_package.py:check_frontmatter]` `[check_package.py:is_slot_path]`
- A lens MUST have `name`, `when`, `required`, and `model-tier`. `model-tier` MUST be in `LENS_MODEL_TIERS`, `required` MUST be a boolean, and `name` and `when` MUST be text. `[check_package.py:check_frontmatter]`
- A lens MAY have `path-patterns`, `risk-signals`, and `min-depth`. `path-patterns` MUST be a non-empty list of valid regular expressions. `risk-signals` MUST be a non-empty list of names that `ROUTING_CONFIG` defines under `riskSignals`, and a lens with `risk-signals` fails when that file is absent. `min-depth` MUST be in `LENS_DEPTHS`. `[check_package.py:check_lens_routing]`
- A checklist MUST have `applies-to`, as text or as a non-empty list of text. `[check_package.py:check_frontmatter]`
- A recon axis MUST have `skills` and `when`. `skills` MUST be a non-empty list, and each entry MUST be the folder name of a skill. `when` MUST be text. `[check_package.py:check_frontmatter]`
- A grounding step or an after-review step MUST have `skills` as a list of text. An optional `when` MUST be text. The entries are not checked against the skill folders. `[check_package.py:check_frontmatter]`
- `CHECKLIST_REQUIRED`, `GROUNDING_REQUIRED`, and `AFTER_REVIEW_REQUIRED` are defined and never read. `check_frontmatter` names those keys itself. `[check_package.py:check_frontmatter]`

### Paths and slot links

- Outside a slot file, a link target or backtick span is checked when it starts with an entry of `ALL_ROOT_PREFIXES`. Inside a skill folder, an entry of `SKILL_PREFIXES` also counts. `[check_package.py:check_paths]`
- Inside a slot file, a backtick span is checked only when it starts with `<root>/` or `${CLAUDE_PLUGIN_ROOT}/`. A link target there that lacks those prefixes is still checked when it is relative (`./`, `../`, or a bare name with a `.` in its last segment), against the slot file's own folder. `[check_package.py:check_paths]`
- A link target that starts with `./` or `../`, or a bare relative target whose last segment has a `.`, resolves against the linking file's folder and MUST exist. `[check_package.py:check_paths]`
- `<root>/`, `${CLAUDE_PLUGIN_ROOT}/`, `core/`, `harnesses/`, `skills/`, and `agents/` resolve against the package root. `${CLAUDE_SKILL_DIR}/`, `references/`, and `scripts/` resolve against the skill folder that holds the file. `[check_package.py:_resolve_path]`
- A reference that starts with `${CLAUDE_SKILL_DIR}/shared/` always fails. `[check_package.py:_resolve_path]`
- A reference is skipped when it holds a space, has a URL scheme, starts with `<overlay>/`, or holds `${GADFLY_OVERLAY}`. `[check_package.py:_resolve_path]`
- At the first path segment that holds a character of `GLOB_CHARS` or a `<placeholder>`, the path is cut, and only the part before it MUST exist. `strip_path_noise` runs first and removes a trailing `>` or `?`, so a placeholder or a `?` at the very end of a reference is not recognized, and the whole path MUST exist. `[check_package.py:_resolve_path]` `[check_package.py:PLACEHOLDER_RE]` `[check_package.py:strip_path_noise]`
- No `*.md` file under `SCAN_DIRS` may link to a slot file or name its path in a backtick span. A slot file may reference itself only. A reference with a placeholder or a glob character is skipped. `[check_package.py:check_slot_link]`

### Adapters, deny list, and caps

- A harness folder that has a `runtime.md` MUST set `agent-adapters` in its frontmatter. The value `none` opts out. Any other value is a path pattern: `<agent>` is replaced with the stem of each `agents/*.md`, and the result MUST exist under the root. `[check_package.py:check_adapters]`
- The main deny pass reads every file under `SCAN_DIRS`, under `hooks`, and under each `testdata` folder of `internal`, except those that `is_test_file` matches, and reports at most one failure per line. The hooks ship with the plugin, and a recorded file of a Go test is copied from a real run, so neither may hold a home path or a real organization. `[check_package.py:check_deny]` `[check_package.py:DENY_EXTRA_DIRS]`
- `is_test_file` looks at every part of the absolute path. A package root that sits below a folder named `tests` exempts all its files. `[check_package.py:is_test_file]`
- The wide deny pass reads `WIDE_SCAN_DIRS`, exempts only `WIDE_EXEMPT`, and applies only the loaded pattern whose source text equals `WIDE_DENY`. `[check_package.py:check_deny]`
- A file that is not UTF-8 or cannot be read is skipped by both deny passes. `[check_package.py:check_deny]`
- A cap marker is `<!-- cap: N -->` or `<!-- /cap -->`, alone on its line. The line is stripped first, the spaces inside the comment are optional, and the word `cap` is case-sensitive. Outside a fence, an HTML comment that holds the word `cap` and is not an exact marker is an error. `[check_package.py:cap_regions]`
- A cap region MUST NOT nest, MUST close, and MUST have a whole number as its cap. A close with no open is an error. `[check_package.py:cap_regions]`
- The word count covers every line inside the region, fenced lines included. A region fails only when it holds more words than its cap. `[check_package.py:cap_regions]` `[check_package.py:check_cap]`
- A marker inside a fence is ignored. If a fence is still open at the end of the file and a marker sat inside a fence, that is an error. `[check_package.py:cap_regions]`
- `check_cap` does not read `harnesses/`. `[check_package.py:CAP_ROOTS]`

### Versions and skills

- `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, and every `SKILL.md` under `skills/` MUST hold a version that matches `SEMVER_RE`. `.release-please-manifest.json` MUST hold a semver string under its `.` key. All of them MUST be equal. `[check_package.py:check_version]`
- The `version:` line of a `SKILL.md` MUST end with a `#` comment that holds `RELEASE_MARKER`. `[check_package.py:check_version]`
- Each versioned file MUST match an entry of `packages["."]["extra-files"]` in `release-please-config.json`. A JSON file needs `type: json` with `jsonpath: $.version`. A `SKILL.md` needs `type: generic`. An entry with `glob` set matches by `fnmatch.fnmatchcase`. Any other entry matches by equal path. `[check_package.py:check_release_config]`
- A folder counts as a skill only when it lists a file named exactly `SKILL.md`. The check is case-sensitive. `[check_package.py:skill_dirs_in]`
- A skill description MUST be a folded block, marked `>-` or `>`, of at most `DESCRIPTION_WORD_CAP` words. `[check_package.py:check_skill_rules]` `[check_package.py:description_of]`
- A skill with `context: fork` MUST NOT have a body that spawns agents and then waits on them or merges their results. The test is `SPAWN_RE` together with `CONSUME_RE` or `MERGE_RE`. The body is the text of `SKILL.md` after its frontmatter, and the whole of the skill's guide when it has one. `[check_package.py:check_skill_rules]`
- A `SKILL.md` MUST end with a newline, and so MUST the skill's guide. `[check_package.py:check_skill_rules]`
- A `SKILL.md` line MUST NOT hold a character in `EMOJI_RANGES` outside an inline code span. Fenced lines are not exempt. The rule reads the skill's guide in the same way, and no other file. `[check_package.py:check_skill_rules]` `[check_package.py:is_emoji]`
- A skill description MUST NOT match a deny pattern for a home-skill name. `check_skill_rules` picks those patterns by four name substrings that it hard-codes, not by their position in the deny file. `[check_package.py:check_skill_rules]`

### Skill stubs

- **No `SKILL.md` is written by hand.** Each one is what `render` gives for its guide, the stub's text and the version in `package.json`. The check in `mise run check` fails for a file that was edited, for a guide that changed with no `--write` after it, and for a version that differs from `package.json`. `[skill_stubs.py:main]` `[tests/skill_stubs_test.py:SkillStubsTest]`
- **The stub's frontmatter is the guide's, with two changes.** The `summary` is left out, because only `gadfly skills list` reads it. A `version:` line is added after the name, with the release-please marker: release-please bumps that line and `package.json` together, so the check still passes on a release pull request. `[skill_stubs.py:render]`
- **`allowed-tools` starts with the command that loads the guide,** `Bash(gadfly skills get <name>)`, and the guide's own grants follow in their order. A run with no one to approve can then load the guide. `[skill_stubs.py:render]`
- **A stub binds each value that its guide names, and no other.** The `arguments` block is in a stub whose guide holds `$ARGUMENTS`, the `root` block for `<root>`, and the `folder` block for a path that starts with `references/` or `scripts/` in a link or a code span. The `values` block heads them, and is left out with all three. `[skill_stubs.py:render]` `[skill_stubs.py:OWN_PATH]`
- **The title is the guide's first heading of the first level, outside a fenced block.** A line of a command that starts with a hash is no heading. `{title}` and `{name}` in the `load` block are filled in. `[skill_stubs.py:parse_guide]` `[skill_stubs.py:render]`
- **Every skill's folder has a guide.** A `skills/<name>/SKILL.md` with no `skill-guides/<name>.md` is refused in both modes, because nothing would write it and the binary would have no guide for it. `[skill_stubs.py:main]`
- **Two readers of a guide's frontmatter MUST agree.** `parse_guide` here and `parse` in `internal/skills/skills.go` accept and refuse the same files. `internal/skills/testdata/guides.json` lists guide files, well formed and not, and a test of each reader reads that list. `[skill_stubs.py:parse_guide]` `[tests/skill_stubs_test.py:SkillStubsTest]`
- **A value that the script copies is in a form that every YAML reader takes one way.** The script copies the description, the argument hint and the grants into the stub as they are written, and a harness reads them as YAML. `plain` and `QUOTED` hold the forms. `[skill_stubs.py:plain]` `[skill_stubs.py:QUOTED]`
- `go test ./internal/skills/` reads the stubs that this script wrote, and holds the rules that tie a stub to its guide a second time, from the files alone.

### Commit subject

- Only the subject is checked. The subject is the first non-blank line that does not start with `#`. `[check_commit_msg.py:subject_of]`
- A subject that starts with an `EXEMPT` prefix skips every check, except under `--title`. The match is case-sensitive. `[check_commit_msg.py:problems]`
- A subject MUST start with a type from `TYPES`, then an optional scope of lowercase letters, digits, and hyphens in parentheses, then an optional `!`, then a colon and one space. The first character of the summary MUST be a lowercase letter, a digit, or a backtick. `[check_commit_msg.py:SUBJECT]`
- A subject MUST NOT be longer than `MAX` characters and MUST NOT end with a period. `[check_commit_msg.py:problems]`
- The script opens the file path as given, relative to the caller's working folder. `[check_commit_msg.py:main]`

### Release gate

- The gate reads `MANIFEST` and `PASSES` from the tree of `--ref` with `git show`. It never reads the working tree. `[release_gate.py:gate]`
- A release is pending when the clone has no tag `v<version>` for the manifest's `.` version. The gate does not fetch, so it trusts the tags in the local clone. `[release_gate.py:gate]`
- `gate` decides in this order. `[release_gate.py:gate]`
  1. Exit 2 when the manifest cannot be read, is not valid JSON, or has no `.` version. A manifest that is valid JSON and not an object is not caught: it ends with a traceback and status 1.
  2. Exit 0 when the tag exists.
  3. Exit 1 when `--ref` has no `bench/passes.txt`.
  4. Exit 1 when any line of `bench/passes.txt` is malformed, even if another line would cover the release.
  5. Exit 0 at the first record, read from the last line up, that covers the release.
  6. Exit 1 with the reason for each record, or `no PASS records`.
- A record line is `<40-character lowercase sha> <YYYY-MM-DD> <run label> PASS [notes]`. The run label holds no whitespace. Blank lines and lines that start with `#` are skipped. `[release_gate.py:RECORD]` `[release_gate.py:parse_records]`
- A record covers the release when its commit exists in the clone, is the release commit or an ancestor of it, and `non_version_changes` finds nothing between the two. `[release_gate.py:gate]`
- The method is `METHOD_PATHS`. `CONTRIBUTING.md` and `docs/releasing.md` describe the same set in prose, so a change to one MUST change the others. `[release_gate.py:METHOD_PATHS]`
- Only two kinds of diff line are exempt: a `version: <value>` line, with or without the release-please marker, in `skills/<name>/SKILL.md`, and a `"version": "<value>"` line in a `VERSIONED_JSON` file. `[release_gate.py:is_version_line]`
- A diff header line other than `index`, `---`, or `+++` counts as a method change. That covers a new, deleted, renamed, mode-changed, or binary file. `[release_gate.py:non_version_changes]`
- Every git call runs as `git -C <repo>`. The script does not change folder. `[release_gate.py:git]`

### Release command

- `release.sh` runs under `set -euo pipefail`. `[release.sh:set]`
- It does not change folder. Its git commands act on the repository of the caller's working folder. The remote name `origin` and the branch name in `BRANCH` are fixed. `[release.sh:git fetch]` `[release.sh:BRANCH]`
- It finds `release_gate.py` and `check_package.py` through `$(dirname "$0")`. It runs the local copies and reads the release's files as data. `[release.sh:release_gate.py]` `[release.sh:check_package.py]`
- One piece of release code does run: the package check runs the release's own `bench/results.py check` on its ledger, under `--dry-run` too. `[check_package.py:check_results]`
- The package check does load the release's own `scripts/deny-strings.txt`, because `--root` points at the extracted tree. `[release.sh:check_package.py]` `[check_package.py:load_deny_patterns]`
- It pushes only after all of these hold: the fetch worked, `origin/main` is an ancestor of the release branch's head, the tag `v<version>` does not exist, the gate exits 0, and the package check exits 0 on the extracted tree. `[release.sh:die]`
- The push is not forced. `[release.sh:git push]`
- `--dry-run` skips the push and nothing else. `[release.sh:DRY_RUN]`

### Across files

- `release.sh` depends on `--ref` of `release_gate.py`, on `--root` of `check_package.py`, and on both exiting non-zero for a refusal. `[release.sh:release_gate.py]` `[release.sh:check_package.py]`
- The marker text `x-release-please-version` is written twice: in `RELEASE_MARKER` and in `SKILL_VERSION_LINE`. `[check_package.py:RELEASE_MARKER]` `[release_gate.py:SKILL_VERSION_LINE]`
- The two scripts find skills differently. `check_version` requires a version in a `SKILL.md` at any depth under `skills/`. `SKILL_MD` exempts version lines only in `skills/<name>/SKILL.md`, so the gate would count a version bump in a nested skill as a method change. `[check_package.py:skill_dirs_in]` `[release_gate.py:SKILL_MD]`
- `mise.toml` and `lefthook.yml` call the scripts by paths relative to the repository root. `[mise.toml:tasks.check]` `[mise.toml:tasks.release]` `[lefthook.yml:commit-msg]`
- The `pre-commit` hook in `lefthook.yml` runs `mise run check` with `GIT_DIR`, `GIT_INDEX_FILE`, `GIT_PREFIX` and `GIT_WORK_TREE` unset, so the package check runs on every commit. `[lefthook.yml:pre-commit]`

## Side Effects

- `check_package.py` writes nothing. It reads the files under `skills/`, `skill-guides/`, `core/`, `agents/`, `harnesses/`, `bench/`, and `tests/`, plus `scripts/deny-strings.txt`, `core/scripts/routing.json`, `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, `.release-please-manifest.json`, and `release-please-config.json`, all under its root. Its report goes to stdout, and a usage error or a traceback goes to stderr. It writes no file, makes no network call, and reads no environment variable. Its one subprocess is `bench/results.py check` under the same Python, which reads the ledger, `bench/RESULTS.md`, and `bench/cases.txt` and writes nothing. `[check_package.py:main]` `[check_package.py:check_results]`
- `skill_stubs.py` with no option only reads: `skill-guides/`, `skill-stubs/stub.md`, `package.json` and each `skills/<name>/SKILL.md`. With `--write` it writes each `SKILL.md` that differs, and makes a skill's folder that is not there. It starts no program. `[skill_stubs.py:main]`
- `check_commit_msg.py` reads the one file it is given and writes to stderr only. `[check_commit_msg.py:main]`
- `release_gate.py` runs git subprocesses that only read: `show`, `rev-parse`, `cat-file -e`, `merge-base --is-ancestor`, and `diff`. It writes no file and changes no ref. It prints one message to stdout or stderr. `[release_gate.py:git]` `[release_gate.py:gate]` `[release_gate.py:non_version_changes]`
- `release.sh` contacts the network on every run, `--dry-run` included: `git fetch --quiet --tags origin main "$BRANCH"` brings `main`, the release branch, and the tags from `origin` into the local clone. `[release.sh:git fetch]`
- `release.sh` creates a temporary folder with `mktemp -d`, fills it from `git archive`, and removes it through an `EXIT` trap on every exit path after that. `[release.sh:trap]`
- `release.sh` runs `release_gate.py` and `check_package.py` as `python3` subprocesses, and their output passes through. It also runs an inline `python3 -c` program to read the manifest, `tar` to extract the archive, and `rm -rf` on the temporary folder in its `EXIT` trap. `[release.sh:release_gate.py]` `[release.sh:check_package.py]`
- Without `--dry-run`, `release.sh` changes the remote: `git push origin "$head:refs/heads/main"` moves `main` on `origin` to the head of the release pull request's branch. `[release.sh:git push]`
- `release.sh` creates no tag. Its header comment says that the release workflow tags the release and creates the GitHub Release after the push. `[release.sh:git push]`
- `release.sh` writes its `die` and usage messages to stderr, and its dry-run and pushed messages to stdout. It reads no environment variable of its own. `[release.sh:die]`

## Verification

- Run: `mise run check`
- That task runs `python3 scripts/check_package.py`, then `python3 scripts/skill_stubs.py`, then `python3 -m unittest discover -s tests -p '*_test.py'`, then `go vet`, `golangci-lint run` and `go test` for the Go code, then `shellcheck install.sh` for the installer, `actionlint` for the workflows and `goreleaser check` for the release config. `[mise.toml:tasks.check]`
- The tests for this folder are `tests/check_package_test.py`, `tests/skill_stubs_test.py`, `tests/check_commit_msg_test.py`, `tests/release_gate_test.py`, and `tests/release_please_test.py`. The last one bumps a copy of the tree as release-please does, and requires that the stubs there are still what `skill_stubs.py` writes.
- `scripts/release.sh` and `mise run release` are not verification commands. A run without `--dry-run` pushes to `main` on `origin`, and a dry run still fetches.
