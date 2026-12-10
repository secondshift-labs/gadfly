# How it works

Every skill shares one method of five stages. Not every skill runs every stage.

| Stage | What it does | Runs in |
|---|---|---|
| Target | Finds the diff and the intent behind it, and loads the checklists for the languages in play. | every skill |
| Route | Flags risky areas, such as auth or payments, and gathers context that the diff cannot show. | local, PR |
| Review | Read-only reviewer agents. A local or PR review uses one reviewer, or a team with one lens each for a large or cross-cutting change or on request. A PR review also gets a team when routing selects a lens beyond Correctness. A repository review uses one reviewer per directory chunk. | every skill |
| Verify | Three blind verifiers on a different model vote on each checkable issue. | PR, repository |
| Report | Merges duplicates and says what went unchecked. The local and PR skills also withdraw comments with no runtime effect. | every skill |

## Lenses

A lens is one focus area. In a team review, Correctness always runs. Each other lens is a candidate when the change touches its area, and the review picks from the candidates up to the team size. That size is the count you ask for, or three to five lenses.

Routing selects some lenses from the changed paths alone: Security for an auth, permission, payment, secret or public-contract path, Architecture for a public-contract or deployment path, Tests for a test file, and Accessibility for a UI file. A pull request review runs each selected lens as its own reviewer, and its verification panel then refutes the false findings. A local review only reports the selected lenses, because it has no panel. The setting `routing.dispatchOn` changes which reviews run them, and an empty list turns it off.

| Lens | Candidate when |
|---|---|
| Correctness | always |
| Security | endpoints, queries, auth, or config change |
| Performance | data or hot paths change |
| Architecture | module boundaries or public structure change |
| API & DX | a public surface, component, or service changes |
| Tests | the change alters behavior that tests cover |
| Accessibility | the UI changes |

A flavor can add its own lenses, and replace a default one. See [Flavors](flavors.md).

## The verification panel

Three verifiers check every checkable issue on their own. A verifier does not know which reviewer found the issue, how sure that reviewer was, or how the other verifiers voted. Each verifier answers one question.

| Verifier | Question |
|---|---|
| A | Is it really there? Does the cited code say or do what the finding claims, at that line? |
| B | Are the APIs real? Do the named symbols, signatures, and contracts exist, or did a reviewer imagine them? |
| C | Is it actually a problem? If the code is as described, is the case handled or guarded somewhere else? |

The votes decide what happens to the issue.

| Vote | Result |
|---|---|
| 2–3 confirm | Kept and marked verified. On a 2–1 vote, the reason that verifier C gives can lower the severity or add a dissent to the finding. |
| 2–3 refute | Dropped, and counted in Coverage with the main reason. |
| Split, or can't tell | Goes to Needs human judgment with the panel's doubt noted, and loses any blocking severity. |

A claim about design or intent skips the vote and goes straight to Needs human judgment. A finding that the run already proved by execution, such as a failing test, also skips the vote and is kept with that evidence. A local review skips the panel, because you read its output yourself. `core/references/verification-panel.md` has the full rules.

## The report

A local review shows its report in the session. A PR review puts the findings in a loupe draft and the rest in the session. A repository review has no Withdrawn list.

| Section | What it holds |
|---|---|
| Findings | Real problems, each with a file, a line, and what goes wrong. Labels follow [Conventional Comments](https://conventionalcomments.org). |
| Needs human judgment | Questions about intent or a product rule. The review first tries to settle each one from the repository and its history. A PR review asks you the rest during the run. |
| Coverage | What the review did not check, and why. A gap is named, so it never reads as a pass. |
| Withdrawn | Comments that change nothing a user or caller would notice, such as style or naming. They are listed so you can bring one back. |
