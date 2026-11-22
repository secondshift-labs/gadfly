---
skills: [gadfly-review-local, gadfly-review-pr]
when: "a toolchain probe reports a tool absent, or the diff changes build or lint tooling"
worked-by: orchestrator
---

# A toolchain the probe calls absent → the repo's own pin and installer

`which <tool>` coming back empty is not evidence the toolchain is unavailable. Before recording it as a gap, read the changed sub-tree's version pin (`.tool-versions`, `versions.tf`, `mise.toml`, the manifest's `engines`) and try the repo's own installer. Measured: `which terraform` was empty, three claims were capped at `likely` and a gap recorded — while the stack pinned terraform 1.5.0 matching its own `required_version`, `mise install` took seconds, and `fmt -check` and `validate` then both passed.

**Probe once, in the orchestrator, and pass the working invocation into every prompt.** Measured: all seven agents on one run independently rediscovered the same stale `GOROOT` — a 1.25.8 root against a 1.26.5 tool — which fails every build until overridden.

**Where the diff changes build or lint tooling, run the changed tasks once in the orchestrator.** The probe proves only that the toolchain works. Run the tasks the diff changes (a baseline task, a scoped check) and one resolved-dependency dump (`gradle dependencies`, `npm ls`), and pass the output to every lens. Measured: both decisive facts on one lint-tooling PR came only from such runs — a variant baseline shadowed the hand-written file, and the check was red in the covered modules. On another, three lenses inferred versions from POMs, and one dependency dump settled the open BOM-override question.

**A 401 from a registry is a credential gap, not a broken build.** Check the credential env vars the repo documents (README, `gradle.properties`, the setup runbook) and retry before recording that nothing compiles. Measured: a Gradle probe died on an Artifactory 401 for one dependency.

**A probe that writes MUST run in a scratch tree, not the review checkout.** `terraform init` adds platform hashes to a tracked `.terraform.lock.hcl`. Run it in a scratch copy under the session scratchpad. If a probe did touch the review checkout, restore every tracked file it changed.
