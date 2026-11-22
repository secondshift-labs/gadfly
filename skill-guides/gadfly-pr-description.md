---
name: gadfly-pr-description
summary: Write or refresh the description of a pull request
description: >-
  Author or refresh a GitHub pull-request description in a house style — a short body for a reader who stops early, with steps to test it. Not an exhaustive changelog. Verifies every claim against the PR's real diff first, and scopes to what the PR actually contains (the remote head ref), not the local branch. Trigger on: "write a PR description", "update the PR body", "is the PR description up to date", "describe this PR", "refresh the description on #123", or any variant. It owns the body text only and creates no pull request, and it works on already-open PRs too.
argument-hint: "[PR number, or empty to detect from the current branch]"
---

# PR Description

Write a new PR body, or fix an existing one, for a reviewer who skims. Many reviewers stop after a few lines, so the body MUST put what they need first and stay short. The body is a map, not a transcript — the diff is the source of truth, so the description's job is to frame it, not re-list it.

## Step 1 — Resolve the PR and gather ground truth

Identify the PR. Use `$ARGUMENTS` if it's a number; otherwise detect from the branch with `gh pr view`. If no PR exists for the branch, say so — this skill describes an open PR, it doesn't create one.

`git fetch origin` first — this skill usually runs right after the push that needs describing, and a stale local view of the remote refs defeats the whole "describe the remote head" discipline below. If the fetch fails (offline, auth), you MUST stop and report rather than describe possibly-stale refs.

Pull what the PR actually is:

```
gh pr view <n> --json title,body,headRefName,baseRefName,commits,files,url
```

**Describe the remote head, not your local branch.** The local branch often carries commits the PR doesn't — a stacked follow-up, an unrelated WIP, an unpushed experiment. Reconcile before writing:

```
git rev-list --left-right --count origin/<headRefName>...HEAD
```

If local is ahead of `origin/<headRefName>`, the extra commits are NOT in the PR. Scope everything to `origin/<headRefName>`. (This is the easy mistake: a follow-up ticket's stack sitting on top of the branch you're describing.)

Read the real diff — this is what you're describing:

```
git diff origin/<baseRefName>...origin/<headRefName>
```

**Prefer this local three-dot diff over `gh pr diff` / `gh pr view --json files` as the source of truth.** GitHub's computed diff and file list lag the actual refs for a while after a push — especially a force-push — so right after you push they can omit files that genuinely changed. Use both `origin/` refs so the comparison matches what GitHub will eventually render, which matters when the base branch also moves (a stacked PR). (These `origin/<headRefName>` refs assume a same-repo PR; a PR opened from a fork has no such ref under `origin` — for a fork PR, fall back to `gh pr diff` or fetch `pull/<n>/head` first.)

## Step 2 — Verify claims against the diff

Drift between the body and the code is the failure mode this skill exists to prevent. Before writing (or when refreshing), check every concrete claim against the diff: file/commit counts, task or script names, version pins, what's included vs. excluded. If the body enumerates something volatile (an exact list of added tasks, a file count) and the diff disagrees, the body is wrong — fix it or stop enumerating.

**Verification claims in an existing body are claims too.** A refresh inherits lines like "actionlint clean" or "tested locally" — re-verify them or delete them; never carry them forward unchecked. A claim that was true three commits ago is now just an unverified assertion a reviewer will trust.

## Step 3 — Write for a reader who stops early

Use this order. Drop any optional section that does not apply rather than padding it.

Every command, path and task name in the body MUST exist at `origin/<headRefName>` — check it with `git ls-tree -r origin/<headRefName>` or `git show origin/<headRefName>:<path>`. Take ticket keys and URLs from the branch name, the commits or `gh` output. MUST NOT invent any of them.

1. **Opening** — two or three sentences, no heading: what changed and why. A reader who stops here MUST still know what the PR does. Lead with the problem or the outcome, not the mechanism. Include any caveat a reviewer must hold in their head (e.g. "until PROJ-123 lands, the old repo stays the live deploy source").
2. **Before merge or deploy** *(only when it applies)* — anything a reviewer or deployer MUST do or know: a manual step, a risk, a deploy order, an infra apply, a secret to set. One short line or paragraph each. Link the runbook or README that holds the command rather than restating it, unless the command is one line. Put this section in one GitHub alert, so a skimmer cannot miss it. Use `[!WARNING]` when it holds any risk, and `[!IMPORTANT]` otherwise.
3. **How to test** — a `### How to test` heading over numbered steps. Each step is a command or action a reviewer can copy and paste, followed by its expected result:

   ```
   1. `<command>` — <what the reviewer sees>.
   2. Open <page> as <user> — <what the reviewer sees>.
   ```

   - Link only a preview deploy you opened, and give the pattern for the rest (`?mfe-<name>=<branch>`) rather than guessing each route.
   - Name any setup the steps assume (a running local stack, a seeded user) in the first step.
   - When no manual test applies, keep the heading and write one line under it that says so and names the automated check that covers it (the CI job or the test file), or says that none does.
   - When the PR or this session shows that something was not tested, say so in one line ("Not tested in a cluster."). Otherwise leave it out. MUST NOT claim a check ran unless it ran this session or the PR shows a green run.
