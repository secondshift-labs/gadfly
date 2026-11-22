# How it works

Every skill shares one method of five stages. Not every skill runs every stage.

```mermaid
flowchart LR
    T[Target<br/>read the change] --> R[Route<br/>size it up]
    R --> V[Review<br/>find problems]
    V --> P[Verify<br/>try to refute]
    P --> H[Report<br/>hand it back]
```

| Stage | What it does | Runs in |
|---|---|---|
| Target | Finds the diff and the intent behind it, and loads the checklists for the languages in play. | every skill |
| Route | Flags risky areas, such as auth or payments, and gathers context that the diff cannot show. | local, PR |
| Review | Reviewer agents with no edit tools. A local or PR review uses one reviewer, or a team with one lens each for a large or cross-cutting change or on request. A repository review uses one reviewer per directory chunk. | every skill |
| Verify | Three blind verifiers on a different model vote on each checkable issue. | PR, repository |
| Report | Merges duplicates and says what went unchecked. The local and PR skills also withdraw comments that name no runtime consequence, such as a style nit or a bare request for tests. | every skill |

## Lenses

A lens is one focus area. In a team review, Correctness always runs. Each other lens is a candidate when the change touches its area, and the review picks from the candidates up to the team size. That size is the count you ask for, or three to five lenses.

| Lens | Candidate when |
|---|---|
| Correctness | always |
| Security | endpoints, queries, auth, or config change |
| Performance | data or hot paths change |
| Architecture | module boundaries or public structure change |
| API & DX | a public surface, component, or service changes |
| Tests | the change alters behavior that tests cover |
| Accessibility | the UI changes |

An overlay can add its own lenses. See [Overlays](overlays.md).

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
