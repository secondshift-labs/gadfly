---
skills: [gadfly-review-local, gadfly-review-pr]
when: always
worked-by: reviewer
---

# Out-of-repo contracts

Name the out-of-repo consumers and producers of any contract the diff changes, as evidenced in-repo (client code, schema/IDL files, env vars, deploy config, emitted metric/telemetry/event key names — a renamed event key feeding an out-of-repo dashboard is a breaking contract change even when the producer is the only in-repo reference). Record what cannot be identified as unknown rather than guessing, and put the unverifiable side of each contract in the brief. A frequency or severity claim crossing that boundary carries a scope caveat, which MUST NOT change the finding's confidence tag or severity — a confirmed mechanism with unknown reach is a labeled finding with a caveat, never a demotion. In-repo human docs count as consumers too: a README or docs table that mirrors a command's help output goes stale when the command changes. Measured: a new command shipped with the README's command table unchanged.

Search for consumers in the repo that owns them, with `git grep`. `grep -r` and ripgrep, which backs the Grep tool, do not descend into a symlinked directory below the search root, and macOS `grep -R` does not either. A search over `~/.claude*/skills` therefore misses every skill linked in from a repo — measured twice in one session as "no consumers". Where a link tree is the only place to search, use `rg -L`.

When a finding turns on malformed input to an out-of-repo producer, read the producer's validator, not only its writer. Measured: a brief asked whether a value with a space could arrive, and the reviewer filed a suggestion that the producer's validator refutes.
