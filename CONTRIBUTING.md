# Contributing to gadfly

This guide is for anyone who changes gadfly: a fix, a new checklist or lens, a new harness, or a docs change. [README.md](README.md) is for people who install and use gadfly.

## Setup

Run these once per clone:

```sh
mise trust && mise install
mise exec -- lefthook install
```

[mise](https://mise.jdx.dev) installs the pinned tools. The lefthook hooks run `mise run check` before each commit and check each commit subject.

## Layout

- `skill-guides/` holds the skills' text, one file for each: `skill-guides/<name>.md`. The file's frontmatter is what a harness reads about the skill, and its body is the guide that `gadfly skills get <name>` prints. The binary carries each guide, so every skill needs the binary.
- `skills/` holds what a harness loads. `skills/<name>/SKILL.md` is a stub that tells the agent to run `gadfly skills get <name>`. `scripts/skill_stubs.py` writes each stub from the skill's guide and from `skill-stubs/stub.md`, the one text of every stub. You MUST NOT edit a `SKILL.md`. A reference that one skill reads stays in that skill's `references/` folder.
- `core/` holds the shared method: `references/` for the flow steps, `scripts/` for routing, and the slot folders `lenses/`, `checklists/`, and `recon/`. A slot is a folder that a review loads files from by their frontmatter.
- `agents/` holds the agent contracts. Claude Code loads them as agents. Pi and Codex read them by path.
- `harnesses/<name>/runtime.md` maps the skills' Claude Code mechanics onto one harness. Each guide reads it at its first step.
- `hooks/` holds the plugin's hooks for Claude Code: one keeps gadfly's agents from writing to GitHub, and one, when the setting `hooks.prNudge` is on, asks for a review before a branch's first pull request.
- `.claude-plugin/`, `.codex-plugin/`, `.agents/plugins/`, and `package.json` are the manifests for Claude Code, Codex, and Pi.
- `scripts/check_package.py` checks the package. `scripts/skill_stubs.py` writes the skills' stubs with `--write`, and checks them with no option. `scripts/release_gate.py` and `scripts/release.sh` run the release. `scripts/check_commit_msg.py` is the commit-msg hook.
- `bench/` runs the regression check, and `bench/passes.txt` records each pass. `bench/results.jsonl` is the results ledger, one row per recorded run, and `bench/RESULTS.md` is its generated view. `bench/experiments/` records one-off measurements of the method, with their result.
- `cmd/gadfly/` holds the entry point of the `gadfly` binary, and `internal/` holds its Go packages, one folder for each area. `guides.go` at the root embeds the skills' guides, because Go embeds a file only from a Go file's own folder or from below it. A Go file that holds logic has its test beside it. `mise run build` writes `dist/gadfly`. The reference for the commands is the guide of the skill `gadfly-cli`, `skill-guides/gadfly-cli.md`: a change to a command changes that guide in the same commit.
- `tests/` holds the Python tests that `mise run check` runs.
- `docs/` holds the user guides that the README links to, plus `releasing.md`. `assets/` holds the logo and the Slack emoji.

**The method** is `skills/`, `skill-guides/`, `core/`, `agents/`, `harnesses/`, `package.json`, `.claude-plugin/plugin.json`, and `.codex-plugin/plugin.json`, except the batch skill, `skills/gadfly-review-batch/` and `skill-guides/gadfly-review-batch.md`, which the bench never runs, and the `EGM.md` contract files, which no skill, agent or harness reads. A change to the method changes what a review does.

## Making a change

1. Branch from `main`.
2. Commit each logical change on its own. `mise run check` MUST pass for each commit, and the pre-commit hook runs it.
3. Run `gadfly-review-local` over the branch, pinned to its head commit, and fix the small, clear findings. A later commit needs a new review. Where an agent wrote any of the change, the review MUST run on a model from another vendor.
4. Rebase onto `origin/main` and open a pull request against `main`.
5. A maintainer reviews it and lands it with **Rebase and merge** or **Squash and merge**. Rebase and merge keeps each commit, for a pull request whose commits are each one logical change. Squash and merge lands one commit whose subject is the pull request's title and whose body is its description, for a pull request whose history holds review fixes. The repository allows no merge commits, so `main` keeps a linear history.

CI runs `mise run check` on a pull request, the same check that the pre-commit hook runs on your machine. It also checks the pull request's title with the commit-msg hook's rules. Say in the pull request what else you ran and what you could not verify.

### Draft specs

A spec that is drafted but not scheduled belongs in an issue titled `Draft spec: <topic>` with the `spec` label, not in `docs/designs/`. The **Draft spec** issue template sets both. A design in `docs/designs/` says the work is under way, so an idea that nobody has scheduled stays out of the repository.

When the work is picked up:

1. Assign the issue to yourself.
2. Write the design with your tool, starting from the issue body. With EGM, give the body to `/egm:egm-brainstorm`.
3. Put `Closes #<issue>` in the pull request body, so the merge closes the issue.

## Commit messages

A rebase merge puts each of your commits on `main`, and a squash merge puts one commit there whose subject is the pull request's title. release-please reads those subjects to pick the version and write the changelog. So every commit subject, and every pull request title, MUST be a Conventional Commit: `type(scope): summary`, with a lowercase imperative summary of at most 72 characters and no trailing period. A squash merge adds ` (#<number>)` to the title, and the limit counts that too.

Pick the type for what a gadfly user would notice. Use `feat` or `fix` for a change to what a review finds or reports. Use `docs`, `test`, `build`, `ci`, or `chore` for a change that users do not see. [Releasing](docs/releasing.md#commit-subjects) lists which types bump what.

## Rules

`mise run check` enforces most of these.

- Shared text MUST NOT name a home or work setting. `scripts/deny-strings.txt` lists the patterns, and `scripts/check_package.py` refuses them in `core/`, `skills/`, `skill-guides/`, `agents/`, and `harnesses/`, in `hooks/`, and in each `testdata` folder under `internal/`. Setting-specific text goes in a flavor, a folder outside this repository that [Flavors](docs/flavors.md) describes.
- Skill descriptions MUST name only gadfly skills.
- A skill's name MUST start with `gadfly-`, and its folder under `skills/` has the same name. Pi and Codex keep every skill in one list, so the prefix is what keeps a name from another package's.
- You MUST NOT link to a slot file or name its path from another file. Prose MAY name a lens or a checklist as a word.
- The versions in `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, `.release-please-manifest.json`, and every `skills/*/SKILL.md` MUST match. release-please bumps them, so you MUST NOT edit them by hand. A SKILL.md version line MUST end with `# x-release-please-version`, or release-please skips it.
- Go code MUST start a program only through `internal/proc`, from a list of arguments. It MUST NOT hand a command line to a shell.
- A fixture or a test MUST NOT name a real organization, repository or login, other than this project's own. Use made-up names.
- A test that runs git MUST run it in its own temporary repository with `git -C <dir>`. git exports `GIT_DIR` and `GIT_INDEX_FILE` to a hook, so the pre-commit hook unsets them before `mise run check`. A new hook that runs the tests MUST do the same, or the tests write into this repository.

## Extending gadfly

In this section an extension is material that is added to the package. In the `gadfly` command the word means a registered program.

Each extension MUST add exactly what its line below lists, with that frontmatter. No other file needs an edit. `mise run check` enforces the frontmatter, the links, and the rules above.

- **A stack checklist:** add `core/checklists/<stack>.md` with an `applies-to` list of path globs or short conditions. A checklist that loads with another one says so in its own `applies-to`.
- **A lens:** add `core/lenses/<name>.md` with `name`, `when`, `required`, and `model-tier` (`default` or `second-opinion`). Each runtime file maps the tiers to models.
- **A recon axis:** add `core/recon/<axis>.md` with `skills` (full skill names) and `when`.
- **A grounding or after-review step:** add it to a flavor. The core has none.
- **A reviewer agent:** add `agents/<agent>.md`, `harnesses/pi/agents/<agent>.md`, an `[<agent>]` entry in `harnesses/codex/models.toml`, and the agent's name to the `--role` choices in `harnesses/codex/review-agent.py`. It runs only once a skill spawns it.
- **A harness:** add `harnesses/<name>/runtime.md` with `agent-adapters` in its frontmatter (a path pattern with `<agent>`, or `none`), its adapters, and its manifest at the root.
- **A skill:** add `skill-guides/gadfly-<name>.md`. Its frontmatter holds `name`, a one-line `summary` for `gadfly skills list`, the `description` that makes the skill load, and where the skill has them an `argument-hint` and the `allowed-tools` that its commands need. Its body is the skill's text. Then run `python3 scripts/skill_stubs.py --write`, which writes `skills/gadfly-<name>/SKILL.md`. The glob in `release-please-config.json` picks the stub up, and the binary embeds the guide. `go test ./internal/skills/` holds the rules that tie a stub to its guide.

[core/references/slots.md](core/references/slots.md) gives the slot frontmatter in full.

## The bench and releases

A change to the method MUST get a regression run on the bench before it is released, but not before it is merged. A bench run costs real model quota, so a maintainer runs it before a release. [bench/README.md](bench/README.md) says how.

Maintainers cut releases with `mise run release`, which runs the release gate. [Releasing](docs/releasing.md) gives the whole procedure. release-please keeps a release pull request open on `release-please--branches--main`. That pull request MUST NOT be merged with GitHub's button, because the button skips the gate.

## License

By contributing, you agree that your contribution is licensed under the [MIT License](LICENSE).
