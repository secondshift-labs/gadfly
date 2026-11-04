---
name: Security
when: endpoints, queries, auth or config change
required: false
model-tier: default
path-patterns:
  - '(^|/)(auth|authn|authz|oauth|sessions?|permissions?|secrets?|crypto)(/|[.-]|$)'
risk-signals: [auth, authorization, payments, secrets, public-contract]
---

**Security** — injection, auth/authz on new routes, secrets, user input reaching dangerous sinks. Add when endpoints, queries, auth or config change.
