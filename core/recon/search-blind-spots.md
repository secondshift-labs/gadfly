---
skills: [gadfly-review-local, gadfly-review-pr]
when: always
---

# Search blind spots

**Check what the reviewer's search tools can actually see.** Run `git check-ignore -v --no-index` over the diff paths, in a checkout of the reviewed content: the PR head in a PR review. Without `--no-index` it skips tracked files, which are the case here. A `.gitignore` entry (a bare `lib/`) makes ripgrep-backed Grep silently skip tracked files under it. Name any git-grep-only paths in the brief rather than letting the reviewer discover the blind spot mid-run.
