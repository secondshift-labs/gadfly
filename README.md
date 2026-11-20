<p align="center"><img src="assets/gadfly-outlined.png" width="160" alt="gadfly logo: a grumpy cartoon fly"></p>

<h1 align="center">gadfly</h1>

<p align="center"><em>Code review that tries to refute itself.</em></p>

Gadfly is a code-review package for Claude Code, Pi, and Codex. It reviews local changes, pull requests, whole repositories, and batches of PRs.

## Why gadfly

- **Bug claims are challenged before you see them.** For a pull request or a repository, a panel of verifier agents on a different model tries to refute each checkable defect. A refuted claim is dropped, and a judgment call goes to you as the reviewer's opinion.
- **It never posts or edits for you.** Reviewer agents are read-only. A PR review ends as a local loupe draft, which you read and publish yourself.
- **One package, three harnesses.** The same method runs in Claude Code, Codex, and Pi.
- **Your team's rules without a fork.** An overlay adds your own lenses, checklists, and context steps from a folder outside this repository.

## How it works

1. The skill reads the change and its context, and picks the checklists for its stack.
2. A read-only reviewer agent finds the problems. For local changes or a PR, ask for an in-depth review to get a team of lens reviewers instead of one.
3. For a PR or a repository, verifiers on a different model try to refute each checkable defect. You get the result in the session, as a loupe draft, or as a report.

## Skills

Ask in plain words, such as "review my changes", or name the skill.

| Skill | Use it to | It ends with |
|---|---|---|
| `gadfly-review-local` | review uncommitted or unpushed changes before you commit or push. Ask for "an in-depth review with multiple agents" to get a team of lens reviewers instead of one. | findings in the session |
| `gadfly-review-pr` | review one pull request, from inside a local clone of its repository. | a local loupe draft, which you review and publish yourself. The skill never posts to GitHub. |
| `gadfly-review-repo` | review a whole repository, one directory chunk at a time. | a report grouped by concern |
| `gadfly-review-batch` | start one PR review per pull request, each in its own Orca worktree and agent. Claude Code only. | the list of launched agents. You follow up in Orca. |

Claude Code names a skill `/gadfly:gadfly-review-local`, Pi names it `/skill:gadfly-review-local`, and Codex uses the bare name.

## Install

gadfly is a private repository, so you MUST have read access to `secondshift-labs/gadfly`. Pin a [release tag](https://github.com/secondshift-labs/gadfly/releases) in place of `vX.Y.Z`.

```sh
# Claude Code
/plugin marketplace add secondshift-labs/gadfly#vX.Y.Z
/plugin install gadfly@gadfly

# Codex
codex plugin marketplace add secondshift-labs/gadfly --ref vX.Y.Z
codex plugin add gadfly@gadfly

# Pi
pi install npm:pi-subagents
pi install git:github.com/secondshift-labs/gadfly@vX.Y.Z
```

[Install](docs/install.md) covers each skill's requirements, upgrading to a new tag, local checkouts, and settings.

## Documentation

- [Install](docs/install.md): requirements, each harness, skill and agent names, and settings.
- [Overlays](docs/overlays.md): adding a team's own review material through `GADFLY_OVERLAY`.
- [Slots](core/references/slots.md): the full overlay procedure.
- [Contributing](AGENTS.md): setup, layout, rules, how to extend gadfly, and how a change reaches `main`.
- [Releasing](docs/releasing.md): how a release is cut.
- [Regression bench](bench/README.md): the check a method change must pass before release.
- [Changelog](CHANGELOG.md): every release.

## License

MIT. See [LICENSE](LICENSE).
