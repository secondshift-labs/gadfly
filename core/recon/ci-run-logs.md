---
skills: [gadfly-review-pr]
when: "the diff changes a CI job that already ran on this PR, the body explains a red check, or a green router check dispatches downstream jobs"
worked-by: orchestrator
---

# CI that ran on the PR head → read the run logs

Fire when the diff changes a CI job that has already run on this PR, when the body explains a red check, or when a green router check dispatches downstream jobs. Find the head's runs (`gh run list --commit <head-sha>`) and read the failing or relevant step logs (`gh run view <run-id> --log-failed`). Pass the excerpts into the brief as evidence, and test each body claim about a check against them.

- **A changed job's own run.** Measured: the head run log supplied a review's two strongest findings, a heredoc refusal and checks left `in_progress`. The diff alone showed neither.
- **A body that explains a red check.** Measured: a body blamed a brew failure on main. The failing step showed the PR's own new `jq` dependency in a different Dockerfile, and main was green.
- **A green router.** A router check can pass while a downstream job ends `NOT_BUILT`. Read the router log's dispatch-results line and the downstream build invocation (the Jenkins MCP where it is available). Measured: those two reads settled every compile-level claim on a pure-deletion PR that the reviewer had capped at `likely`.