4. **Worth knowing** *(optional)* — only what a reviewer would otherwise trip on: a deliberate tradeoff, a hook that installs its own deps, an intentional no-op, a path that looks wrong but isn't. Omit it when nothing is surprising.
5. **Not in this PR** *(optional)* — scope boundaries, one line each. It matters most for stacked PRs, where "this is the other ticket's job" prevents wrong review comments.
6. **Footer** — link the ticket(s) with a markdown link if a Jira/issue key is in the branch name or commits. Preserve an existing "Generated with Claude Code" footer if present.

### Formatting

- Use one GitHub alert at most, and only for Before merge or deploy. An alert on every section makes none of them stand out. The marker MUST stand alone on the first line, and every line of the alert MUST start with `>`. On one line with the text, GitHub renders a plain quote:

  ```
  > [!WARNING]
  > <what to do, and the risk if it is skipped>
  ```

- When Worth knowing and Not in this PR both appear, each of them and How to test gets a `###` heading. Otherwise How to test keeps its heading, and any other section is a bold lead-in (`**Worth knowing:** …`) followed by one sentence or flat one-line bullets. The alert and the footer never take a heading.
- Put every command, path and file name in a code span. MUST NOT put a link, a ticket key or a `#123` reference in a code span, because that stops it being a link.
- MUST NOT use tables, nested bullets, or bold in the middle of a sentence.
- These rules apply to what you write. Content preserved from another author keeps its own formatting.

### Size and style

- Size the body to the change. A one-line fix gets the opening and a one-line test note. A six-file fix with a deploy caveat fits in five short paragraphs, about 150 words. A typical PR SHOULD fit on one screen. Past that, link an existing doc or cut.
- No paragraph over three sentences, and one line per bullet.
- MUST NOT restate what the diff or a linked doc already says: file lists, attribute or field lists, config values, README content. Link the doc instead.
- Cut verification play-by-play ("ran lint ✓, ran tests ✓"), granular bullets, and step logs — the reviewer trusts CI for that and reads the diff for the rest. A single load-bearing *pointer* is fine, though: "validated by the green preview-deploy run" or "release-please dry-run clean" frames real evidence without becoming a log.
- Prefer not enumerating volatile lists (exact task names, file counts) unless they're load-bearing — they drift the moment the next commit lands, which is how bodies go stale.
- No emojis unless the existing body already uses them; match the repo's tone.

## Step 4 — Apply

Write the body to a temp file, then run a plain-language rewrite skill over it, if one is registered. It touches sentences only, so the section structure above stands, and it MUST NOT alter a claim Step 2 verified or any command, path or URL in the body, and it MUST skip content preserved from another author. Such a skill lives in another plugin, and this one also ships as a standalone `.skill` import where no other skill is reachable. When none is registered, skip the pass rather than stop: Size and style above already govern the body. **Before overwriting the live PR body, gate:** show the user the proposed body (on a refresh, the diff against the current one) and get explicit go-ahead — this is an outward-facing write, and a refresh can clobber human-written content. After approval, apply it (quoting and markdown survive intact via the temp file); remove the temp file after:

```
gh pr edit <n> --body-file /tmp/pr-<n>-body.md
```

When **refreshing** an existing body, prefer a targeted fix: keep the prose that's still accurate, correct only what drifted, re-verify against the current diff. Rewrite wholesale only when the structure is wrong or the user asks to trim. A body with no opening summary or no How to test section, or one far over the size in Size and style, counts as the wrong structure. Move an existing human-written test section under How to test with its steps word for word, rather than adding a second section. Preserving other people's content wins over a wholesale rewrite. **Preserve sections you didn't author** — a reviewer's checklist, a teammate's note, a manual test matrix. Edit the description's claims, not other people's additions.

Show the user the result (or the diff of what changed) and stop.

## Rules

- Describe `origin/<headRefName>`, never the local working tree. Verify the ahead/behind count before trusting any local file as "what the PR contains".
- This skill touches the PR body only. It MUST NOT commit, push, or alter code — if the body can't be made accurate without a code change, surface that as a finding instead.
- Every factual claim MUST be checked against the diff. When unsure whether something is true, leave it out — an omission is cheaper than a wrong claim a reviewer acts on.
