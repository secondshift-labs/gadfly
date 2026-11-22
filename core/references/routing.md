# Routing a review

Shared by `gadfly-review-local` and `gadfly-review-pr`. Routing proposes a review depth and a lens list from facts about the change. For now it is **report only**: it MUST NOT change which reviewers run or how many. One exception: in `gadfly-review-local`, its meaningful-line count picks the single reviewer's model, as each runtime file states. It records one line in Coverage, so that a later release can compare the proposal with what the review actually needed. The bench collects that line: `bench/export.py` writes each run's line to `routing.json`, beside the scores.

## What the script decides

`<root>/core/scripts/route.py` reads the changed files and applies fixed rules from `<root>/core/scripts/routing.json`.

- **Meaningful lines** are additions plus deletions in source files. A rename counts only its edits. Tests, generated files, docs, lock files, and vendored files count zero. These exclusions MUST NOT suppress a risk signal or a lens match: a generated public schema still carries a public-contract signal.
- **Systems** are workspace packages: a folder that matches a glob in `package.json` workspaces, `pnpm-workspace.yaml`, or `go.work`, and holds its own `package.json` or `go.mod`. The script reads these manifests from the reviewed revision. A file belongs to the nearest workspace that holds it. Without a workspace, a system is the top-level folder. A file at the repository root belongs to `repository`. Files of an excluded kind add no system, unless the change has nothing else.
- **Risk signals** are the seven path-detected risks in `routing.json`: auth, authorization, payments, secrets, data-migrations, public-contract, and deployment.
- **Lenses** select themselves. A lens's optional `path-patterns` (Python regular expressions over changed paths) and `risk-signals` (names from `routing.json`) select it. Every `required: true` lens is always selected. A lens's optional `min-depth` sets the lowest depth when it is selected.
- **Depth** is `deep` when meaningful lines reach 501, systems reach 3, or a risk signal comes with wide reach. It is `quick` only when meaningful lines are at most 150, one system changed, no risk signal fired, and no lens beyond the required ones matched. Otherwise it is `standard`. A risk signal forces at least `standard`.

Wide reach means a changed shared boundary affects consumers beyond the changed system, or the change needs coordinated independent deployments. A path cannot show it, so the script reports `wide reach=unknown`.

## Procedure

1. Run the script on the same change the review reads. Each call names the lens folder with `--lenses <core>/lenses`, so that the script reads the lenses in effect, with a flavor's among them:
   - Local, pre-commit: `python3 <root>/core/scripts/route.py --lenses <core>/lenses --working-tree --line`, or `--staged` when the review covers staged changes only. When the review is scoped to a file, append `-- <path>`.
   - Local, pre-push: `python3 <root>/core/scripts/route.py --lenses <core>/lenses --base <base> --line`, with the base that Step 1 resolved.
   - Pull request: pipe the file list from the PR's stat step into `python3 <root>/core/scripts/route.py --lenses <core>/lenses --numstat - --rev "$CUR" --line`, run from the local clone. `$CUR` is the PR head that the PR skill already fetched. `--rev` makes the workspace manifests come from the PR head, not from the clone's checkout.
2. Copy the printed line into Coverage whole, in a code span. MUST NOT shorten or reword it: the bench reads it as written. It names the depth, each lens with the kind of reason that selected it, the signals, the meaningful lines, the systems, and wide reach. The JSON output, without `--line`, holds the paths behind each reason and the names of the systems. A script error MUST NOT block the review: record `routing: failed`, with the error, in Coverage.
3. Read the change for the facts that no path shows: a behavior change, a shared contract, more than one system in practice, a hot path, a user interface, wide reach, or a retrieved ticket. Each lens's `when` names what it reads.
4. Where those facts would raise the result, add one sentence after the line: the depth or lens you would raise to, and the evidence. For example: "would raise to deep: the changed result type has consumers in three packages."

The model MAY raise the depth or add a lens. It MUST NOT lower the depth or drop a lens that the script selected. A word in the PR text or the commit messages is not evidence: the fact MUST come from the change or the context gathered for it.

## Open questions

- **Markdown as source.** `routing.json` puts `.md` files in the docs kind, so they count zero meaningful lines. In a skill or prompt repository, such as gadfly itself, the Markdown files are the source, and a large rewrite can route quick. A later release MAY read an optional per-repository list of the kinds that count. Until then, the model SHOULD raise the depth when the changed Markdown is what the repository ships.
