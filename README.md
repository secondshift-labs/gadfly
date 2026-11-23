<p align="center"><img src="assets/gadfly-outlined.png" width="160" alt="gadfly logo: a grumpy cartoon fly"></p>

<h1 align="center">gadfly</h1>

<p align="center">Code review skills for developers who work in Claude Code, Codex, or Pi.</p>

gadfly reviews local changes, pull requests, whole repositories, and batches of pull requests. An AI review that reports every hunch buries its real bugs in noise, and one that posts for you puts that noise in front of your team. gadfly runs read-only reviewer agents, then for a pull request or a repository has a panel of verifier agents on a different model try to refute each bug claim before you see it. It never posts or edits for you. The same method runs in all three harnesses, the agent tools that gadfly plugs into, and a team can add its own rules without a fork.

## Quick start

gadfly is a private repository, so you MUST have read access to `secondshift-labs/gadfly`. Replace `vX.Y.Z` with a [release tag](https://github.com/secondshift-labs/gadfly/releases), and run the lines for your harness:

```sh
# Claude Code
claude plugin marketplace add secondshift-labs/gadfly#vX.Y.Z
claude plugin install gadfly@gadfly

# Codex
codex plugin marketplace add secondshift-labs/gadfly --ref vX.Y.Z
codex plugin add gadfly@gadfly

# Pi
pi install npm:pi-subagents
pi install git:github.com/secondshift-labs/gadfly@vX.Y.Z
```

Then open a session in a repository that has uncommitted changes and ask for `review my changes`. The findings come back in the session.

[Install](docs/install.md) covers each skill's requirements, upgrading to a new tag, local checkouts, and the skill and agent names in each harness. [CHANGELOG.md](CHANGELOG.md) lists every release.

## Usage

Ask in plain words, such as "review my changes", or name the skill. Claude Code names a skill `/gadfly:gadfly-review-local`, Pi names it `/skill:gadfly-review-local`, and Codex uses the bare name. In Claude Code:

```text
/gadfly:gadfly-review-local
/gadfly:gadfly-review-pr 123
```

The first reviews your uncommitted changes, or everything on the branch since its base when the tree is clean. The second reviews pull request 123, and it MUST run from inside a local clone of that pull request's repository.

| Skill | Use it to | It ends with |
|---|---|---|
| `gadfly-review-local` | review uncommitted changes or a branch before you commit or push | findings in the session |
| `gadfly-review-pr` | review one pull request | a local loupe draft, which you review and publish yourself. The skill never posts to GitHub. |
| `gadfly-review-repo` | review a whole repository, one directory chunk at a time | a report grouped by concern |
| `gadfly-review-batch` | start one PR review per pull request, each in its own Orca worktree and agent. Claude Code only. | the list of launched agents. You follow up in Orca. |

loupe is a local tool that holds review comments as a draft until you publish them. Orca is a workspace manager that runs agents in their own git worktrees.

For local changes or a pull request, ask for "an in-depth review with multiple agents" to get a team of lens reviewers instead of one. A lens is a reviewer's single focus, such as security, performance, or tests. A large or cross-cutting change gets a team without the request.

### The report

A local review shows its report in the session. A PR review puts the findings in a loupe draft and the rest in the session. A repository review has no Withdrawn list.

| Section | What it holds |
|---|---|
| Findings | Real problems, each with a file, a line, and what goes wrong. Labels follow [Conventional Comments](https://conventionalcomments.org). |
| Needs human judgment | Questions about intent or a product rule. The review first tries to settle each one from the repository and its history. A PR review asks you the rest during the run. |
| Coverage | What the review did not check, and why. A gap is named, so it never reads as a pass. |
| Withdrawn | Comments that change nothing a user or caller would notice, such as style or naming. They are listed so you can bring one back. |

## Configuration

Settings are environment variables. Set them at user level.

- `GADFLY_OVERLAY` is the path to an overlay: a folder outside this repository that adds your team's own lenses, checklists, and context steps. A checklist holds the review rules for one stack, such as Go or Terraform. Without it, the review uses the core alone.
- `GADFLY_CLONE_ROOT` tells `gadfly-review-pr` where your clones live, so it can find the right one. The default is `~/projects`.

[Install](docs/install.md#settings) lists every setting, and [Overlays](docs/overlays.md) shows how to write an overlay.

## How it works

1. The skill reads the change and its context, and loads the checklists for its stack.
2. Reviewer agents with no edit tools find the problems: one reviewer, or a team with one lens each.
3. For a pull request or a repository, three blind verifiers on a different model vote on each checkable defect. A refuted claim is dropped, and a judgment call goes to you as the reviewer's opinion.
4. The skill merges duplicates and hands back the report, which names what went unchecked.

[How it works](docs/how-it-works.md) covers the five stages, the lenses, and how the panel votes.

## Development

```sh
mise trust && mise install
mise exec -- lefthook install
mise run check
```

The first two lines set up a clone and its git hooks. `mise run check` runs the package check and the tests, and it MUST pass before a commit. [AGENTS.md](AGENTS.md) covers the layout, the rules, how to extend gadfly, and how a change reaches `main`. [Releasing](docs/releasing.md) covers how a release is cut, and the [regression bench](bench/README.md) is the check a method change must pass before release.

## License

MIT. See [LICENSE](LICENSE).
