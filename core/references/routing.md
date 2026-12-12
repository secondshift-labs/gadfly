# Routing a review

Shared by `gadfly-review-local` and `gadfly-review-pr`. Routing proposes a review depth and a lens list from facts about the change, and gives the change a risk verdict. For now it is **report only**: it MUST NOT change which reviewers run or how many. One exception: in `gadfly-review-local`, its meaningful-line count picks the single reviewer's model, as each runtime file states. It records one line in Coverage, so that a later release can compare the proposal with what the review actually needed. The bench collects that line: `bench/export.py` writes each run's line to `routing.json`, beside the scores.

## What the script decides

`<root>/core/scripts/route.py` reads the changed files and applies fixed rules from `<root>/core/scripts/routing.json`.

- **Meaningful lines** are additions plus deletions in source files. A rename counts only its edits. Tests, generated files, docs, lock files, and vendored files count zero. These exclusions MUST NOT suppress a risk signal or a lens match: a generated public schema still carries a public-contract signal.
- **Systems** are workspace packages: a folder that matches a glob in `package.json` workspaces, `pnpm-workspace.yaml`, or `go.work`, and holds its own `package.json` or `go.mod`. The script reads these manifests from the reviewed revision. A file belongs to the nearest workspace that holds it. Without a workspace, a system is the top-level folder. A file at the repository root belongs to `repository`. Files of an excluded kind add no system, unless the change has nothing else.
- **Risk signals** are the seven path-detected risks in `routing.json`: auth, authorization, payments, secrets, data-migrations, public-contract, and deployment.
- **Lenses** select themselves. A lens's optional `path-patterns` (Python regular expressions over changed paths) and `risk-signals` (names from `routing.json`) select it. Every `required: true` lens is always selected. A lens's optional `min-depth` sets the lowest depth when it is selected.
- **Depth** is `deep` when meaningful lines reach 501, systems reach 3, or a risk signal comes with wide reach. It is `quick` only when meaningful lines are at most 150, one system changed, no risk signal fired, and no lens beyond the required ones matched. Otherwise it is `standard`. A risk signal forces at least `standard`.

Wide reach means a changed shared boundary affects consumers beyond the changed system, or the change needs coordinated independent deployments. A path cannot show it, so the script reports `wide reach=unknown`.

## The risk verdict

The verdict is `low`, `medium`, `high`, or `unknown`, with the id, the tier and the reason of each rule that fired. Each rule has a tier, `medium` or `high`, and the verdict is the highest tier of a rule that fired. When none fired, it is `low`. `low` says only that no rule fired and, once published, that the reviewer raised nothing. It does not say that the change is safe: the rules read paths and added lines, not what a change does, so a risky change that no rule names rates `low`. `high` is kept for a change that can do harm that is hard to undo, and `medium` marks a change that a reviewer SHOULD read with care. It is made before the review, so that a later step can pick reviewers and approvals from it. For now it changes nothing in the review: it is reported like the rest of the line.

