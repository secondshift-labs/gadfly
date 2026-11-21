# Automated bench: the plan

Status: approved for the overnight run. Date: 2026-11-21.

## At a glance

- **Subject:** any engineer with Docker, mise and a Claude subscription can run the release regression check from a clean gadfly clone with one command, and every review agent runs in its own container. Today only one hand-prepared WSL machine can run the bench.
- **Pick:** the harness and the stored runs move to a new private repo, `secondshift-labs/gadfly-bench`, on top of the public CRB repo (`withmartian/code-review-benchmark`, MIT). gadfly pins it by commit and keeps the drivers, the ledger, `passes.txt` and the image. `bench/launch.py` starts each review and judge call in its own pinned container. The ledger and registry from `chore/repeatable-bench` land first.
- **Size:** stages A to C are about three to four working days of code with no quota, and the overnight run covers most of it. Stage D costs about 1% of weekly quota for the clean-machine run and about 10% for the parity run on the 10 small cases.
- **Open:** how much of the private harness is upstream CRB, and whether a headless run sees a plugin installed by command.
- **Asks of you:** nothing tonight. In the morning, the WSL report and the scrub list.

## Why

The bench gates every release, and only one machine can run it. `spec/automated-bench` lists what that machine holds by hand: the bench copy, two logged-in config folders, an interactively installed plugin, a second local repo for the baseline agent files, and bash 4. On 2026-11-20 a clean machine could not create the bench copy at all. So a method change by anyone else waits on that one machine for its pass.

Review agents also share the host today. On 2026-11-20 a review read its method from another worktree, because nothing kept it to its own checkout.

## Goals

- From a clean clone, the written setup is the whole setup: install Docker and mise, build the image, log in three config folders, run.
- Each review and judge call runs in its own container, which sees only its sandbox, the plugin checkout and one config folder.
- Two machines that run the same gadfly commit use the same image, the same `claude` version and the same bench data.
- Each ledger row names the image and the gadfly commit that produced it.
- The release gate, `bench/passes.txt`, the D5 = A rule, the 16 cases and the judge model stay as they are.
- The launcher's checks against metered billing stay as they are.

## Non-goals

- Unattended or hosted runs. A person logs in and starts each run.
- The SDD bake-off's tmux driver, second session and scoring image.
- Stages 3 and 4 of `chore/repeatable-bench` (planted cases, plain-Claude arm).
- Moving to CRB's own judge pipeline. The judge stays `crb_judge.py` with the pinned model, so scores stay comparable.

## Decisions made

- **2026-11-21, scope:** "automated" means any engineer, one command. Unattended runs are out.
- **2026-11-21, bench data:** the harness, manifests, baseline subject, baseline agent files and stored runs move after a scrub to a new private repo, `secondshift-labs/gadfly-bench`. gadfly pins it by commit in `bench/source.json`. The drivers, the ledger, `passes.txt` and the image stay in gadfly, beside the release gate. This keeps work material out of the shared package and out of the work fork's sync, and keeps the stored runs out of gadfly's history. It replaces the rule in `docs/designs/repeatable-bench-handoff.md` that the harness MUST NOT be pushed.
- **2026-11-21, approval:** this plan and `docs/designs/repeatable-bench.md` (stages 0 and 1) are approved for implementation.
- **2026-11-21, stage C:** built straight from this plan, with no EGM draft.
- **2026-11-21, WSL pushes:** the WSL session may push anything to a `wip/` branch on gadfly's `origin`, which is private. It may create `secondshift-labs/gadfly-bench` as a private repo and push to a `wip/` branch there.
- **2026-11-21, isolation:** each review agent runs in its own container.

## The plan

```mermaid
flowchart LR
    A["A. Ledger + registry<br/>repeatable-bench stages 0-1<br/>Mac code, WSL seed rows"] --> B["B. Harness to gadfly-bench<br/>WSL: diff vs CRB, scrub"]
    A --> C["C. Agent containers<br/>Mac"]
    B --> D["D. Measure<br/>clean machine, parity,<br/>cost, gate"]
    C --> D
    D --> E["E. Docs<br/>README setup = 4 steps"]
```

Each stage is its own set of commits with `mise run check` passing. A stage that fails its exit check stops the plan.

### A. Ledger and registry

Implement stages 0 and 1 of `docs/designs/repeatable-bench.md` (on `chore/repeatable-bench`) as drafted, with two changes:

- `config.py` stays. Each container still needs its arm's `settings.json` written whole, so the draft's note that Docker replaces `config.py` is wrong.
- The ledger row gains `image_id` and `gadfly_commit`, as `null` with a reason for host runs. This replaces the separate state file that `spec/automated-bench` proposes.

**Exit:** the draft's own verification plan. Code and offline tests are built on the Mac. The seed rows and the no-score-change check run on WSL, because they need the stored labels.

### B. Harness to gadfly-bench

This stage runs in a session on the WSL machine, because only that machine has the harness, the stored runs and the CRB clone.

0. Compare `~/.local/share/gadfly-bench/` with upstream `withmartian/code-review-benchmark`. Sort each file into upstream unchanged, upstream changed, or local only, and record the upstream commit that the CRB clone sits at.
1. Run the deny-strings check over the changed and local-only files, and list each file that names a work setting, with a keep, scrub or drop verdict.
2. CRB is MIT-licensed, so the 16 cases may be committed with its `LICENSE`. When most of the harness is upstream, `gadfly-bench` pins upstream CRB by commit and holds only the local changes. Otherwise it holds the scrubbed tree.
3. Create `secondshift-labs/gadfly-bench` (private). Its first commit comes from a `git archive` of the scrubbed tree, so no history with work material comes along. The baseline agent files go to `baseline-agents/`, which removes the second local repo.
4. Measure the stored runs and judge results. At 100 MB or less, commit them under `store/`. Above that, stop and decide (Git LFS or a release asset).
5. In gadfly, add `bench/source.json` (repo URL and commit) and a `bench:fetch` mise task that clones `gadfly-bench` at that commit into the bench workspace.
6. Point `run.sh` and the Python scripts at the fetched copy, with no `~/.local/share` default.

