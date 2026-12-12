# Routing script

## Overview

`route.py` reports the review depth and the lens list that fixed rules give a change. The depth is `quick`, `standard`, or `deep`. The script has two layers:

- The facts layer reads a diff. It gives each changed file its line counts, a kind, and a system.
- The rules layer turns those facts into a depth, a lens list, and the risk signals that the changed paths show.
- `risk.py` turns the facts, the signals, and the repo's own risk rules into a risk verdict: `low`, `medium`, `high`, or `unknown`.

`routing.json` holds the thresholds, the file-kind patterns, and the risk signals. `core/references/routing.md` gives the commands that the review skills run and says what they do with the result.

Each entry below cites its source as `[file:symbol_or_flag]`.

## Interface

### Command line

`python3 core/scripts/route.py` takes exactly one of the five source flags. `[route.py:main]`

| Flag | Meaning |
|---|---|
| `--base REF` | The changes on `HEAD` since its merge-base with `REF`. |
| `--working-tree` | Staged, unstaged, and untracked changes. |
| `--staged` | Staged changes only. |
| `--numstat FILE` | Lines of `additions<TAB>deletions<TAB>path`, or `-` for stdin. |
| `--facts FILE` | Labeled facts as JSON, or `-` for stdin. |
| `--rev REF` | With `--numstat`: the commit whose workspace manifests apply. Default `HEAD`. No other source reads it. |
| `--base-rev REF` | With `--numstat`: the base commit. The repo's risk rules come from it, and the facts and the added lines from the diff `REF...--rev`, as for `--base`, because a PR's file list can be cut short. The file list counts only when git cannot give that diff, or cannot read either commit, and then only for the routing: the verdict is `unknown` with no reason, because a PR's live file list can belong to a newer head. Without it the verdict is `unknown` unless a `high` ceiling rule fires. Any other source is a usage error. |
| `--no-risk` | Leave the risk verdict out: no `risk` in the JSON, and no risk fields on the line. The setting `risk.verdict` set to `off` asks for it. `--risk-out` with it is a usage error. |
| `--risk-out FILE` | Also write `risk.loupe_risk` of the verdict to `FILE`, as one JSON object: the `risk` field of `loupe summary`'s input. |
| `--risk-rules DIR` | The folder of the repo's risk rules, from the repository root. Default `risk.rulesDir` in `routing.json`, `docs/policy`. An absolute path, a `..` part, or a backslash is a usage error. |
| `--line` | Print the one Coverage line in place of the JSON. |
| `--lenses DIR` | A lens folder. Repeatable, and required: the caller names the lens folders in effect. |
| `pathspec` | Positional, after `--`: limit `--base`, `--staged`, or `--working-tree` to these paths. |

- Standard output without `--line` is the result of `route` as indented JSON. `[route.py:main]`
- Standard output with `--line` is one line: `routing (report only): depth=...; lenses=...; signals=...; N meaningful lines in N system(s); wide reach=...; risk=...; risk rules=...`. Required lenses come first. Each lens shows its reasons: `reason_kind` cuts a path reason to the word `path`, and a signal reason prints whole, as `signal <names>`. An empty lens list or signal list prints as `none`. Wide reach prints as `unknown`, `yes`, or `no`. `risk=` prints the tier, with the ids of the rules that fired when it is `medium`, `high` or `unknown`. For `unknown`, a failure that is not the rules' own follows the ids, after `; `. `risk rules=` prints `<dir> at <sha7>`, `none`, `failed (<error>)`, or `not read (<error>)`. After it come `(off: <names>)` for the entries that `risk-ceiling.yml` turns off and `(tiers: <name>=<tier>, ...)` for the tiers it changes, or `(off failed: <error>)` when that file fails. `[route.py:format_line]` `[route.py:reason_kind]` `[route.py:risk_part]`
- The exit status is 0 on success. It is 2, with `route.py: <error>` on standard error, when the run raises `RouteError`, `OSError`, `json.JSONDecodeError`, or `KeyError`. `main` catches no other exception, so a `ValueError` or a `TypeError` ends the run with a traceback and status 1. `[route.py:main]`
- A pathspec with `--numstat` or `--facts` is a usage error from `ap.error`. A usage error also exits with status 2. `[route.py:main]`

### Result

`route` returns a dict with these keys. `[route.py:route]`

