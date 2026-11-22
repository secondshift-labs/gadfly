---
skills: [gadfly-review-local, gadfly-review-pr]
when: "the PR body, a commit message, or the diff names a PR, a pinned build, an ADR or a doc in another repo"
worked-by: orchestrator
---

# A cross-repo dependency → its diff, its pin, its merge time, and what it cites

The links in the PR body and the commit messages are recon, not decoration. Where one names a PR in **another repo** as something that must land first or alongside, fetch that PR's file list and diff into the brief. Measured: both real findings on one review turned on source in another repo's PR that the reviewer had to go and discover for itself.

**Probe for a local clone before the API.** When the PR is a client of another repo, look once for a local clone of that repo. Pass its path and its checked-out commit into the brief, so no lens reads a stale clone as current. Measured: three lenses each found the same sibling clone on their own.

**Resolve the pin's source, not only the pin.** Where the diff pins a prerelease build of the other repo (a `-dev` version, a sha), find the PR or branch that built it. Measured: a pinned `-dev` sha was the head of a different PR than the one the body named as the blocker, and that mismatch was the round's top non-blocking finding.

**Compare the dependency's merge time against the prose that describes it.** Read the dependency's merge timestamp and the authoring time of each sentence in this PR about it. A sentence written before the merge can be true when written and false at the head. In a local review, the prose is the commit messages, and each one's commit time stands in for its authoring time. Measured: a body was written at 19:36Z, the dependency merged at 22:01Z, and two sentences were false at the head under review.

**ADRs and docs the diff or body cite are part of this axis.** Fetch each one from the other repo into the brief. Measured: a cross-repo ADR named in a diff comment decided the panel vote, and the brief did not carry it.
