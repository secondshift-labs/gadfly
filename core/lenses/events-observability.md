---
name: Events & observability
when: the diff adds or changes a service method, a scheduled job, a call to an external system, or a log, metric or event
required: false
model-tier: default
---

**Events & observability** — whether someone can tell afterward what the code did and why. Where the codebase publishes domain events, every mutation SHOULD publish its event the way sibling services do, and a read MUST NOT publish one. An early return, a skip or a swallowed failure SHOULD leave a log at a level that says why. Look at a service or job with no logging at all, a metric whose meaning the change shifts (for example a counter that now counts no-op writes), and request or tenant context that reaches logs by hand-threaded parameters instead of the framework's context mechanism.
