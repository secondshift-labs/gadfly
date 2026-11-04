---
name: Tests & coverage
when: the diff changes behavior that tests cover
required: false
model-tier: default
path-patterns:
  - '(^|/)(__tests__|tests?|specs?)/'
  - '\.(test|spec)\.[^/]+$'
  - '(^|/)(vitest|jest|playwright|pytest)\.config\.'
  - '(^|/)conftest\.py$'
---

**Tests & coverage** — missing tests for changed behavior, brittle or tautological tests, regressions that could slip.