| Key | Value |
|---|---|
| `depth` | `quick`, `standard`, or `deep`. |
| `reasons` | The rules that set `deep` or raised the depth to a floor. |
| `lenses` | One entry per selected lens: `id`, `name`, `min_depth`, `required`, `reasons`. |
| `signals` | Each risk signal found, mapped to the paths that matched it. |
| `meaningfulLines` | Additions plus deletions in files of a counted kind. |
| `systems` | The sorted names of the systems that changed. |
| `wideReach` | `true`, `false`, or `"unknown"`. |
| `files` | The files from the facts, each with its `kind`. |
| `failures` | What routing could not work out, such as `workspace systems unknown: <error>`. Each entry is also printed as a warning. Empty when nothing failed. |
| `risk` | Added by `main`, not by `route`: `tier`, `reasons` (each `id`, `tier` of `medium` or `high`, `source` of `ceiling` or `repo`, `reason`, `evidence`), `failures`, `rules` (`status` of `found`, `none`, `failed`, or `not read`, with `dir`, `rev`, `error`, `off`, `tiers`, and `offError`), and `judgementLines`. `[route.py:assess_risk]` |

### Facts

The facts are a dict with `files`, `signals`, and `wideReach`, and from `build_facts` also `failures`. `--facts` reads this shape from JSON, where `failures` is optional. `[route.py:build_facts]`

- Each file has `path`, `additions`, `deletions`, and `system`. `kind` is optional, and `route` fills it from `classify`. `oldPath` is present for a rename. `[route.py:route]`
- `signals` is a list of risk-signal names. `[route.py:route]`
- `wideReach` is `true`, `false`, or a dict with a `value` key. Any other value reads as `"unknown"`. `[route.py:wide_reach_value]`

### Python symbols

- `RouteError`: the error that the script raises for bad input, a bad config, or a failed git command. `[route.py:RouteError]`
- `ROOT`, `CONFIG_PATH`: the repository root and the path of `routing.json`, both found from the script's own location. `[route.py:ROOT]`, `[route.py:CONFIG_PATH]`
- `DEPTHS`: `("quick", "standard", "deep")`, in rising order. `[route.py:DEPTHS]`
- `MAX_GLOB_LENGTH`: 200. `[route.py:MAX_GLOB_LENGTH]`
- `load_config(path=CONFIG_PATH)`: reads the config and adds the compiled patterns under `_kinds` and `_risk`. `[route.py:load_config]`
- `load_lenses(dirs)`: one dict per `*.md` file: `id` (the file stem), `name`, `required`, `path_patterns`, `risk_signals`, `min_depth`, `source`. `[route.py:load_lenses]`
- `read_frontmatter(text)`: parses scalars, booleans, and lists. Returns `None` when the text has no frontmatter. `[route.py:read_frontmatter]`
- `classify(path, cfg)`: the kind of a path. `[route.py:classify]`
- `detect_signals(files, cfg)`: the risk signals whose patterns match a path or an old path. `[route.py:detect_signals]`
- `Tree(repo, rev)`: reads files and lists paths at a commit, in the index (`rev` is `":"`), or on disk (`rev` is `None`). `[route.py:Tree]`
- `workspace_patterns(tree)`: `(glob, manifest)` pairs from `package.json` workspaces, `pnpm-workspace.yaml`, and `go.work`. `[route.py:workspace_patterns]`
- `glob_matcher(glob)`, `GlobMatcher.match(path)`: whole-path match of one workspace glob. `[route.py:glob_matcher]`, `[route.py:GlobMatcher]`
- `workspace_roots(*trees)`: the sorted folders that match a workspace glob and hold that workspace's manifest. `[route.py:workspace_roots]`
- `system_for(path, roots)`: the system of a path. `[route.py:system_for]`
- `parse_numstat(out)`, `parse_tsv(text)`: turn `git diff --numstat -z -M` output, or tab-separated lines, into `(path, additions, deletions, old path)` tuples. `[route.py:parse_numstat]`, `[route.py:parse_tsv]`
- `facts_from_git(cwd, mode, base, cfg, pathspec=(), head="HEAD")`: facts for the mode `base`, `staged`, or `working-tree`. `[route.py:facts_from_git]`
- `facts_from_numstat(cwd, text, cfg, rev="HEAD")`: facts from a file list. `[route.py:facts_from_numstat]`
- `facts_from_pr(cwd, text, cfg, rev, base_rev)`: facts for `--numstat`, from the diff `base_rev...rev` when git can give it, else from the file list, and git's error. `[route.py:facts_from_pr]`
- `route(facts, lenses, cfg, added_lenses=())`: applies the rules. `[route.py:route]`
- `format_line(result)`: the Coverage line. `[route.py:format_line]`
- `main(argv=None)`: the command line. Returns the exit status. `[route.py:main]`

