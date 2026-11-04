# Resolving a ticket

Shared by `gadfly-review-pr` (Step 5.5) and by any caller that builds a change from a ticket. Turns a ticket reference into a `$TICKET_CONTEXT` block: what was actually asked for, so a change can be judged against intent rather than only against itself.

**Best-effort where the ticket is context; blocking where it is the specification.** The two callers are not in the same position, and collapsing them is how this file once contradicted one of its callers.

- **A review** (`gadfly-review-pr` Step 5.5, or a caller that reviews a branch) has the diff regardless. Losing the ticket costs the intent lens, not the run: record why and carry on.
- **A caller that builds from a ticket** has nothing else. The ticket *is* the scope, so continuing means building an invented one — that caller therefore names the ticket that failed and stops, and that is correct rather than an exception to be softened here.

The one thing that MUST NOT happen either way is silently proceeding as though no ticket was ever referenced.

## Step 1 — Detect a reference

The caller decides which of these apply. A change may carry both a GitHub issue and a Jira key; resolve each system independently rather than stopping at the first hit.

**Given directly** (a caller that passes a ticket key directly) — the argument is a Jira key `[A-Z][A-Z0-9]+-[0-9]+` or a GitHub issue reference (`#123`, an issue URL). No detection needed.

**From a PR** (`gadfly-review-pr`) — GitHub's linked issues are the authoritative signal:

```bash
gh api graphql -f query='
  query($owner: String!, $repo: String!, $pr: Int!) {
    repository(owner: $owner, name: $repo) {
      pullRequest(number: $pr) {
        closingIssuesReferences(first: 10) {
          nodes { number title repository { nameWithOwner } }
        }
      }
    }
  }' -f owner="${PR_REPO%/*}" -f repo="${PR_REPO#*/}" -F pr="$PR_NUM" \
  --jq '.data.repository.pullRequest.closingIssuesReferences.nodes[]? | "\(.number)\t\(.title)\t\(.repository.nameWithOwner)"'
```

MUST NOT use `gh pr view --json closingIssuesReferences`. Like `baseRepository`, it is not a valid `--json` field on every installed `gh`, so the call errors and detection silently no-ops — the failure looks exactly like "no ticket linked". Query GraphQL directly. If it comes back empty, scan the PR title and body for `#<n>` or `Closes|Fixes|Resolves #<n>`.

**From a branch name** (either caller, last resort) — scan, in order, the title/body if there is one, then `headRefName` or the current branch, then commit messages, for a Jira key or a `/browse/ABC-123` URL. `ABC-123-add-widget` and `feature/ABC-123/...` both yield `ABC-123`.

**A bare number is ambiguous, and `gh` will not tell you.** `gh issue view <n>` on a number that is really a PR returns the PR's title and body with exit 0 — confirmed live. Taking that as a ticket turns a finished change into a specification and sends the run off to rebuild what already exists. So on the **given directly** path, probe first and treat a hit as a PR reference rather than a ticket:

```bash
gh pr view "<n>" --json number --jq .number 2>/dev/null   # non-empty ⇒ it is a PR, not an issue
```

This guard belongs here rather than only in a caller: this file declares itself the shared resolver, and the next caller to adopt the given-directly path inherits the hazard otherwise.

## Step 2 — Fetch it

**GitHub** — reliable, since `gh` is already a hard dependency:

```bash
gh issue view <n> --repo "<owner/repo>" --json title,body,labels
```

For a cross-repo linked issue, use the `nameWithOwner` the GraphQL query returned for that issue rather than the current repo.

**Jira** — via the Atlassian MCP (a `jira_get_issue`-style tool; discover it with ToolSearch). Fetch summary, description, comments, and any acceptance-criteria field. Read the comments for scope changes made after the description. A comment can re-scope the feature while the acceptance criteria stay unchanged — measured on ABC-123, where a comment outdated the PR's whole model.

The Atlassian MCP is **interactively authenticated**, so it is absent in exactly the headless, loop and cron runs that most want it. When it is unavailable or errors on the review path, MUST NOT fail: record `Jira ABC-123 referenced but not fetched (Atlassian MCP unavailable)` and continue. On a ticket seed the same failure stops the run, per the split above — headless is exactly where an unread ticket would otherwise be built from its key alone. Agents have no MCP access of their own, so this fetch MUST happen in the orchestrating thread — an agent receives only the resulting text.

A `403` that says the app is not installed is a site setting, not a transient fault. MUST NOT retry it with the `cloudId` from `getAccessibleAtlassianResources` or any other identifier: both return the same `403`. Treat the first `403` as the unavailable case above.

**The ticket is rarely the whole specification, and both things it points at have decided real findings.**

- **Follow-ups its own Out-of-scope section names.** Fetch each one and carry its scope text: that text, not the primary ticket, is the authority on what is deferred and who consumes what. Measured on ABC-296 — every one of the four false claims that review shipped was about the five follow-ups (ABC-297..301) the ticket named and the brief did not carry. Nothing downstream catches them either: the verifier panel is code-facing and the judge panel grades necessity, so a scope claim is in neither remit.
- **A spec or design doc linked from the PR body, not only from the ticket.** Follow the link and fetch the page. Measured: a Confluence page reachable only from the PR body was the highest-value context in its run — 7 of 11 findings were graded against its section numbers — and it was found by searching Confluence by hand rather than by any step here.

Both ride the same best-effort contract as the ticket itself on the review path: record what could not be fetched and continue.

## Step 3 — Build `$TICKET_CONTEXT`

A short block: ticket id, title, and the description or acceptance criteria trimmed of boilerplate, then each follow-up ticket and linked spec Step 2 resolved, under what defers it. Empty when nothing resolved.

**Check that the ticket matches the diff before you use it.** A key in a branch name or commit message can be a typo or a reused key. Compare the ticket's subject area with the paths and behavior the diff changes. When they do not match, MUST NOT grade the change against it: record `Jira ABC-123 resolved but likely the wrong key (<ticket area> vs <diff area>)` and treat intent as unknown. Measured: a ticket key resolved to an unrelated data-pipeline ticket for a UI change, and only the orchestrator noticed.

Pull out the **acceptance criteria as a discrete list** when the ticket has them. Both callers need them as items rather than prose — `gadfly-review-pr` checks the change against them, and a caller that builds from a ticket gates its completion claim on them.

Record which of three outcomes happened, for the caller's Coverage or report: the resolved ticket (`GH #<n>` / `Jira ABC-123`), `no ticket linked`, or `referenced but not fetched`. These are different facts and MUST NOT collapse into one — "no ticket" means intent was never stated, while "not fetched" means it exists and you could not read it.
