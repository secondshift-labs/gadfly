# Automated bench: run the regression check in containers

Status: rough draft for review. Date: 2026-11-20.

## Why

The bench in `bench/` gates every release, and today only a machine that someone prepared by hand can run it. `bench/README.md` and `bench/run.sh` together show what that takes:

- A bench copy at `~/.local/share/gadfly-bench/bench/`. The README describes it as a local git repository that tracks the harness, the manifests, the schema and the docs. The materialized baseline subject, the CRB clone and the stored runs sit untracked under `evals/.workspace/`, with a dated tarball as their backup. The README names no remote for any of it.
- Two config folders, each logged in with `/login` in an interactive session, and a plugin install typed into the candidate's session.
- A second local repository in the home folder, which `bench/run.sh` reads the three baseline agent files from. The README does not list it.
- bash 4 or later. `bench/run.sh` uses `declare -A`, and macOS ships bash 3.2. The README does not list this either.

So a release waits on one prepared machine. A method change by anyone else cannot get its pass until that machine runs it.

The SDD bake-off is a separate experiment harness in an internal sandbox repository. It compares spec-driven development methods by running agent sessions, and it runs every session in a container built from one image. A new machine needs Docker Desktop, the Orca terminal app, a few command-line tools, the pinned `claude`, and two sign-ins. This spec describes that container setup, and it proposes which parts the gadfly bench should borrow.

## Evidence so far

- On 2026-11-20 a second machine tried to prepare a bench run from a clean clone of this repository. It had no bench copy, no config folders, no baseline agents repository, and only bash 3.2. Ten tests in `tests/bench_test.py` failed on `declare -A` until a newer bash was installed. The bench copy could not be created at all, because nothing in this repository says how to build it.
- Both lines in `bench/passes.txt` were recorded by one engineer.
- The bake-off's container setup is described below from its own files. Each statement was read from the file named beside it, and a second reader then checked the section against those files. Details that belong to the company that owns the sandbox repository are left out.

## How the SDD bake-off runs in containers

File names in this section are in the bake-off's `runner/` folder, not in this repository.

### One image

- `image/Dockerfile` starts from `node:24.22.2-bookworm-slim`, pinned by tag and not by digest.
- The pins are uneven. The toolchain downloads (Go, a linter, mise, the JDK, mkcert) take their version from a build `ARG` and are checked against a sha256 for each architecture. Claude Code and the other npm and Python tools are pinned to an exact version with no checksum. The apt packages are not pinned.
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
- The session starts with `--setting-sources project,local`, so that no user-level setting reaches it.
- A `--settings` JSON then turns off the claude.ai connectors of the signed-in account, and it denies the tools that ask the user a question.
- The session runs with `--dangerously-skip-permissions` by default. The firewall and the narrow mounts are what bound it.

### Login

- The login is a subscription login made inside the container. The runner opens an Orca terminal that already runs a loop of `claude auth login --claudeai`, and the operator follows the link and pastes the code. The runner polls `claude auth status --json` until it reports a login. Typing the command through `docker exec -it` is the fallback by hand.
- The credentials live in a config folder on the host for that run, bind-mounted read-write. No API key and no host keychain is used.
- A sign-in belongs to a config folder, not to a container. The containers of one run's two phases mount the same folder and share its sign-in.
- The run session and the second session have separate folders and separate sign-ins. The bake-off's notes say that two sessions that refresh one token pair invalidate each other. Nothing checks which account signs in.
- Only the second session's folder is made with mode 700. The run's own config folder is made with a plain `mkdir`, and `phase.sh` keeps the settings file that it merges there readable by everyone, because the container's user is not the host user.
- Each config folder is seeded with the onboarding and trust flags, so that no first-run prompt blocks a session. `new-run.sh` seeds the run's folder on the host with `jq`, and `image/sdd-seed-config` seeds the second session's folder in the container.

### Egress

`image/init-firewall.sh` applies one of three profiles with iptables and ipset, chosen by an environment variable. A rule that fails to apply stops the container. A self-test runs before the ready file appears.

| Profile | Kind | What can leave |
|---|---|---|
| `run` | denylist | tcp/443 to any public IPv4 address. Private ranges, the host, other containers, and the cloud metadata address are blocked, and so are plain HTTP and SSH. |
| `architect` | allowlist | Only `api.anthropic.com` and `platform.claude.com`. The second is the token endpoint that a login refreshes against. |
| `login` | allowlist | The same two hosts and `claude.ai`. |

- Every profile also lets DNS out to the container's resolvers, and the script notes that Docker Desktop's resolver is in a private range.
- An allowlist is resolved again every 300 seconds. The refresh adds new addresses and never removes one.
- The self-test of the `run` profile needs the model API and one public package proxy to answer. The container does not start where that proxy is unreachable.

### Inputs and outputs

- The runner builds each run's repository on the host from a pinned commit of a source checkout (`git archive <commit> -- <paths> | tar -x`), and then commits the task input on top.
- Plugins are installed on the host into the run's config folder with `claude plugin marketplace add <url>#v<pin>` and `claude plugin install <plugin> --scope project`. Both are plain commands, so no one types into a session. The host therefore needs the same pinned `claude` as the image.
- Results go to `results/<experiment>/<run>/` inside the repository: a state file, the transcripts, and usage, timing and cost files. Usage is summed from the transcripts, and cost is imputed from a price table.
- `record.sh` replaces every credential string that it knows with `[REDACTED]` in each result file, and it deletes the config folders afterward.