Helpers that the functions above call:

- `compile_all(patterns, where)`: compiles a list of regular expressions. It raises `RouteError` with `bad regex ... in <where>` for one that does not compile. `load_config` and `load_lenses` use it. `[route.py:compile_all]`
- `unquote(s)`: strips whitespace and removes one matched pair of quotes. `[route.py:unquote]`
- `list_field(fm, key, md)`: the list under a frontmatter key, or `[]` when the key is unset. It raises `RouteError` for a value that is not a list. `[route.py:list_field]`
- `paths_of(f)`: a file's path, and its old path when it was renamed. `[route.py:paths_of]`
- `git_out(repo, *args, env=None)`: runs `git` in `repo` and returns its standard output. It raises `RouteError` when git fails. `[route.py:git_out]`
- `working_tree_numstat(repo, cwd, spec)`: the `(path, additions, deletions, old path)` entries for `--working-tree`. `[route.py:working_tree_numstat]`
- `build_facts(trees, entries, cfg)`: the facts dict, with the files sorted by path. `[route.py:build_facts]`
- `at_least(depth, floor)`: the deeper of the two depths. `[route.py:at_least]`
- `wide_reach_value(raw)`: `true`, `false`, or `"unknown"`. `[route.py:wide_reach_value]`
- `reason_kind(reason)`: `path` for a reason that starts with `path `, else the reason unchanged. `[route.py:reason_kind]`
- `HERE` is the script's folder, and `FM_RE` is the frontmatter pattern. `_ANY` and `_NOT_SLASH` are private markers of the glob matcher. `[route.py:HERE]` `[route.py:FM_RE]` `[route.py:_ANY]`

### Config keys that the code reads

- `fileKinds.order` and one pattern list per kind in that order. `[route.py:load_config]`
- `riskSignals.<name>.paths` and `riskSignals.<name>.minDepth`. `[route.py:load_config]`, `[route.py:route]`
- `meaningfulLines.excludeKinds`. `[route.py:route]`
- `thresholds.quick.maxMeaningfulLines`, `thresholds.quick.maxSystems`, `thresholds.quick.onlyRequiredLenses`. `[route.py:route]`
- `thresholds.deep.minMeaningfulLines`, `thresholds.deep.minSystems`, `thresholds.deep.riskSignalWithWideReach`. `[route.py:route]`
- `thresholds.otherwise`. `[route.py:route]`

`route.py` does not read `version`, `depths`, `meaningfulLines.count`, `systems`, or `wideReach`. `risk.py` reads a signal's `description` as the reason of its ceiling rule. `scripts/check_package.py` reads the names under `riskSignals` to check each lens's `risk-signals`. `[scripts/check_package.py:risk_signal_names]`

- `risk.rulesDir`, `risk.ruleFiles`, `risk.ruleFilesReason`, `risk.ruleFilesTier`, `risk.sizeTier`, `risk.sizeExcludeKinds`, and `risk.ceiling`, whose rules have the shape of a repo rule. `load_config` checks each ceiling rule with `risk.check_rule`, refuses a ceiling rule, a risk signal, `ruleFilesTier` or `sizeTier` whose tier is not `medium` or `high`, and refuses a `sizeExcludeKinds` entry that is not a file kind. `[route.py:load_config]`, `[risk.py:verdict]`
- `riskSignals.<name>.tier`, the tier of the signal's ceiling rule. `[risk.py:verdict]`

### Risk verdict

