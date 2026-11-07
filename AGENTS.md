# Working in the gadfly repository

These rules hold for every change to this repository.

- You MUST run `mise run check` before a commit, and it MUST pass.
- A commit subject MUST be a Conventional Commit: `type(scope): summary`, with a lowercase imperative summary of at most 72 characters and no trailing period. release-please reads the subjects on `main` to pick the version and write the changelog, and `docs/releasing.md` lists which types bump what. The commit-msg hook checks the subject.
- A lens, a checklist, or a recon axis MUST be one new file in its slot folder under `core/`, with the frontmatter that `core/references/slots.md` lists. You MUST NOT add a link or a path to a slot file from any other file. Prose MAY name a lens or a checklist as a word.
- A new agent MUST add `agents/<agent>.md`, a Pi adapter in `harnesses/pi/agents/`, and an entry in `harnesses/codex/models.toml`.
- A new harness MUST add `harnesses/<name>/runtime.md` with `agent-adapters` in its frontmatter, its adapters, and its manifest at the root.
- Shared text MUST NOT name a home or work setting. `scripts/deny-strings.txt` lists the patterns, and `scripts/check_package.py` refuses them in `core/`, `skills/`, `agents/`, and `harnesses/`. Setting-specific text goes in an overlay.
- Skill descriptions MUST name only gadfly skills.
- The versions in `package.json`, `.claude-plugin/plugin.json`, `.codex-plugin/plugin.json`, and every `skills/*/SKILL.md` MUST match.
- A change to the review method MUST get its own bench run against the last release. Run `mise run bench` and read `bench/README.md` first, because it costs real money.
- You MUST NOT cut a release tag before the regression check passes.