- **The ceiling** is gadfly's own rules, in `routing.json`, which gives each its tier. Each of the seven risk signals is a `medium` rule, with the signal's name as its id: a path says where a change is, not what it does. `destructive-sql`, which is `high`, fires on an added line of a `.sql` file, in any case of the extension, that drops a table, a column, a schema, a database or a view, truncates (not the numeric `TRUNCATE(x, d)`), deletes with no `WHERE` within 200 characters in its statement, MySQL's multi-table `DELETE t1, t2 FROM …` and T-SQL's `DELETE t` and `DELETE TOP (n) FROM t` among them, updates with no `WHERE` within 200 characters after `SET`, where a group in parentheses up to three deep counts as one character, so a subquery's `WHERE` does not count, or sets a role or admin column, such as `role`, `role_id`, `is_admin` or `is_superuser`, quoted or not, as one of an `UPDATE`'s assignments or in a row assignment such as `SET (role_id, label) = …`, and in camel case such as `roleId` too, set with `=`, a compound operator such as `|=`, or a subscript such as `permissions['x'] =`. An `UPDATE` with no table before `SET`, as in an upsert's `DO UPDATE SET`, does not fire,. A comparison such as `CASE WHEN role_id = 3` is not an assignment. A statement that opens with `DELETE` or `UPDATE` is read whatever its table names hold. In one that does not, such as one after `WITH`, an update is missed, and the list of tables before a delete's `FROM` is read only when each name holds nothing but letters, digits, `_`, `.` and `*`, a quoted name aside. It reads each hunk's added lines as one text, split into statements at each `;` and at each line of T-SQL's `GO`, with SQL comments dropped, quoted strings emptied, and an identifier in double quotes, backticks or brackets read as `"q_…"` (a bracket that holds a quote or a `;`, or that follows a name as a subscript does, is not a name, so an array's brackets hide nothing), so `DELETE /* x */ FROM t` fires, `SELECT 'DROP TABLE t'` does not, and `SET "role_id" = 2` is read. A `/* */` comment that does not close inside its hunk stays code, and so do MySQL's `/*! */` and `/*+ */`. Every added line of a hunk that holds one of them is also matched as written. The rule is a regex risk signal, not a SQL parser, so SQL written to evade it can. A line whose quoted span holds a backslash, which MySQL reads as an escape, is also matched as written. A plain `CREATE TABLE` or `ADD COLUMN` does not fire. `risk-rules`, which is `high`, fires on a change to the repo's rule files, so that a change cannot lower its own bar. `size`, which is `medium`, fires on a change of more than 1500 lines or more than 40 files, and a repo's rule file MAY set other limits. By default it leaves out lockfiles, generated files and vendored files, the kinds that `routing.json` names in `risk.sizeExcludeKinds`, and it counts tests. A large change is hard to review, but its size says nothing of the harm it can do.
- **The repo rules** are optional. A repository writes them as `risk-rules.yml`, schema 1 or 2, beside an optional rubric `risk.md`, in its rules folder. The folder is `docs/policy` unless `--risk-rules` names another. Each rule has an `id`, a `tier`, an `axis` (`consequence` or `proneness`), a `reason`, a list of path globs, and optional `added_line_patterns`, regular expressions over added lines. `size` sets a limit on changed lines and files, and `judgement_lines` lists the rubric's lines that the model judges, each with an `id` and an `axis`. The format is shared with other risk classifiers, so one file serves both.
  - **Schema 1** allows only `tier: high`, and each judgement line is a High line. Its `size.basis` is `total`, the default, which counts every line, or `excl_tests`, which leaves out the lines of the files that `test_paths` match. A schema 1 file keeps working as it did, except that its size limit fires at the tier of `size`, `medium`.
  - **Schema 2** also allows `tier: medium` on a rule and on a judgement line. A judgement line's `tier` is optional, and it defaults to `high`. `size.basis` also takes `excl_generated`, the default, which leaves out lockfiles, generated files and vendored files, from both counts, and counts tests.

  ```yaml
  schema: 2
  size:
    max_lines: 1500
  rules:
    - id: M4
      tier: medium
      axis: consequence
      reason: Changes production config
      paths: ["config/prd/**"]
  judgement_lines:
    - id: H3
      axis: consequence
    - id: M3
      tier: medium
      axis: consequence
  ```

  Its judgement lines need a `risk.md` beside it that names `H3` and `M3`. Without one, the file is not valid.
- **Turning a built-in entry off, or changing its tier.** A repository whose rubric grades a ceiling risk more finely MAY turn that entry off in `risk-ceiling.yml`, in the same folder. A repository MAY also give a built-in entry another tier there, such as `deployment: high` where a deploy can do lasting harm. The file is gadfly's own, apart from `risk-rules.yml`, because another classifier reads that file and refuses a key it does not know:

  ```yaml
  schema: 1
  turn_off:
    - auth
    - authorization
  tiers:
    deployment: high
  ```

  `turn_off` takes the seven signal names and `destructive-sql`. It cannot turn off `risk-rules` or `size`. `tiers` takes the same names and `size`, each set to `medium` or `high`. It cannot change `risk-rules`, which stays `high`, or name an entry that `turn_off` lists. An unknown name makes the file invalid, so the verdict is `unknown`, and the line names the entry after `off failed:`. A bad off-list turns nothing off and hides neither the repo rules nor their commit. A `risk-rules.yml` that is not valid voids the off-list, so every built-in entry stays on. Without the file every built-in entry stays on. The line names what the repo turned off and the tiers it changed, as `risk rules=docs/policy at 1a2b3c4 (off: auth, authorization) (tiers: deployment=high)`. The file changes the risk verdict only: a turned-off signal still sets the depth and selects its lenses.
- **Turning the verdict off.** The setting `risk.verdict` is the one switch for the whole verdict, on a reviewer's machine or for a team through a flavor's `defaults.json`. With `off`, no review gives a verdict, whatever a repository's rule files say. `risk-ceiling.yml` is the finer switch, and the repository holds it: it turns single built-in entries off while the verdict stays on. Without either, every built-in entry is on.
- **Trust.** The script reads the repo rules from the base, never from the change: the `--base` ref, `HEAD` for staged or working-tree changes, and the PR's base commit for a pull request. So a change cannot lower its own risk, and a change to the rule files, `risk-ceiling.yml` among them, is `high`.
- **Failure.** A missing rule file is normal. With neither `risk-rules.yml` nor `risk-ceiling.yml`, the ceiling alone decides, and the line says `risk rules=none`. A rule file that cannot be read or is not valid, which keeps every built-in entry on, an added line that cannot be read, or a pull request without its base commit gives `unknown`, never `low` or `medium`. A `high` rule that fired keeps the verdict `high` all the same, because a failure can only hide more risk. A `medium` rule does not, because the failure can hide a `high` one.

The script reads only the YAML that a rule file needs: mappings, lists, one-line values, and quoted text. Anything else makes the file invalid. Blast radius, which the classifiers that share this format read from `blast-radius-map.yml`, is not read yet, and wide reach stays `unknown`.

## Procedure

1. Run the script on the same change the review reads. Each call names the lens folder with `--lenses <core>/lenses`, so that the script reads the lenses in effect, with a flavor's among them:
   - Local, pre-commit: `python3 <root>/core/scripts/route.py --lenses <core>/lenses --working-tree --line`, or `--staged` when the review covers staged changes only. When the review is scoped to a file, append `-- <path>`.
   - Local, pre-push: `python3 <root>/core/scripts/route.py --lenses <core>/lenses --base <base> --line`, with the base that Step 1 resolved.
   - Pull request: pipe the file list from the PR's stat step into the script, run from the local clone:

     ```bash
     python3 <root>/core/scripts/route.py --lenses <core>/lenses --numstat - --rev "$HEAD_FULL" --base-rev "$BASE_FULL" \
       --risk-out "<scratchpad>/gadfly-review-pr-<pr>-<headsha7>-risk.json" --line
     ```

     `$BASE_FULL` and `$HEAD_FULL` are the `baseSha` and `headSha` of the PR skill's newest loupe capture, which fetched both commits. The risk MUST NOT read the live PR base or head: either can move after the capture, and the verdict would then describe another revision than the draft. `--rev` makes the workspace manifests come from the PR head, not from the clone's checkout. `--base-rev` is where the risk rules and the diff's base come from. With both commits, the script reads the change from git, because the PR's file list can be cut short. It uses the file list only when git cannot give the diff, and then for the routing alone: the live list can belong to a newer head, so the risk is `unknown`. A commit that git cannot read MUST NOT stop the review. `--risk-out` writes the `risk` object that the PR skill sends to loupe.

   Where the resolve command printed a `riskRulesDir:` line, add `--risk-rules <that folder>` to the command, before any `-- <path>`: what follows `--` is read as paths. Where it printed `risk.verdict: off`, add `--no-risk` in the same place, and leave out `--risk-out`. The line then has no risk fields, and steps 4 and 5 skip the risk.
2. Copy the printed line into Coverage whole, in a code span. MUST NOT shorten or reword it: the bench reads it as written. It names the depth, each lens with the kind of reason that selected it, the signals, the meaningful lines, the systems, wide reach, the risk verdict with the ids of the rules that fired, and where the repo rules came from. The JSON output, without `--line`, holds the paths behind each reason and the names of the systems. A script error MUST NOT block the review: record `routing: failed`, with the error, in Coverage.
3. Read the change for the facts that no path shows: a behavior change, a shared contract, more than one system in practice, a hot path, a user interface, wide reach, or a retrieved ticket. Each lens's `when` names what it reads.
4. When `risk rules=` names a folder and a commit, read the rubric and the rules at that commit: `git show <commit>:<folder>/risk.md` and `git show <commit>:<folder>/risk-rules.yml`, whose `judgement_lines` step 5 needs. MUST NOT read them from the change. A missing rubric or a missing `risk-rules.yml` is normal: a repository MAY hold only `risk-ceiling.yml`.
5. Where those facts would raise the result, add one sentence after the line: the depth, lens, or risk you would raise to, and the evidence. For example: "would raise to deep: the changed result type has consumers in three packages." A risk raise is not report only: it sets the review's risk tier, which the PR skill sends to loupe. Write it as "raised risk to <tier>: <evidence>", for example "raised risk to high: H3, the change runs a backfill by hand." A rubric line MAY be named only when `risk-rules.yml` at the same commit lists its id under `judgement_lines`. A cited line raises the risk at most to its own tier: its `tier` in a schema 2 file, else `high`.

The model MAY raise the depth, add a lens, or raise the risk: from `low` to `medium` or `high`, from `medium` to `high`, and from `unknown` to `high` only, because an `unknown` verdict can hide a `high` rule. It MUST NOT lower the depth, drop a lens that the script selected, or lower the risk. A word in the PR text or the commit messages is not evidence: the fact MUST come from the change or the context gathered for it.

## Open questions

- **Markdown as source.** `routing.json` puts `.md` files in the docs kind, so they count zero meaningful lines. In a skill or prompt repository, such as gadfly itself, the Markdown files are the source, and a large rewrite can route quick. A later release MAY read an optional per-repository list of the kinds that count. Until then, the model SHOULD raise the depth when the changed Markdown is what the repository ships.
