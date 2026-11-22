---
skills: [gadfly-review-local, gadfly-review-pr]
when: always
worked-by: reviewer
---

# Search blind spots

**Check what the reviewer's search tools can actually see.** Run `git ls-files --cached --ignored --exclude-standard`, in a checkout of the reviewed content: the PR head in a PR review. It lists the tracked files that an ignore rule matches, which are the case here. Compare that list with the diff paths. A `.gitignore` entry (a bare `lib/`) makes ripgrep-backed Grep silently skip tracked files under it. Name any git-grep-only paths in the brief rather than letting the reviewer discover the blind spot mid-run.