- The repo rules come from a commit, never from the change: the `--base` ref, `HEAD` for `--staged` and `--working-tree`, or `--base-rev`. Before the first commit, `HEAD` holds no rules, so the ceiling alone decides, as when the rule files are missing. A rule file that git cannot read is not a missing one: it fails. `[route.py:RiskSource]`, `[route.py:head_commit]`
- `risk-rules.yml` is schema 1 or 2. Schema 1 allows a rule only `tier: high`, its judgement lines are high, and its basis defaults to `total`. Schema 2 allows `medium` too, on a rule and on a judgement line, whose tier defaults to `high`, and adds the `excl_generated` basis, its default. `load_repo_rules` refuses an unknown top-level key, a schema other than the integer 1 or 2, a rule or a schema 2 judgement line whose tier the schema does not allow, a repeated judgement line id in schema 2, a basis that the schema lacks, an axis other than `consequence` or `proneness`, an empty `paths`, a pattern that does not compile, a repeated repo rule id, a repo rule id that is also a `judgement_lines` id, and a `judgement_lines` id that `risk.md` lacks. A `risk.md` that is present MUST yield an id. `[risk.py:load_repo_rules]`
- `risk-ceiling.yml` is schema 1 with two other keys. `turn_off` lists the risk signals and ceiling rules that the repo turns off. `tiers` maps a signal, a ceiling rule or `size` to `medium` or `high`. `load_ceiling` refuses an unknown key, another schema, a `turn_off` name that is not a signal or a ceiling rule, so `risk-rules` and `size` stay on, a `tiers` name that is neither one nor `size`, so `risk-rules` stays `high`, another tier, and a name in both keys. A file that fails turns nothing off, changes no tier, and adds its error to `failures` and `offError`. A `risk-rules.yml` that fails voids the off-list, because the repo's own rules are what the off-list makes room for. `status` stays `found` or `failed` as `risk-rules.yml` set it, and an off-list alone that turns an entry off, changes a tier, or fails turns `none` into `found`, so the line names the commit. An off-list alone with an empty `turn_off` and no `tiers` changes nothing, so `none` stays. `verdict` skips the entries in `off` and gives the entries in `tiers` their tier, and the line prints both after the rules' commit. `[risk.py:load_ceiling]`, `[route.py:assess_risk]`, `[route.py:risk_part]`
- `parse_yaml` reads block mappings, block lists, one-line flow lists, and one-line scalars. Anything else raises `RiskError`. `[risk.py:parse_yaml]`
- A rule glob matches the whole path, case-sensitively. `**/` is zero or more folders, `**` any text, `*` and `?` stay inside one folder, and every other character stands for itself. The matcher is a state set. `[risk.py:_Glob]`
- Each reason names the `paths` that fired it. A rule with `added_line_patterns` fires on an added line of a file that its paths match. The patterns ignore case. A rename's added lines are its edits, unless the rename moves the file into the rule's paths from outside them: then every line counts. In `--working-tree` mode an untracked file adds every line, unless it is the new name of a moved file: then only its edits count. A binary diff, or an untracked file with a NUL byte, fails the rule, so the verdict is `unknown` unless a `high` rule fired. With `--base-rev`, the old path of each rename comes from `git diff -M`, because a PR's file list has none. `[risk.py:_fire]`, `[route.py:RiskSource.added_hunks]`, `[route.py:facts_from_pr]`
- A ceiling rule with `ignore_case` matches its paths in any case. `destructive-sql` has it, so that `x.sQl` cannot pass it. A repo rule's globs keep their case, as schema 1 says. `[route.py:load_config]`, `[risk.py:_fire]`
- The ceiling's patterns stay linear on a long statement: the `WHERE` that clears a delete MUST lie within 200 characters of it, and a farther one reads as no `WHERE`. An `ALTER TABLE` looks for its `DROP` only up to the next `ALTER TABLE`. The `UPDATE` patterns take a statement's first `SET` as an atomic group, so a statement with many `SET` words is read once. After it they read parentheses up to three deep as one token, so a subquery's `WHERE` neither clears an update nor ends the search for an assignment, and a deeper group stops the search, which fires the unbounded-update pattern. A multi-table `DELETE` takes table names from an allowlist of characters, not a list of excluded ones: SQL has too many quoting forms to exclude one at a time. The patterns MUST compile on Python 3.9, which macOS ships, so an atomic group is written `(?=(X))\1`, not with a possessive quantifier. A repo's own patterns come from the base, which the repo's maintainers control, so no time limit guards them. `[routing.json:risk.ceiling]`
- `destructive-sql` matches each statement of a hunk, its added lines joined and split at each `;` and each line of T-SQL's `GO`, and names the line where the statement starts. It matches after `sql_code` drops `/* */` and `--` comments and empties `'…'` strings and reads an identifier in `"…"`, backticks or brackets as `"q_…"`, its other characters made `_`, so none of them fires it or clears a delete, and a privilege column stays readable. The pre-pass never reads across hunks, because the unchanged lines between them can close a comment. A `/* */` comment may span the lines of one hunk, and one that does not close inside its hunk stays code. `/*! */`, whose body MySQL runs, and the `/*+ */` hint are code, not comments. A `--` or a quote in their body can reach past their `*/`, so every added line of a hunk that holds one of them also matches as written, as a backslash line does. The rule is a regex risk signal, not a SQL parser, so SQL written to evade it can. A quoted string or identifier ends on its own line. The pass does not read a backslash as an escape, as MySQL does, so a line whose quoted span holds one also matches as written, with every line that a comment opened on it spans, and fires when either text matches. Repo rules match the raw lines, because another classifier reads the same rule files. `[risk.py:sql_code]`, `[risk.py:verdict]`, `[route.py:RiskSource.added_hunks]`
- Each reason carries the tier of its rule. The verdict is the highest tier that fired, else `low`. A failure makes it `unknown` unless it is `high`. A bad off-list does the same in `assess_risk`. `[risk.py:verdict]`, `[route.py:assess_risk]`
- `loupe_risk` keeps loupe's limits: at most 10 reasons, each one line of at most 200 characters. The reasons of the highest tier come first, so that the cut to 10 drops a lower tier's. For `unknown`, the failures come before them, because they say why the verdict is `unknown`. A reason is `<id>: <reason> (<first path> and N more)`. The path sits in a code span whose fence is longer than any backtick run inside it, and every other part has its Markdown characters escaped with a backslash, because paths and errors come from the change and the published review renders Markdown. A line too long with its path drops the path whole, so no cut lands inside a code span. A line that still cannot publish drops the reason text and keeps the id with its path or evidence. A reason without paths drops its text before its evidence, so a size reason keeps its count. A failure goes whole into a code span, cut inside the span to fit, because GFM makes a bare `www.` or `https://` a link and no escape stops it. A part that holds `f-` and three digits, which loupe reads as a finding id, is dropped. `[risk.py:loupe_risk]`
- The size limit always applies. Its defaults are 1500 lines and 40 files on the `excl_generated` basis, which leaves the kinds in `risk.sizeExcludeKinds` out of both counts and keeps tests. A moved file counts unless its old name is of such a kind too. A repo rule file's `size` replaces them. Schema 1's basis defaults to `total`, which counts every line, and its `excl_tests` basis leaves out the lines of the files that `test_paths` match. Both of those count every file. `[risk.py:verdict]`, `[risk.py:DEFAULT_SIZE]`

