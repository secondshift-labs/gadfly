# Identify the stack & load checklists

Shared by `gadfly-review-local` and `gadfly-review-pr`. The reviewer agent re-derives the stack itself, but the skill MUST still do this — it decides which checklists the agent loads, which the agent can't discover on its own.

## Identify the stack

Read project config to see what's in use:

- `package.json` → Vue version (2.7 vs 3), framework, test runner
- `composer.json` → PHP version, framework
- `tsconfig.json` → TypeScript config
- `go.mod` → Go version
- `build.gradle.kts` / `gradle/libs.versions.toml` → Kotlin version, framework (Spring Boot vs Dropwizard), persistence (jOOQ/R2DBC), test stack (Kotest/MockK); `detekt.yml` if present
- diff file extensions → `.vue`, `.ce.vue`, `.php`, `.go`, `.kt`, `.kts`, etc.

Three refinements that have each decided real findings, all of which go into the reviewer's brief:

- **Read the lock file for the pin, not just the manifest.** When a finding could turn on a library's exact semantics (a mock framework, a serializer), the manifest's range (`^4|^5`) is not the answer — `composer.lock` / `pnpm-lock.yaml` / `poetry.lock` names the version actually installed. Two findings on one run turned entirely on `phpunit-mock-objects 3.4.4` semantics the manifest could not settle.
- **State the declared runtime matrix vs the review's own environment.** `tox.ini` envlists, CI matrices, and classifiers can pin runtimes (py27, a locale, a platform) where a defect reproduces that the reviewer's sandbox never will — a green local check on the reviewer's UTF-8 Python 3 box proves nothing about a cp1252 CI leg. Name the matrix so the reviewer knows which findings its own environment cannot settle.
- **State where dependency source is readable, or that it is not.** A vendored tree, `node_modules`, or an installed sibling checkout can settle a library-semantics question by reading; if none is reachable from the review tree, say so, so the reviewer caps confidence instead of hunting.

## Load matching checklists

The checklists are the `checklists` slot. List it per [slots.md](slots.md), and keep every file whose `applies-to` matches the diff: a path glob matches a changed file, and a plain-English condition matches when it holds. A checklist that loads with another one says so in its own `applies-to`.

Read only each checklist's frontmatter: use the Read tool with a `limit` that reaches the closing `---`. The skill MUST NOT read a checklist's body or [footguns.md](footguns.md) into its own context, because the reviewer reads them and the skill's copy is carried on every later turn. The brief MUST give the reviewer the absolute path of every kept checklist and of footguns.md, and MUST tell it to read each one in full before it reviews. In a parallel review, every lens gets the same paths.

In addition to the stack matches above, ALWAYS pass [footguns.md](footguns.md) — the cross-stack list of recurring class-bugs accumulated by the post-review retro. It applies to every stack. It is a *reference*, not a checklist: it sits beside this file in `<root>/core/references/`, not in the `checklists` slot listed above, and a run that looked for it there and gave up has lost the one list that applies to every review.

## When a repo rule and a checklist line disagree

The checklists are general defaults. A rule the repo wrote down, and that this review loaded per [repo-standards.md](repo-standards.md), wins over a checklist line that contradicts it. Pass both to the reviewer. Coverage names each conflict that was applied, in one line per conflict: `Standards override: <checklist> "<gist of the line>" → <repo path>`. A rule that the review did not load cannot override a checklist line.
