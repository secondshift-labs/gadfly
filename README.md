<p align="center"><img src="assets/gadfly-outlined.png" width="160" alt="gadfly logo: a grumpy cartoon fly"></p>

<h1 align="center">gadfly</h1>

<p align="center">Code review skills for developers who work in Claude Code, Codex, or Pi.</p>

gadfly reviews local changes, pull requests, whole repositories, and batches of pull requests. An AI review that reports every hunch buries its real bugs in noise, and one that posts for you puts that noise in front of your team. gadfly runs read-only reviewer agents, then for a pull request or a repository has a panel of verifier agents on a different model try to refute each bug claim before you see it. A review never posts or edits for you. In Claude Code, a hook also refuses a reviewer agent's command that would write to GitHub, push, or publish. The same method runs in all three harnesses, the agent tools that gadfly plugs into, and a team can add its own rules without a fork.

## Quick start

Install the `gadfly` binary. The installer then installs the gadfly plugin, at the same release, in each of Claude Code, Codex and Pi on `PATH`:

```sh
curl -fsSL https://secondshift-labs.github.io/gadfly/install.sh | sh
```

To install the plugin by hand, replace `vX.Y.Z` with a [release tag](https://github.com/secondshift-labs/gadfly/releases), and run the lines for your harness:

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

Every skill needs the `gadfly` binary. The `gadfly` binary checks a machine with `gadfly doctor`, keeps the settings, updates itself and the plugin with `gadfly update`, prints the queue of pull requests with `gadfly queue`, and prints each skill's guide with `gadfly skills get`, which is where a skill's file sends the agent. The command above installs it. A `gadfly` that mise or Homebrew installed does not update itself: a command says when a release is out, and names that tool's command, then `gadfly update`, which installs the plugin at the new release.

Then open a session in a repository that has uncommitted changes and ask for `review my changes`. The findings come back in the session.

[Install](docs/install.md) covers each skill's requirements, the binary, upgrading to a new tag, local checkouts, and the skill and agent names in each harness. [The command reference](skill-guides/gadfly-cli.md) covers the binary's commands. It is the guide of the skill `gadfly-cli`, so `gadfly skills get gadfly-cli` prints it too. [orca-bots](https://github.com/secondshift-labs/orca-bots) runs the review sweep on a schedule, as an Orca bot. [Extensions](docs/extensions.md) covers a program of your organization that supplies a flavor, adds checks to `gadfly doctor`, and adds its own commands. [CHANGELOG.md](CHANGELOG.md) lists every release.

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
| `gadfly-pr-queue` | see which pull requests wait on your review, and which of your own need something from you. | a list in the session. It writes nothing to GitHub. |
| `gadfly-pr-feedback` | work through the review feedback on your own pull request: sort it, fix what you approve, and answer the threads. | commits and a push that you confirm, and replies on the threads |
| `gadfly-pr-description` | write or refresh a pull request's description, with each claim checked against its diff. | the pull request's new description. It changes no code. |
| `gadfly-cli` | check a machine, read or change a setting, update gadfly, or look up what a `gadfly` command does. | an answer in the session. It is the reference for the `gadfly` command, and it reviews nothing. |

loupe is a local tool that holds review comments as a draft until you publish them. Orca is a workspace manager that runs agents in their own git worktrees.

For local changes or a pull request, ask for "an in-depth review with multiple agents" to get a team of lens reviewers instead of one. A lens is a reviewer's single focus, such as security, performance, or tests. A large or cross-cutting change gets a team without the request.

A report has four sections: Findings, Needs human judgment, Coverage, and Withdrawn. A repository review leaves out Withdrawn. [How it works](docs/how-it-works.md#the-report) says what each one holds.

## Configuration

`gadfly settings` shows every setting and where its value comes from, and `gadfly settings set <key> <value>` changes one. A variable goes before the settings file.

- The setting `flavor`, or the variable `GADFLY_FLAVOR`, names a flavor: a folder outside this repository that adds your team's own lenses, checklists, and context steps. A checklist holds the review rules for one stack, such as Go or Terraform. A flavor can also replace a default file with a recorded override, and give your team's defaults for the settings. Without one, the review uses the default flavor alone.
- `GADFLY_CLONE_ROOT` tells `gadfly-review-pr` where your clones live, so it can find the right one. The default is `~/projects`.

[Install](docs/install.md#settings) lists every setting, and [Flavors](docs/flavors.md) shows how to write a flavor.

## How it works

1. The skill reads the change and its context, and loads the checklists for its stack.
2. Read-only reviewer agents find the problems: one reviewer, or a team with one lens each.
3. For a pull request or a repository, three blind verifiers on a different model vote on each checkable defect. A refuted claim is dropped, and a judgment call goes to you as the reviewer's opinion.
4. The skill merges duplicates and hands back the report, which names what went unchecked.

[How it works](docs/how-it-works.md) covers the five stages, the lenses, and how the panel votes.

## Benchmark

<!-- Generated by `python3 bench/results.py readme` from bench/results.jsonl. Do not edit by hand. -->
<!-- bench-results label=gadfly-bench-20261121-223918 release=v3.4.0 -->
Measured on 2026-11-21 for gadfly v3.4.0 (commit `88bcb7762b23`, run `gadfly-bench-20261121-223918`). Gadfly reviewed each of the 10 cases in `bench/cases-pilot.txt`, a subset of the [Code Review Benchmark](https://github.com/withmartian/code-review-benchmark), 3 times. An LLM judge, `claude-opus-4-5-20251101` (cli transport), extracted the issues that each review raises and matched them to the human review comments in the benchmark's answer key.

Precision is the matched comments over the matched comments plus the issues that matched no comment, and the copies of a matched issue do not count. Recall is the share of the answer key's comments that an extracted issue matched. F1 combines the two per case and is averaged over the cases. It is not a share of correct findings: a real defect that no human comment names lowers precision.

| Measure | Mean | SD |
|---|---|---|
| F1 | 0.44 | 0.05 |
| Precision | 0.36 | 0.04 |
| Recall | 0.69 | 0.04 |
| Cost per review | $1.74 | $0.07 |

Each figure is the mean and standard deviation over the 3 runs. Cost is Claude Code's list-price estimate, not a bill. [bench/RESULTS.md](bench/RESULTS.md) lists every recorded run.
<!-- /bench-results -->

## Development

```sh
mise trust && mise install
mise exec -- lefthook install
mise run check
```

The first two lines set up a clone and its git hooks. `mise run check` runs the package check and the tests, and it MUST pass before a commit. [CONTRIBUTING.md](CONTRIBUTING.md) covers the layout, the rules, how to extend gadfly, and how a pull request reaches `main`. [Releasing](docs/releasing.md) covers how a release is cut, and the [regression bench](bench/README.md) is the check a method change must pass before release.

## License

MIT. See [LICENSE](LICENSE).
