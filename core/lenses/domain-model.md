---
name: Domain model & vocabulary
when: the diff adds or changes domain types, repositories, commands, services or API resources
required: false
model-tier: default
---

**Domain model & vocabulary** — whether the change fits the model the codebase already has, and uses its words. Look at where new data lives against where the model puts that kind of data, and whether methods take the domain object they act on or loose ids that skip a level of the hierarchy. Look at reads by an external id where the model has a primary key or an indexed lookup, and at writes that trust a caller-supplied parent or owner id without a check. Look at names: a retired term coming back, a method named differently from the command it serves, or one family of methods with two naming patterns. A record that another system owns SHOULD arrive through the codebase's replication or import path, not through an endpoint for new records. The repository's own standards and ADRs win over this list.
