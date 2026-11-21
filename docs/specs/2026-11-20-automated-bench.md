# Automated bench: run the regression check in containers

Status: rough draft for review. Date: 2026-11-20.

## Why

The bench in `bench/` gates every release, and today only a machine that someone prepared by hand can run it. `bench/README.md` lists what that takes:

- A bench copy at `~/.local/share/gadfly-bench/bench/`. It is a local git repository that holds the harness, the manifests, the materialized baseline subject, the CRB clone, and the stored baseline runs. The README names no remote for it.
- Two config folders, each logged in with `/login` in an interactive session, and a plugin install typed into the candidate's session.
- A second local repository at `~/.dotclaude`, which `bench/run.sh` reads the baseline agent files from.
- bash 4 or later. `bench/run.sh` uses `declare -A`, and macOS ships bash 3.2.

So a release waits on one prepared machine. A method change by anyone else cannot get its pass until that machine runs it.

The SDD bake-off is a separate experiment harness in an internal sandbox repository. It compares spec-driven development methods by running agent sessions, and it runs every session in a container built from one pinned image. A new machine needs Docker, a few command-line tools, the pinned `claude`, and two logins. This spec describes that container setup, and it proposes which parts the gadfly bench should borrow.

## Evidence so far

- On 2026-11-20 a second machine tried to prepare a bench run from a clean clone of this repository. It had no bench copy, no config folders, no `~/.dotclaude`, and only bash 3.2. Ten tests in `tests/bench_test.py` failed on `declare -A` until a newer bash was installed. The bench copy could not be created at all, because nothing in this repository says how to build it.
- Both lines in `bench/passes.txt` were recorded by one engineer.
- The bake-off's container setup is described below from its own files. Each statement was read from the file named beside it. Details that belong to the company that owns the sandbox repository are left out.

## How the SDD bake-off runs in containers

File names in this section are in the bake-off's `runner/` folder, not in this repository.

### One pinned image

- `image/Dockerfile` starts from `node:24.22.2-bookworm-slim`, pinned by tag and not by digest.
- Every tool version is a build `ARG` with a default, and each downloaded tool is checked against a sha256 per architecture.
- Claude Code is installed at one exact version (`@anthropic-ai/claude-code@2.1.322`), with `DISABLE_AUTOUPDATER=1` and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` set in the image.
- The image deletes the base image's `node` user and adds `runner` with uid and gid 1000. The entrypoint runs as root, and every session runs as `runner`.
- `image/build.sh` runs a plain `docker build`. It tags the image `<name>:<short commit>` and `<name>:latest`, and it warns when the folder has uncommitted changes. A run records the image id in its `state.json`.

### Long-lived containers, entered with `docker exec`

- A phase starts one container and leaves it running. `image/sdd-entrypoint.sh` raises the firewall, touches a ready file, and then runs `exec sleep infinity`. The runner polls for the ready file before it does anything else.
- `phase.sh` starts the container with this shape:

  ```sh
  docker run -d --name <run>-<phase> \
    --cap-add NET_ADMIN --cap-add NET_RAW \
    -v <repo>:<repo> -v <config>:<config> -w <repo> \
    -e CLAUDE_CONFIG_DIR=<config> -e ANTHROPIC_MODEL=<model> \
    -e CLAUDE_CODE_EFFORT_LEVEL=<effort> -e <SECRET_NAME> \
    <image>
  ```

- The two capabilities exist only so that the entrypoint can set firewall rules.
- The run repository and the config folder are bind mounts at the same absolute path that they have on the host. Nothing else of the host is visible.
- A secret enters as `-e NAME` with no value, so the value comes from the runner's environment and never appears in an argument list.
- No container gets a CPU or memory limit.
- Short helper steps run as `docker run --rm --network none --pull never`.

### The session

- The bake-off needs a conversation of many turns between two sessions, so it starts an interactive Claude Code session in tmux inside the container. A helper named `image/sdd-pane` starts the pane, reads it, waits for it to go still, and types into it.
- The session starts with `--setting-sources project,local` and a `--settings` JSON, so that no user-level setting from the host reaches it.
- It runs with `--dangerously-skip-permissions` by default. The firewall and the narrow mounts are what bound it.

### Login

- The login is a subscription login made inside the container: `claude auth login --claudeai`, typed by the operator in a terminal that the runner opens with `docker exec -it --user runner`. The runner then polls `claude auth status --json` until it reports a login.
- The credentials live in a host folder for that run, mode 700, bind-mounted read-write. No API key and no host keychain is used.
- `image/sdd-seed-config` writes the onboarding and trust flags into the config folder first, so that no first-run prompt blocks the session.
- Each container gets its own login. The bake-off's notes say that two containers that refresh one token pair invalidate each other.

### Egress

`image/init-firewall.sh` applies one of three profiles with iptables and ipset, chosen by an environment variable. A rule that fails to apply stops the container. A self-test runs before the ready file appears.

| Profile | Kind | What can leave |
|---|---|---|
| `run` | denylist | tcp/443 to any public IPv4 address. Private ranges, the host, other containers, and the cloud metadata address are blocked, and so are plain HTTP and SSH. |
| `architect` | allowlist | Only the model API hosts. The list is resolved again every 300 seconds. |
| `login` | allowlist | The model API hosts and `claude.ai`. |

### Inputs and outputs

- The runner builds each run's repository on the host from a pinned commit of a source checkout (`git archive <commit> -- <paths> | tar -x`), and then commits the task input on top.
- Plugins are installed on the host into the run's config folder with `claude plugin marketplace add <url>#v<pin>` and `claude plugin install <plugin> --scope project`. Both are plain commands, so no one types into a session. The host therefore needs the same pinned `claude` as the image.
- Results go to `results/<experiment>/<run>/` inside the repository: a state file, the transcripts, and usage, timing and cost files. Usage is summed from the transcripts, and cost is imputed from a price table.
- `record.sh` replaces every credential string that it knows with `[REDACTED]` in each result file, and it deletes the config folders afterward.

