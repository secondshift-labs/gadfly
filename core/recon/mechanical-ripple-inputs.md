---
skills: [gadfly-review-local, gadfly-review-pr]
when: always
worked-by: reviewer
---

# Mechanical ripple inputs

Capture the mechanical ripple inputs the diff's shape calls for, into the brief: when a diff adds call sites to existing multi-parameter methods, each callee's positional signature; when it adds public methods to a class that is doubled in tests, the double's mock configuration (e.g. PHPUnit `setMethods()`) as a named ripple site; when it touches DB-backed logic, the tables and columns involved (from schema/fixture imports). Each of these has decided a real blocking finding that the diff alone could not.
