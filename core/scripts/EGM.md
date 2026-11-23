# Routing script

## Overview

`route.py` reports the review depth and the lens list that fixed rules give a change. The depth is `quick`, `standard`, or `deep`. The script has two layers:

- The facts layer reads a diff. It gives each changed file its line counts, a kind, and a system.
- The rules layer turns those facts into a depth, a lens list, and the risk signals that the changed paths show.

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
| `--line` | Print the one Coverage line in place of the JSON. |
| `--lenses DIR` | A lens folder. Repeatable. The folders given replace the default ones from `default_lens_dirs`. |
| `pathspec` | Positional, after `--`: limit `--base`, `--staged`, or `--working-tree` to these paths. |

- Standard output without `--line` is the result of `route` as indented JSON. `[route.py:main]`
- Standard output with `--line` is one line: `routing (report only): depth=...; lenses=...; signals=...; N meaningful lines in N system(s); wide reach=...`. Required lenses come first. Each lens shows its reasons: `reason_kind` cuts a path reason to the word `path`, and a signal reason prints whole, as `signal <names>`. An empty lens list or signal list prints as `none`. Wide reach prints as `unknown`, `yes`, or `no`. `[route.py:format_line]` `[route.py:reason_kind]`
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

### Facts

The facts are a dict with `files`, `signals`, and `wideReach`. `--facts` reads this shape from JSON. `[route.py:build_facts]`

- Each file has `path`, `additions`, `deletions`, and `system`. `kind` is optional, and `route` fills it from `classify`. `oldPath` is present for a rename. `[route.py:route]`
- `signals` is a list of risk-signal names. `[route.py:route]`
- `wideReach` is `true`, `false`, or a dict with a `value` key. Any other value reads as `"unknown"`. `[route.py:wide_reach_value]`

### Python symbols

- `RouteError`: the error that the script raises for bad input, a bad config, or a failed git command. `[route.py:RouteError]`
- `ROOT`, `CONFIG_PATH`: the repository root and the path of `routing.json`, both found from the script's own location. `[route.py:ROOT]`, `[route.py:CONFIG_PATH]`
- `DEPTHS`: `("quick", "standard", "deep")`, in rising order. `[route.py:DEPTHS]`
- `MAX_GLOB_LENGTH`: 200. `[route.py:MAX_GLOB_LENGTH]`
- `load_config(path=CONFIG_PATH)`: reads the config and adds the compiled patterns under `_kinds` and `_risk`. `[route.py:load_config]`
- `default_lens_dirs()`: `core/lenses` under `ROOT`, plus `lenses` under the folder that `GADFLY_OVERLAY` names when that variable is set. `[route.py:default_lens_dirs]`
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
- `facts_from_git(cwd, mode, base, cfg, pathspec=())`: facts for the mode `base`, `staged`, or `working-tree`. `[route.py:facts_from_git]`
- `facts_from_numstat(cwd, text, cfg, rev="HEAD")`: facts from a file list. `[route.py:facts_from_numstat]`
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

`route.py` does not read `version`, `depths`, `meaningfulLines.count`, `systems`, `wideReach`, or a signal's `description`. `scripts/check_package.py` reads the names under `riskSignals` to check each lens's `risk-signals`. `[scripts/check_package.py:risk_signal_names]`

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
- In the three git modes, the workspace roots come from the tree before the change and the tree after it, so that a deleted package keeps its system. `--numstat` reads one tree, at `--rev`. `[route.py:workspace_roots]`, `[route.py:facts_from_git]`, `[route.py:facts_from_numstat]`
- A workspace glob that starts with `!` is skipped. `[route.py:workspace_patterns]`
- A workspace glob longer than `MAX_GLOB_LENGTH` raises `RouteError`. The matcher is a state set, not a backtracking regex, because the reviewed repository supplies the globs. `[route.py:glob_matcher]`, `[route.py:GlobMatcher]`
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
- Four more inputs raise `RouteError`: a `package.json` that is not valid JSON, a workspace glob with a bad character class, a `--numstat` line without three tab-separated fields, and a mode that `facts_from_git` does not know. `[route.py:workspace_patterns]`, `[route.py:GlobMatcher]`, `[route.py:parse_tsv]`, `[route.py:facts_from_git]`

### Git

- `--working-tree` stages into a copy of the index, sends new objects to a throwaway folder, and turns hooks off, so that the real index and the object store stay as they were. A change to this mode MUST keep all three. `[route.py:working_tree_numstat]`
- `--working-tree` then runs a plain `git diff --numstat HEAD`, which reads the real index. It keeps an entry from that diff only when the staged diff lacks the path and the path is a folder on disk. That is how a submodule with edits and no new commit reaches the facts. `[route.py:working_tree_numstat]`
- Every diff passes `--no-relative`, so a `diff.relative` setting cannot drop paths. `[route.py:facts_from_git]`
- A diff runs from the caller's folder, so git reads a pathspec as the caller wrote it. `[route.py:facts_from_git]`
- The `--base` ref and the `--rev` ref are verified as commits before use. `[route.py:facts_from_git]`, `[route.py:facts_from_numstat]`
- `--numstat` works outside a git repository. It then reads no workspace manifest. `[route.py:facts_from_numstat]`

## Side Effects

- **Processes.** The script runs `git` through `subprocess.run`: `rev-parse`, `show`, `ls-files`, `ls-tree`, `merge-base`, `diff`, and, in `--working-tree` mode only, `add -A`. `--facts` mode runs no git command. A failed `git` call through `git_out` raises `RouteError` with git's error text. `[route.py:git_out]`, `[route.py:Tree]`, `[route.py:facts_from_git]`, `[route.py:facts_from_numstat]`, `[route.py:working_tree_numstat]`
- **Temporary files.** `--working-tree` creates a `route-` temporary folder that holds a copy of the git index and an empty object folder. The folder is removed when the diff is done. `[route.py:working_tree_numstat]`
- **Child environment.** The `git add -A` and the staged diff run with `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, and `GIT_ALTERNATE_OBJECT_DIRECTORIES` set, and with `core.hooksPath` set to the null device. The plain diff that follows runs with hooks off and the two object variables, and without `GIT_INDEX_FILE`. The script does not change its own environment. A clean filter, such as Git LFS, still runs. `[route.py:working_tree_numstat]`
- **Environment read.** `GADFLY_OVERLAY` and `GIT_ALTERNATE_OBJECT_DIRECTORIES`. `[route.py:default_lens_dirs]`, `[route.py:working_tree_numstat]`
- **Files read.** `routing.json`, every `*.md` file in each lens folder, the `--facts` or `--numstat` file, and, from the reviewed repository, `package.json`, `pnpm-workspace.yaml`, and `go.work`. `[route.py:load_config]`, `[route.py:load_lenses]`, `[route.py:main]`, `[route.py:workspace_patterns]`
- **Streams.** The script reads standard input when `--facts` or `--numstat` is `-`. It prints the result to standard output and an error to standard error. `[route.py:main]`
- **Files written.** The script itself writes only inside the temporary folder. `[route.py:working_tree_numstat]`
- **Network.** None in the script: it imports no network module. The docstring of `working_tree_numstat` allows for git fetching a blob, which then goes to the throwaway object folder. `[route.py:working_tree_numstat]`

## Verification

- Run: `mise run check`
- The tests for this folder are `tests/route_test.py` and `tests/route_control_test.py`.