**Exit:** on WSL, `bench/run.sh --dry-run` passes against a fresh `bench:fetch`, and `pass_rule.py` on the three stored labels prints the seed F1 values exactly. The dry run spends about 1% of quota and waits for your go.

### C. Agent containers

The orchestrator (`run.sh`, the harness, the judge driver) stays on the host. Each agent runs in a container.

- `bench/image/Dockerfile`: base image pinned by digest, one exact `claude` version with the autoupdater off, Python 3.12, git, jq, and a non-root user with uid 1000. A review runs `core/scripts/route.py`, so the image needs Python. It needs no bash 4, because no orchestrator code runs in it.
- `bench/launch.py` gains a container mode, on by default when `BENCH_IMAGE` is set. It wraps each `claude -p` in `docker run --rm`, with these mounts at their host paths: the sandbox read-write, the plugin checkout read-only, and the one config folder for that call. Nothing else of the host is visible. Its credential checks keep running on the host before the container starts, and the settings check also reads the settings that the image holds.
- The container gets the variables that `launch.py` passes today and no others. The entrypoint adds the checkout to git's `safe.directory`, because the container user does not own it.
- Inside the container, the user settings scope is the role's config folder, which `config.py` writes whole, so it holds the plugin, the permissions and nothing else. Review runs keep that scope. The claude.ai connectors are off, so account differences cannot reach a review. Whether the reviewed repo's own project settings load stays as it is today.
- Each container runs with `--init` and a name made from the run. On a timeout, a signal, or any path where `launch.py` stops the process today (a credential refusal, a wrong model, a stream error), `launch.py` runs `docker kill` on that name, so a canceled call cannot keep spending quota after its client is gone.
- `run.sh` drops `declare -A` so that it runs on the bash 3.2 that macOS ships. Python comes from mise.
- Three mise tasks: `bench:image` builds and tags `gadfly-bench:<short sha>`; `bench:login <role>` runs `claude auth login --claudeai` in the image for one of the `baseline`, `candidate` or `judge` folders; `bench` sets `BENCH_IMAGE` and runs `bench/run.sh` with its arguments.
- The plugin is installed with `claude plugin marketplace add` and `claude plugin install` in the image, not the interactive `/plugin` step. This is unproven, and stage D step 1 tests it.

**Exit:** `mise run bench:image` builds. `mise run check` passes. A test drives `launch.py` in container mode with a stub `claude` in a test image and shows that the container sees only its three mounts. A second test times out a stub that sleeps and shows that its container is gone. No step logs in or spends quota.

### D. Measure

1. **Clean machine** (Mac, about 1% quota). Follow the written steps only. Pass: `DRY RUN PASSED`, with the plugin installed by command alone. Then make a throwaway commit that changes the skill's text, and confirm that the next dry run sees the change. A plugin that Claude Code copied to a cache at install time would pass the first check and review a stale commit on every run after it.
2. **Parity and drift** (about 10% quota). This is stage 2 of `chore/repeatable-bench`, run in containers: build `gadfly-baseline-d53295ef1d4d-<date>` on the 10 small cases and score it against the stored `gadfly-candidate-d53295ef1d4d` runs. The delta mixes the newer `claude` with Linux in place of the host, and the plan does not separate them. Every future run is in a container, so if the delta is more than one baseline SD, a new baseline series starts either way. The plan then continues: the new series is built on all 16 cases (about a third of a week's quota, with your go), and step 4 runs against it.
3. **Cost.** The ledger row from step 2 gives the wall time and the cost per run. Compare them with the stored host rows.
4. **Gate.** Record a pass from a container run, and confirm that `scripts/release_gate.py` accepts it unchanged.

Each step that spends quota waits for your go, after `bench/quota.py check`.

### E. Docs

`bench/README.md`'s setup becomes: install Docker and mise, `mise run bench:fetch` and `mise run bench:image`, `mise run bench:login` for each of the three roles, `mise run bench`. The hand-prepared machine section goes away. `AGENTS.md` lists `bench/source.json` and `bench/image/`.

## Open questions

1. **Egress:** do agent containers get the bake-off's denylist firewall? It costs two capabilities and an iptables script. It bounds an agent that can read its own login. The bench's goal is reproducibility and isolation from the host's files, so I lean no for v1. This is your call, because it is a security trade.
2. **Plugin by command:** does a headless `claude -p` see a plugin that only `claude plugin install` installed, and does it read the plugin live from the checkout or from a cached copy? If it does not see it, `bench:login` also has to drive one interactive `/plugin` step. If it reads a cached copy, each run has to reinstall the plugin. Stage D step 1 answers both.
3. **Accounts:** may one account serve all three folders? In the bake-off, two sessions that refresh one token pair invalidate each other, but each bench folder has its own login.

## Risks

- **The scrub misses something.** The deny-strings list catches known patterns only. `gadfly-bench` is private, it never syncs to the work fork, and you read the keep list before its `wip/` branch merges.
- **Parity fails.** A new baseline series costs about a third of a week's quota for all 16 cases, by the 2026-11-17 figures.
- **Only arm64 is proven.** The Mac is arm64. The WSL machine is likely amd64, which stage D can check with one dry run there.
- **Docker startup per call.** A container per review adds a few seconds to each call. A gate makes 48 review calls per arm, so this is minutes on a run of hours.
