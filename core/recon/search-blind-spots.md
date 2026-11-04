---
skills: [gadfly-review-local]
when: always
---

# Search blind spots

**Check what the reviewer's search tools can actually see.** Run `git check-ignore -v` over the diff paths; a `.gitignore` entry (a bare `lib/`) makes ripgrep-backed Grep silently skip tracked files under it. Name any git-grep-only paths in the brief rather than letting the reviewer discover the blind spot mid-run.