### Lens frontmatter keys that the code reads

`name`, `required`, `path-patterns`, `risk-signals`, and `min-depth`. `[route.py:load_lenses]`

## Invariants

### Depth

- The depth is `deep` when one of three holds: meaningful lines `>=` `thresholds.deep.minMeaningfulLines` (501), systems `>=` `thresholds.deep.minSystems` (3), or `riskSignalWithWideReach` is on, a signal was found, and wide reach is `true`. `[route.py:route]`
- The depth is `quick` only when all four hold: meaningful lines `<=` `thresholds.quick.maxMeaningfulLines` (150), systems `<=` `thresholds.quick.maxSystems` (1), no signal was found, and no lens beyond the required ones was selected while `onlyRequiredLenses` is on. `[route.py:route]`
- Any other change gets `thresholds.otherwise`, which is `standard`. `[route.py:route]`
- A floor only raises the depth. Each found signal applies its `minDepth`, and each selected lens applies its `min_depth`. `[route.py:at_least]`, `[route.py:route]`
- The depth names are hard-coded in `DEPTHS`. `scripts/check_package.py` keeps its own copy in `LENS_DEPTHS` to check a lens's `min-depth`. `routing.json` lists them under `depths`, which `route.py` does not read. A change to the names needs all three. It also needs the literals `"deep"` and `"quick"` that `route` assigns, the `thresholds.quick` and `thresholds.deep` keys that it reads, and the names that `routing.json` uses in `thresholds.otherwise` and in each signal's `minDepth`. `[route.py:DEPTHS]`, `[routing.json:depths]`, `[scripts/check_package.py:LENS_DEPTHS]`, `[route.py:route]`
- `added_lenses` can add a lens with the reason `model`. It cannot remove one. A name that no loaded lens has becomes an entry with `min_depth` null and `required` false. `main` passes no `added_lenses`. `[route.py:route]`, `[route.py:main]`

