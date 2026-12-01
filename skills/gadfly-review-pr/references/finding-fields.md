# Finding fields — what a gadfly finding gives `loupe add`

Read at SKILL.md Step 10. `loupe add --help` is the authority on what each field accepts; this file says which half of a gadfly finding fills it, and which fields you judge rather than translate.

## Label, blocking and location

| gadfly finding | loupe input |
|---|---|
| `issue (blocking)` | `"label": "issue", "blocking": true` |
| `issue (non-blocking)` | `"label": "issue"` |
| `suggestion`, `question` | the same `"label"`, plus `"blocking": true` when it meets Step 10's blocking test |
| `thought`, `nitpick`, `note`, any other label | the label verbatim — loupe accepts it unchanged and counts it as `other` |
| a file and line | `"location": {"path": …, "line": …, "side": "RIGHT"}`, plus `"startLine"` for a range |
| no line, or a path outside the stored diff | `"general": true`, with `` `file` Lnn `` in the body |

## Title, body and impact

**Title** is the finding's short title. **Body** and **impact** split the explanation and MUST NOT duplicate each other: the body carries the evidence and the correction, impact carries what goes wrong. A merged finding sits at its first site, per `<core>/references/compression.md`, and its body names every other site.

All three follow `<core>/references/review-prose.md`. A title MUST NOT exceed 12 words, a body 3 sentences, and impact 2 sentences. Evidence that does not fit goes in a code fence or `suggestedFix`.

**Hold to these caps on `loupe add`, whether or not a hook checks them. The caps count more than the evidence.** Count sentences and words before you write the findings file:

- `**Untested fix:**` and the one-line panel dissent each spend one of the body's 3 sentences. Trim the evidence to leave room for them.
- A one-word reachability tag such as `Live.` counts as an impact sentence.
- Every sentence MUST stay at or under 25 words.
- Write or rewrite the `--from` file in its own call, never in the same Bash call as `loupe add`. The hook reads the file before the call runs, so it checks the text from before the rewrite.

## The rest of the fields

| loupe field | gadfly source | rule |
|---|---|---|
| `severity` | you, at Step 8 | `critical` data loss, a security hole, user-facing production breakage · `major` wrong results, a broken build for someone else · `minor` real but bounded — a narrow path, recoverable · `trivial` cosmetic, a stale doc, naming. Independent of `blocking`: a trivial finding can block and a major one may not. Omit for `question` and `note` — the reviewer agent gives those labels no severity, and MUST NOT invent one to fill the column. A severity invented for them is the failure this forbids. The one exception is a `note` the scope cap made from an `issue`: it keeps that issue's severity, unrecorded in this field. |
| `impact` | the reviewer's consequence clause | What goes wrong, and under what input. Carries the reviewer's `Breaks when:` clause where it gave one, and MUST state which of `<core>/references/selection.md`'s three reachabilities the finding is — for `armed` and `latent`, the change or caller that would have to appear. It informs the reader and never decides visibility. Omit the whole field where the reviewer stated a mechanism and no consequence — compression.md's rule against writing the missing half binds here too. |
| `verified` | the reviewer's repro | `reproduced` when the reviewer names a command it ran that exhibited the failure. **Omit it otherwise** — MUST NOT supply `plausible`, which was 9 of 10 published values and so said nothing. A verification-panel confirm is three agents reasoning, not a run: it MUST NOT make a finding `reproduced`, whatever the panel marked it, and neither may a command run against an environment not shown to serve the reviewed commit. |
| `suggestedFix` | the reviewer's fix | A fix the reviewer traced. One it did not trace stays body prose behind its `Untested fix:` prefix and MUST NOT go here — loupe renders `suggestedFix` in an inert fence, and the fence is what tells the reader it was checked. |
| `references` | URLs the reviewer opened | At most six `http`/`https`, and only a URL the finding rests on: a linked issue, an upstream doc, a spec. MUST NOT make up a plausible-looking URL — a fabricated link published on a coworker's PR is the hazard this rule exists for. The PR's own URL and files in the repo are never references; the location already says where.  |
| `confidence` | translated, never judged | `likely` → `"medium"`, `unverified` → `"low"`. **Omit for `confirmed`**, which was 22 of 26 published values. A finding the reviewer gave no confidence MUST omit the field. |

`severity` is the one field here you judge rather than translate, the way Step 10 already judges `blocking`. Read it off the consequence the finding states, never off its label. **Judge it at Step 8**. It orders the draft and informs `blocking`, and it does not decide what `<core>/references/selection.md` withdraws. This row only records what you judged there.

**Omission is the default on `verified` and `confidence`, and it means the ordinary case** — not reproduced, and confident. On `confidence` the absence covers both a `confirmed` tag and a reviewer that gave none, and is read as confident either way. Each line exists to mark the exception, so a column that is 85–90% one value is a line spent per finding to say what a reader already assumes. A later pass MUST NOT "fix" the absence back into a stated `plausible` or `high`.

## Lenses

On a team review, each finding carries `"lenses"`: the tags from its reviewers' `Lens:` lines, kept through the merge per `<core>/references/parallel-review.md` and `<core>/references/compression.md`. Omit the field on a solo review, and on a finding that no lens raised, such as one you raised yourself. MUST NOT list a lens that did not run. Before the write, apply loupe's rules: a tag MUST match `^[a-z0-9][a-z0-9-]{0,39}$` and a finding takes at most 8 tags. Past 8, keep the first 8 in spawn order and drop the rest. Lowercase a name such as `API_DX` and replace `_` with `-` only when the result then matches. Otherwise drop the tag. When two lenses end up with one tag, give the later lens in the team order a `-2` suffix, cut to keep the tag within 40 characters, so loupe keeps both. Name the mapping in Coverage. Name every dropped tag in Coverage, because loupe refuses the whole batch over one bad tag.

Send the field only to a loupe that takes it. Before you write the findings file, run `loupe add --help | grep -q '"lenses"'`. When it does not match, leave `lenses` out of every finding, and say in Coverage that this loupe predates the field. An older loupe refuses the whole batch over one unknown key, and the run would then stop at Step 10 after the review is paid for.

## Paths and Markdown

**Paths** are repository-relative, and a location follows `loupe add --help`. A refused location names valid lines nearby: choose the semantically right one, or make the finding general — MUST NOT take the nearest number blindly.

**Markdown boundary.** Loupe scans body and impact line by line: no raw HTML except `<details>` and `<summary>` tags alone on their lines, no HTML comments, every fence closed, 64 KiB at most.
