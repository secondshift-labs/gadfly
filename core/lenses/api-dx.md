---
name: API & DX / semantics
when: any public surface, component or service
required: false
model-tier: default
---

**API & DX / semantics** — the public contract. For components: prop/event/slot design, naming, backward compatibility. For services: request/response shape, **idempotency**, **caller identity & observability hooks**, **fairness** (distributed across callers, not starved), and request bounds. These are what the lens *looks at*, not a licence to report each — route findings per the reviewer contract. Add for any public surface, component or service.