### Lines, kinds, and systems

- A path gets the first kind in `fileKinds.order` whose pattern matches it. A path that matches none is `source`. The kind comes from the new path of a rename, never the old one. `[route.py:classify]`, `[route.py:build_facts]`
- Meaningful lines are additions plus deletions in files whose kind is not in `meaningfulLines.excludeKinds`. `[route.py:route]`
- An excluded kind still feeds the signals and the lens matches: both read every file. `[route.py:route]`
- Files of an excluded kind add no system, unless every changed file is of an excluded kind. `[route.py:route]`
- A path belongs to the longest workspace root that holds it, else to its top-level folder, else to `repository`. `[route.py:system_for]`
- In the three git modes, the workspace roots come from the tree before the change and the tree after it, so that a deleted package keeps its system. `--numstat` without that diff reads one tree, at `--rev`. `[route.py:workspace_roots]`, `[route.py:facts_from_git]`, `[route.py:facts_from_numstat]`
- A workspace glob that starts with `!` is skipped. `[route.py:workspace_patterns]`
- A workspace glob longer than `MAX_GLOB_LENGTH` raises `RouteError`. `build_facts` catches it: the run goes on with top-level-folder systems, records `workspace systems unknown: <error>` in `failures`, and exits 0. The matcher is a state set, not a backtracking regex, because the reviewed repository supplies the globs. `[route.py:glob_matcher]`, `[route.py:GlobMatcher]`
- In a glob, `**` spans folders. `*`, `?`, and a character class stay inside one folder. `[route.py:GlobMatcher]`
- A binary file counts zero lines. A rename keeps its old path, and the signals and the lenses match the old path too. `--numstat` input records no rename. `[route.py:parse_numstat]`, `[route.py:paths_of]`, `[route.py:parse_tsv]`
- In `--working-tree` mode, a folder or a symlink entry counts zero lines. `[route.py:working_tree_numstat]`

### Signals and lenses

- Facts built from git or from a file list always carry `wideReach` as `"unknown"` and no labeled signals. Only `--facts` input can set them. `[route.py:build_facts]`
- A labeled signal whose name is not under `riskSignals` is ignored. `[route.py:route]`
- A lens is selected when it is required, when one of its `path-patterns` matches a changed path, when one of its `risk-signals` was found, or when `added_lenses` names it. `[route.py:route]`
- Every `*.md` file in a lens folder loads as a lens. A file with no frontmatter raises `RouteError`, so a lens folder MUST hold lens files only. `[route.py:load_lenses]`
- `min-depth` MUST be one of `DEPTHS`. `path-patterns` and `risk-signals` MUST be lists. `required` counts only as the boolean `true`. `[route.py:load_lenses]`, `[route.py:list_field]`
- A lens folder that does not exist is skipped. Two lens files with the same stem in two folders both load: the script does not check for the clash. `[route.py:load_lenses]`
- The script does not check a lens's `risk-signals` names against `routing.json`. A name that the config does not define never matches. `[route.py:route]`
- A lens with no `name` takes its file stem as its name. `[route.py:load_lenses]`
- `read_frontmatter` MUST parse a bracketed list and an empty value as `scripts/check_package.py` does. `[route.py:read_frontmatter]`
- The two parsers differ in two corner cases today. For a bracketed item, `unquote` removes one matched pair of quotes, and the package check strips every leading and trailing quote character. For an indented `- item` line, `read_frontmatter` appends it to any key whose value is already a list, a bracketed one included, and the package check reads such lines only after an empty value. `[route.py:unquote]`, `[route.py:read_frontmatter]`, `[scripts/check_package.py:parse_frontmatter]`

### Loading and errors

