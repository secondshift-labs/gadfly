---
skills: [gadfly-review-pr]
when: "the repo deploys on merge, so landing the change is the release"
worked-by: reviewer
---

# Merge-time CI ordering, where merging IS the deploy

The deploy-tree axis covers runtime; this one covers repos where landing the change *is* the release. Read the pipeline that dispatches the changed paths — the router and the jobs downstream of it. Measured: a run's only blocking finding came entirely from a Jenkins router plus two downstream Jenkinsfiles (parallel dispatch, an unattended branch-gated sync, and a five-minute `input` that expires to `NOT_BUILT`), none of which the brief would otherwise have supplied.
