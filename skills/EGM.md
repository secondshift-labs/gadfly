# skills

## Overview

This folder holds the four gadfly skills, one folder each. A skill is a `SKILL.md` file of instructions, and a reference that only one skill reads sits in that skill's own `references` folder. Three of the four skills are markdown only. The batch skill is the one that ships executable code.

Every `SKILL.md` here carries a `version:` line. The package check requires those versions to match the package manifests and to end with the release-please marker.

## Subdirectories & Boundaries

- gadfly-review-batch: [gadfly-review-batch/EGM.md](./gadfly-review-batch/EGM.md) - Launches PR reviews as background agents, one Orca worktree and terminal per PR, after it works out how the PRs relate. Its `scripts` folder holds the `review-batch` and `launch-tab` executables and their decision modules. It dispatches and stops: it never publishes and never merges.
- gadfly-review-local: [gadfly-review-local/SKILL.md](./gadfly-review-local/SKILL.md) - Reviews local uncommitted or unpushed changes, then reports and stops. Markdown only, so it has no contract file.
- gadfly-review-pr: [gadfly-review-pr/SKILL.md](./gadfly-review-pr/SKILL.md) - Reviews one pull request and prepares the verified findings as a local loupe draft that the user publishes. It never posts to GitHub itself. Markdown only, so it has no contract file. The batch skill runs this skill once per PR by default.
- gadfly-review-repo: [gadfly-review-repo/SKILL.md](./gadfly-review-repo/SKILL.md) - Reviews a whole codebase in directory-based chunks and aggregates the findings into one report. Markdown only, so it has no contract file.

## Verification

- Run: `mise run check` from the repository root.
