---
skills: [gadfly-review-local, gadfly-review-pr]
when: "the diff changes bundler, service-worker or build config"
---

# Bundler, service-worker or build-config changes → build at base and at head, and diff the output

Reasoning about the config is not enough. Build both revisions and diff what they emit: the chunk list, the precache manifest, the inlined CSS. Measured: a run's top finding, lazy CSS dropped from a Workbox precache, came only from that diff, after two earlier rounds had reasoned about the same config without building and missed it.
