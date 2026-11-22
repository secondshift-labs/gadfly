# Selection — what the published default carries

Both diff-review skills run this after compression, over the whole compressed list: `gadfly-review-pr` at its merge step, before the prose passes, and `gadfly-review-local` before it presents findings. Compression merges and never drops. Selection is the separate, later step, and it **withdraws rather than deletes**. In a PR review, every finding still goes into the loupe draft, and the ones cut here are excluded there, restorable until publish. In a local review, the report lists every withdrawn finding at its end.

## The line

**Withdraw a finding when it names no concrete runtime consequence of the changed code.** Keep every finding that names one, whatever its label, severity or reachability.

A runtime consequence is one of these:

- a wrong result, a crash, or data loss or corruption
- a security or privacy exposure
- a resource or performance cost that a user or an operator would notice
- a broken contract with a caller

That includes a wrong result on a narrow path, a lost log field, an exception in a test helper, a security gap its reviewer rated `nitpick`, and a defect in the change's own new code that no caller reaches yet. A test that the change adds or edits, and that cannot fail or checks the wrong behavior, has a wrong result, so it is kept.

A finding that names no such consequence is below the bar:

- style, formatting and naming
- a stale comment, doc string or test name, where the test itself still checks the right thing
- missing documentation or comments
- a request for test coverage, by itself
- dead code or duplication that changes no behavior
- a type annotation that changes no behavior
- a design preference
- hardening that names no accepted input that makes the code fail
- a `praise`, a `thought`, or a plain `note` that asserts no consequence

**Name the consequence before you judge the kind.** A finding of a below-bar kind that names a consequence is kept. Dead code that leaves a new feature unwired is a wrong result. A missing test is kept when the finding names the wrong result that the untested path gives. Hardening differs from a latent defect: a latent defect names a failure for an input the code accepts, and the reachability rule below keeps it.

**The line reads the claim, never the label.** A `nitpick` that says the code raises, leaks or returns the wrong value is kept. A `suggestion` that only renames is withdrawn.

## What selection MUST NOT do

- **MUST NOT withdraw a finding by arguing it away.** Selection does not decide whether a claim is true. That is the panel's job, and a counter-argument written here is checked by nobody. If you doubt a finding's mechanism, route it to the panel, or to Needs human judgment when the panel has already run or the review runs none, as a local review does. Measured: two golden defects, one of them Critical, were withdrawn on one-line rebuttals ("it renders fine today", "`html_escape` covers it") that no verifier saw.
- **MUST NOT withdraw on reachability.** A defect in code this change adds or changes is the change's defect even when no caller reaches it today: the next caller inherits it, and the author is the person placed to fix it. Measured: three golden defects, one High, were withdrawn as latent because today's callers happened to work around them. State reachability in the finding's consequence for the reader, which is `impact` in a PR review. It informs, and it does not cut.
- **MUST NOT withdraw on severity alone.** A `minor` finding with a runtime consequence is kept. Severity orders the draft and sets `blocking`. It does not decide visibility.

## Reachability, for the reader

Judge it per finding at this step and state it in the finding's consequence. It tells the author how urgent the fix is. It never decides visibility.

- **live** — it fires on a path the code takes today.
- **armed** — it fires as soon as a named, expected change lands: a feature flag flipped, a deploy, a scheduled job enabled. The finding MUST name that change.
- **latent** — it needs a caller, condition or input that does not exist yet. The finding MUST say what would have to appear, and the search that showed it has not.

## Exceptions

- **Every blocking finding is kept.**
- **A doc finding is kept when the change adds or rewrites that doc.** There the doc is the deliverable, so its falsity is live the moment the change merges. Measured: one PR's doc defects were 3 of its 4 findings.
- **A finding of any kind is kept when it breaks a rule that is written down.** That means a rule in the repository's standards, its ADRs or its agent instructions, or in the overlay's grounding, and the finding SHOULD name it. Where it does not, add the rule's file before the report is written. MUST NOT withdraw the finding because the name is missing. A written rule is a decision the team already took, so breaking it is a defect even where nothing observable changes. Measured: a name that used a term the grounding had retired was withdrawn as `naming only`, and a human reviewer had asked for exactly that rename. Naming taste that no written rule states is still withdrawn.
- **A finding of a kind that the user asked the review to cover is kept.** A user who asks for a check of test coverage or documentation gets those findings in the default view.
- **A `question` that survived the judgment ladder is kept.** It asserts no consequence, so the line cannot read it.
- **A `note` the scope cap made from an `issue` is judged as that `issue`.** Its label was capped for where it sits, not for what it costs, and the PR skill's scope rule requires a real out-of-diff defect to reach the reader. The cap's own clause, naming the change that introduced the defect, is what marks one.
- **A `note` the judgment ladder produced is withdrawn like any other `note`** when it asserts no consequence. Listed with the withdrawn findings and counted in Coverage, it has not vanished in the sense judgment-resolution.md forbids.

**A withdrawn finding carries its reason to the withdrawn list**: which below-bar kind it is, in ten words or fewer. The reason MUST name one of these kinds and nothing else:

- `style` or `formatting`
- `naming only`
- `stale comment` or `stale doc`
- `missing docs`
- `test name; assertion unchanged`
- `test coverage; no wrong result named`
- `dead code; no behavior change` or `duplication; no behavior change`
- `typing only`
- `design preference`
- `hardening; no failing input named`
- `praise`
- `thought; no consequence` or `note; no consequence`

Every kind applies only where no written rule covers the item and the user did not ask for that kind. Where either one does, the exceptions above keep the finding.

A finding whose reason fits none of these is kept. A reason that argues the claim is false, or that says the defect does not fire today, MUST NOT stand in for one. Route the first per "MUST NOT withdraw a finding by arguing it away", and keep the second per "MUST NOT withdraw on reachability". Measured: a Jackson 2 import in a module standardized on Jackson 3 was withdrawn as `module convention; compiles today`, which is a reachability reason, and the author fixed it.

## Why the line sits here

The first version of this line was a severity × reachability matrix, derived from one run. Measured on 15 held-out benchmark pull requests over two runs, it withdrew 38% of findings and cut 3 to 5 golden defects per run, including a Critical and a High: about 0.1 recall (see `evals/EXPERIMENTS.md`, 2026-09-24). Every loss came from one of the three moves forbidden above. A narrower line that withdrew only style and no-consequence commentary cost 0.021 recall in the same pass, and its published view still beat its full view on F1. The consequence bar reads the claim in the same way, and it adds the other kinds that name no consequence.

Recall is what these review skills win on, and a deleted finding is gone. A withdrawn one is still listed, so the user rules on the line's misses: a PR review lists it with the command that restores it, and a local review lists it at the end of the report.

In a PR review, `loupe show --previous` returns only *published* findings, so a withdrawn finding is not carried into the next round's fixed/open accounting. It stays in its own run, restorable until that run publishes. If a later round finds it again, it is new there and judged by the same line.

**Record it in Coverage** as `K kept, W withdrawn`, followed by the reachability tally over the kept set — `L live, A armed, T latent`.
