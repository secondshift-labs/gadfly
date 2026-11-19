---
applies-to:
  - "*.tf"
  - "*.tfvars"
  - "*.hcl"
  - "Helm charts"
  - "kustomize overlays"
  - "Kubernetes manifests"
---

# Terraform & Infrastructure Review Checklist

Stack-specific review criteria for infrastructure-as-code. The reviewer agent loads this when `.tf`, `.tfvars`, `.hcl`, or Kubernetes manifests (Helm charts, kustomize overlays, bare YAML) are in the diff.

Kubernetes and Helm items ride here rather than in a file of their own: the reviews that hit them are the same reviews that touch Terraform, and one file the reviewer actually loads beats two it might. Split when the k8s half outgrows the Terraform half, not before.

## Stack identification

- `versions.tf` / `required_providers` → provider versions and the Terraform core constraint
- `.terraform.lock.hcl` → whether provider versions are locked at all, and whether the lock is committed
- `backend` block → where state lives, and whether it is locked (DynamoDB table, GCS, Terraform Cloud)
- `Chart.yaml` / `kustomization.yaml` → Helm chart or kustomize overlay, and the upstream chart version if it wraps one

## Destructive change

- **Identity derived from a mutable name** — an immutable field (a `ForceNew` attribute, a k8s object `metadata.name`, a bucket or database name) interpolated from a string a user can change. See the footgun of the same name; the check here is the diff-local one: for every resource in the diff that holds data, list which of its immutable fields reach a variable, a workspace name, or an owner.
- **Missing `prevent_destroy` on stateful resources** — databases, volumes, buckets and their backups. A `lifecycle { prevent_destroy = true }` block turns a silent replacement into a failed plan, which is the outcome you want.
- **`reclaimPolicy: Delete` on a StorageClass, or `persistentVolumeReclaimPolicy: Delete` on a PV, backing user data** — the default on most storage classes, and neither field lives on the PVC. Deleting the claim then deletes the volume, and nothing about the delete says so.
- **A rename read as a rename** — Terraform has no rename: changing a resource's address destroys and recreates unless a `moved` block (or a state mv) carries it. Check that every renamed address in the diff has one.
- **Count/for_each index churn** — switching a `count` list's order, or `count` → `for_each`, re-keys every instance and replaces resources whose config did not change.

## Version and state

- **`required_providers` unpinned, or pinned with no lock file committed** — a floating provider version makes an apply depend on when it ran. Both halves matter: the constraint bounds it, the committed `.terraform.lock.hcl` reproduces it.
- **Provider aliasing and implicit default region** — a resource with no explicit `provider =` lands in whatever the default provider block says, which is not always the region the surrounding module means.
- **State-touching operations in the diff** — `terraform import` blocks, `moved` blocks, and removed resources all rewrite state; check that the intended before/after is stated somewhere a reviewer can read.
- **Modules sourced from a mutable ref** — a `source` pointing at a branch or a tag that can move, rather than a commit or a version constraint.

## Secrets

- **Secrets in `.tfvars`, in plan output, or in state** — a value marked `sensitive = true` still lands in state in plaintext, and a plan artifact stored in CI is readable by anyone with the build. Check where the value comes from and where the plan goes.
- **Secret material in a k8s manifest** — a literal in a `Secret`, a base64 blob that decodes to a real credential, or an env var sourced from one and then echoed in an init container.

## Kubernetes workloads

- **Requests far below limits** — a container that requests a fraction of what it limits gets scheduled onto a node that cannot actually satisfy it, and the failure arrives as an eviction under load rather than as a scheduling error.
- **No limits at all** — one workload can then take the node.
- **Missing probes, or a readiness probe that only checks the port** — a process that is up but not serving still receives traffic.
- **Disruption settings** — a `PodDisruptionBudget` absent on a workload that cannot lose all replicas, or a `karpenter.sh/do-not-disrupt` annotation on a workload that could safely move.
- **Namespace and RBAC scope** — a `ClusterRole` where a `Role` would do, and a service account bound wider than the workload's reach.

## Ingress and edge

- **A Traefik `match` rule with a newline in it** — in a `>-` folded scalar, a line indented deeper than the first keeps its newline. Traefik's rule parser rejects the string and silently drops the router, so a router that blocks a path fails open. Measured on routers that predated the diff, so check every `match` in the file, not only the changed ones: `yq '.. | select(tag == "!!map" and has("match")) | .match | select(test("\n"))' <file>` MUST print nothing.
- **An app behind a TLS-terminating proxy that does not trust it** — when an NLB or Traefik ends TLS, the app server sees plain HTTP. Unless it trusts the proxy's forwarded headers (uvicorn `FORWARDED_ALLOW_IPS` / `forwarded_allow_ips`), redirects the app generates point at `http`, and a trailing-slash `307` downgrades API-key clients to plaintext. Check the app's server config in the sibling repo at its pinned version, not only the edge config in the diff.