### Controls

- An `experiment.json` file, with a JSON schema, names the methods, the model and effort for each role, the caps, the kind of starting repository, and the judge panel. The starting commit is in a separate snapshot file.
- A phase can have a cap in minutes and a cap in tokens. The current experiment sets 600 minutes for each phase and no token cap.
- One run runs at a time, behind a lock folder.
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

1. **An image for the bench.** Add `bench/image/Dockerfile` and a build script that follow the bake-off's pattern: a pinned `claude`, Python 3.12 or later, bash 4 or later, git and jq, and a non-root user. The image removes the bash prerequisite from the host. To meet the second goal it SHOULD pin more tightly than the bake-off's image does: the base by digest, and each package by version.
2. **The bench copy becomes something a clone can fetch.** The harness, the manifests, and the baseline subject move into a repository, either this one or their own, pinned by commit. The CRB clone is fetched at a pinned commit. The stored baseline runs and judge results become a versioned archive with a checksum. The three baseline agent files are stored with the baseline subject, so that the second local repository is no longer needed.
3. **One container per arm.** Each arm's container gets four bind mounts: the gadfly checkout, read-only; that arm's config folder; the run store; and the bench workspace. `bench/run.sh` stays the entry point, and it runs inside the container. A wrapper on the host builds or finds the image, starts the containers, and waits. Today `BENCH_ARMS` accepts only `both` or `candidate`, and the baseline ID is fixed, so `run.sh` also needs a way to run the baseline arm alone under a new ID.
4. **Scripted setup of the config folders.** The login stays a subscription login, made once for each config folder. The plugin install becomes two `claude plugin` commands in place of the interactive `/plugin` step. This part is unproven: `bench/README.md` says the plugin MUST be installed interactively once so that a headless run recognizes it, and the bake-off's sessions are interactive. The first measurement below is its test.
5. **Egress.** A review container uses the denylist profile: HTTPS to public addresses, and no path to the host or the local network except DNS. The judge uses the allowlist profile. A judge call uses no tools, so it needs the model API and the token endpoint only.
6. **Records.** Each label's results folder gains a state file with the image id, the commit of the bench data, and the candidate commit. The line in `bench/passes.txt` keeps its format.

## Measurement plan

1. **Clean machine.** On a machine that has never run the bench, follow the written steps only. Pass: `bench/run.sh --dry-run` prints `DRY RUN PASSED` in the container, with the plugin installed by command alone.
2. **Parity.** Run the baseline arm in the container under a new subject ID, so that `--skip-complete` cannot reuse the stored runs. Judge those runs in one label with the stored baseline runs. Pass: the mean F1 of the container runs is within one baseline SD of the stored runs.
3. **Cost.** Compare the wall time and the weekly quota of one small case on the host and in the container.
4. **Gate.** Record a pass from a container run, and confirm that `scripts/release_gate.py` accepts it unchanged.

## Open questions

1. Where do the harness and the stored baseline runs live: in this repository, in their own repository, or as a release asset? The bake-off keeps run evidence in git, and its results folder is about 280 MB.
2. May the CRB cases and the stored reviews be published to wherever that is?
3. Does a review in a Linux container behave like a review on a macOS host closely enough to keep the stored baseline? If not, the baseline needs one new series, as the move to the subscription judge did.
4. Does `bench/launch.py` need a change in a container? Its settings check reads `/etc/claude-code` and each parent of the working folder.
5. Does a headless `claude -p` run recognize a plugin that only the `claude plugin` commands installed?
6. Can any step run unattended, such as a dry run on a self-hosted runner with a stored login?
7. Should one account serve both arms? In the bake-off a sign-in belongs to a config folder, and two sessions that refresh one token pair invalidate each other. The bench already has one folder for each arm.
8. Does the bench need per-run caps and a conditions fingerprint, or do `BENCH_QUOTA_STOP` and the candidate ID already cover them?

## Risks

- **A session can read its own login.** The bake-off states this limit plainly: a session that skips permission checks can read its credentials file, and HTTPS to public addresses is open. The bench's reviewers are read-only by contract, but the container does not enforce that.
- **Account connectors.** The bake-off turns off the claude.ai connectors of the signed-in account in its session settings. `bench/launch.py` passes `--strict-mcp-config` for a judge call only, so a review run has no such guard. Connectors differ from account to account, which also threatens parity. Whether a headless review loads them was not tested.
- **The firewall works on addresses.** An allowlist is resolved from host names on a timer, and the refresh never removes an address. An address that a host no longer uses stays allowed.
- **The image can drift.** A base image pinned by tag can change under the tag, and unpinned apt packages change with every build. A digest pin and a recorded image id for each pass limit this.
- **Parity may fail.** If container runs score differently, every stored baseline run has to be redone, which costs about a third of a week's quota by the 2026-11-17 figures.
- **Only arm64 is proven.** The bake-off's notes say that only linux/arm64 was tested.
