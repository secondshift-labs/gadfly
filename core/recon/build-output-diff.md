---
skills: [gadfly-review-local, gadfly-review-pr]
when: "the diff changes bundler, service-worker or build config"
worked-by: orchestrator
---

# Bundler, service-worker or build-config changes → build at base and at head, and diff the output

Reasoning about the config is not enough. Build both revisions and diff what they emit. In a local review, the head side is the content under review, so a pre-commit review builds the working tree, staged and unstaged changes included. Build each side in a scratch copy. Compare the chunk lists, the precache manifests, and the inlined CSS. Measured: a run's top finding, lazy CSS dropped from a Workbox precache, came only from that diff, after two earlier rounds had reasoned about the same config without building and missed it.
