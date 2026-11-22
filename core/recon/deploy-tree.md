---
skills: [gadfly-review-local, gadfly-review-pr]
when: "the diff alters how a service is scheduled, timed out, retried or resourced, rather than how it handles a request"
worked-by: reviewer
---

# Runtime or lifecycle behavior → the deploy tree, edge included

When the diff alters how a service is scheduled, timed out, retried or resourced rather than how it handles a request, the deciding values sit in the per-environment deploy tree — scheduler definition, properties file, container wrapper — not beside the code. Locate that tree, pass the paths into the brief, and record the outcome in Coverage as `deploy tree: <path>` or `deploy tree: not found`.

**The edge counts as deploy config.** One run found the pod's `nginx.conf` and stopped there; both lenses then reasoned about wire size and one shipped a wrong 564 KB total plus a redundant-gzip remedy, because the entrypoint-level compress middleware sat two files away in the ingress config. Ingress, edge proxy and their overlays are part of this axis, not a separate one.