- Every run loads the config and every lens before it reads the facts, `--facts` runs included. One bad lens file therefore fails every mode. `[route.py:main]`
- `load_config` checks only that each pattern compiles. A missing key raises `KeyError`. `[route.py:load_config]`
- Nothing checks `thresholds.otherwise` or a signal's `minDepth` against `DEPTHS`. A name outside `DEPTHS` raises an uncaught `ValueError` at the first floor comparison. With no floor to apply, the bad name prints as the depth and the run exits 0. `[route.py:route]`, `[route.py:at_least]`
- `main` picks the source by truthiness, in the order `--facts`, `--numstat`, `--base`, `--staged`. An empty value for `--facts`, `--numstat`, or `--base` therefore falls through to `--working-tree` mode. `[route.py:main]`
- `Tree.read` returns `None` when `git show` fails, so a missing manifest and a git error look the same. `[route.py:Tree]`
- Four more inputs raise `RouteError`: a `package.json` that is not valid JSON, a workspace glob with a bad character class, a `--numstat` line without three tab-separated fields, and a mode that `facts_from_git` does not know. The first two come from the workspace manifests, so `build_facts` catches them and records a failure, as for a long glob. The other two end the run with exit status 2. `[route.py:workspace_patterns]`, `[route.py:GlobMatcher]`, `[route.py:parse_tsv]`, `[route.py:facts_from_git]`

### Git

- `--working-tree` stages into a copy of the index, sends new objects to a throwaway folder, and turns hooks off, so that the real index and the object store stay as they were. A change to this mode MUST keep all three. `[route.py:working_tree_numstat]`
- `--working-tree` then runs a plain `git diff --numstat HEAD`, which reads the real index. It keeps an entry from that diff only when the staged diff lacks the path and the path is a folder on disk. That is how a submodule with edits and no new commit reaches the facts. `[route.py:working_tree_numstat]`
- Every diff passes `--no-relative`, so a `diff.relative` setting cannot drop paths. `[route.py:facts_from_git]`
- A diff runs from the caller's folder, so git reads a pathspec as the caller wrote it. `[route.py:facts_from_git]`
- The `--base` ref and the `--rev` ref are verified as commits before use. `[route.py:facts_from_git]`, `[route.py:facts_from_numstat]`
- `--numstat` works outside a git repository. It then reads no workspace manifest. `[route.py:facts_from_numstat]`

## Side Effects

- **Processes.** The script runs `git` through `subprocess.run`: `rev-parse`, `symbolic-ref`, `show-ref`, `show`, `ls-files`, `ls-tree`, `cat-file blob` (a rule file at the rules commit, and a moved file's old content at `HEAD`), `merge-base`, `diff`, and, in `--working-tree` mode only, `add -A`. `--facts` mode runs no git command. A failed `git` call through `git_out` raises `RouteError` with git's error text. `[route.py:git_out]`, `[route.py:Tree]`, `[route.py:facts_from_git]`, `[route.py:facts_from_numstat]`, `[route.py:working_tree_numstat]`
- **Temporary files.** `--working-tree` creates a `route-` temporary folder that holds a copy of the git index and an empty object folder. The folder is removed when the diff is done. `[route.py:working_tree_numstat]`
- **Child environment.** The `git add -A` and the staged diff run with `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, and `GIT_ALTERNATE_OBJECT_DIRECTORIES` set, and with `core.hooksPath` set to the null device. The plain diff that follows runs with hooks off and the two object variables, and without `GIT_INDEX_FILE`. The script does not change its own environment. A clean filter, such as Git LFS, still runs. `[route.py:working_tree_numstat]`
- **Environment read.** `GIT_ALTERNATE_OBJECT_DIRECTORIES`. `[route.py:working_tree_numstat]`
- **Files read.** `routing.json`, every `*.md` file in each lens folder, the `--facts` or `--numstat` file, and, from the reviewed repository, `package.json`, `pnpm-workspace.yaml`, and `go.work`. `[route.py:load_config]`, `[route.py:load_lenses]`, `[route.py:main]`, `[route.py:workspace_patterns]`
- **Streams.** The script reads standard input when `--facts` or `--numstat` is `-`. It prints the result to standard output and an error to standard error. Each entry of the result's `failures` goes to standard error as `route.py: warning: <failure>`, and the exit status stays 0. `[route.py:main]`
- **Files written.** The script itself writes only inside the temporary folder, and to the file that `--risk-out` names. `--working-tree` writes an untracked moved file's old content to one more temporary file, which it removes. `[route.py:working_tree_numstat]`, `[route.py:main]`, `[route.py:RiskSource._untracked_lines]`
- **Network.** None in the script: it imports no network module. The docstring of `working_tree_numstat` allows for git fetching a blob, which then goes to the throwaway object folder. `[route.py:working_tree_numstat]`

## Verification

- Run: `mise run check`
- The tests for this folder are `tests/route_test.py`, `tests/route_control_test.py`, and `tests/risk_test.py`.