### Controls

- An `experiment.json` file, with a JSON schema, names the methods, the model and effort for each role, the caps, the starting commit, and the judge panel.
- A run has a cap in minutes and in tokens for each phase. One run runs at a time, behind a lock folder.
- A run resumes when the operator repeats the same command: the state file says which steps are done.
- `conditions.sh` stores a fingerprint of what shapes a run: the harness commit, the models, the caps, a sha256 of each input, the session settings, and the egress rule. `compare-conditions.sh` prints what differs from an earlier run.

## Goals

- An engineer with Docker and a Claude subscription can run the regression check from a clean clone. The written steps are the whole setup.
- Two machines that run the same commit use the same image, the same `claude` version, and the same bench data.
- A recorded pass names the image and the bench data that produced it.
- The launcher's checks against metered billing stay as they are.

## Non-goals

- A change to the D5 = A pass rule, to the 16 cases, or to the judge model.
- A change to what the release gate reads. `bench/passes.txt` stays the record.
- Hosted CI. A subscription login needs a person, so an unattended run is an open question and not a goal.
- The bake-off's tmux driver, its second session, and its scoring image. The bench runs headless reviews through `bench/launch.py`, so it needs none of them.

## Design

Every item here is a proposal.

1. **An image for the bench.** Add `bench/image/Dockerfile` and a build script that follow the bake-off's pattern: a pinned base, a pinned `claude`, Python 3.12 or later, bash 4 or later, git and jq, and a non-root user. The image removes the bash prerequisite from the host.
2. **The bench copy becomes something a clone can fetch.** The harness, the manifests, and the baseline subject move into a repository, either this one or their own, pinned by commit. The CRB clone is fetched at a pinned commit. The stored baseline runs and judge results become a versioned archive with a checksum. The three baseline agent files are stored with the baseline subject, so that `~/.dotclaude` is no longer needed.
3. **One container per arm.** Each arm's container gets four bind mounts: the gadfly checkout, read-only; that arm's config folder; the run store; and the bench workspace. `bench/run.sh` stays the entry point, and it runs inside the container. A wrapper on the host builds or finds the image, starts the containers, and waits.
4. **Scripted setup of the config folders.** The login stays a subscription login, typed once for each config folder through `docker exec -it`. The plugin install becomes two `claude plugin` commands in place of the interactive `/plugin` step, as the bake-off installs its plugins.
5. **Egress.** A review container uses the denylist profile: HTTPS to public addresses, and no path to the host or the local network. The judge uses the allowlist profile, because a judge call uses no tools and needs only the model API.
6. **Records.** Each label's results folder gains a state file with the image id, the commit of the bench data, and the candidate commit. The line in `bench/passes.txt` keeps its format.

## Measurement plan

1. **Clean machine.** On a machine that has never run the bench, follow the written steps only. Pass: `bench/run.sh --dry-run` prints `DRY RUN PASSED` in the container.
2. **Parity.** Run the baseline arm in the container and judge it in one label with the stored baseline runs. Pass: the mean F1 of the container runs is within one baseline SD of the stored runs.
3. **Cost.** Compare the wall time and the weekly quota of one small case on the host and in the container.
4. **Gate.** Record a pass from a container run, and confirm that `scripts/release_gate.py` accepts it unchanged.

## Open questions

1. Where do the harness and the stored baseline runs live: in this repository, in their own repository, or as a release asset? The bake-off keeps run evidence in git, and its results folder is about 280 MB.
2. May the CRB cases and the stored reviews be published to wherever that is?
3. Does a review in a Linux container behave like a review on a macOS host closely enough to keep the stored baseline? If not, the baseline needs one new series, as the move to the subscription judge did.
4. Does `bench/launch.py` need a change in a container? Its settings check reads `/etc/claude-code` and each parent of the working folder.
5. Can any step run unattended, such as a dry run on a self-hosted runner with a stored login?
6. Should one account serve both arms? The bake-off logs in once for each container because of the token refresh.
7. Does the bench need per-run caps and a conditions fingerprint, or do `BENCH_QUOTA_STOP` and the candidate ID already cover them?

## Risks

- **A session can read its own login.** The bake-off states this limit plainly: a session that skips permission checks can read its credentials file, and HTTPS to public addresses is open. The bench's reviewers are read-only by contract, but the container does not enforce that.
- **The firewall works on addresses.** An allowlist is resolved from host names on a timer, so a host that changes address between two resolutions is briefly wrong.
- **The image can drift.** A base image pinned by tag can change under the tag. A digest pin, or a recorded image id for each pass, limits this.
- **Parity may fail.** If container runs score differently, every stored baseline run has to be redone, which costs about a third of a week's quota by the 2026-11-17 figures.
- **Only arm64 is proven.** The bake-off's notes say that only linux/arm64 was tested.
