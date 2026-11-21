#!/usr/bin/env python3
"""Run one headless Claude Code review for the bench harness.

The bench harness launches each review as
`$BENCH_LAUNCHER run --harness claude --model anthropic/<id> --cwd <dir> --prompt <text> --schema <file> --timeout <t> --json`
and reads one JSON envelope from stdout. `bench/run.sh` sets `BENCH_LAUNCHER` to this file,
which answers that call with `claude -p`.

The metered-credential variables are removed, so a review runs only on the logged-in Claude Code
account. The launcher refuses to start when a settings file the run could load sets `apiKeyHelper`
or a metered variable in `env`, which the scrub cannot reach. Each run leaves a record and its event stream
in the run store (`GADFLY_BENCH_RUNS`, default `~/.local/state/gadfly-bench/runs`), which
`bench/skill_call.py` reads to check that the skill loaded.

`launch.py ask --model anthropic/<id> --prompt-file <file> [--system-prompt <text>] [--timeout <t>] --json`
answers one prompt with no tools, no skills, no MCP servers and no settings files, from an empty
working folder, and prints `{"result": <reply text>}`. The bench judge calls it, so a judge call
gets the same credential checks as a review. It fails when any model other than the one asked
for answers, so a fallback model can never score a run. A plugin that the environment injects
still loads, and each run record lists the plugins that its init event names.

With `BENCH_IMAGE` set, each call runs in its own container of that image, through
`docker run --rm --init`. The container sees only the working folder (read-write), the arm's
plugin folder from `BENCH_PLUGIN_ROOT` (read-only), and the config folder (read-write), each at
its host path, and the arm's gadfly from `BENCH_GADFLY_BIN` (read-only) at `/usr/local/bin/gadfly`. It gets
`CLAUDE_CONFIG_DIR` and no other host variable. The credential checks run on the host before the
container starts, and the settings check also reads the managed settings that the image holds.
Every path that stops the review also runs `docker kill` on the container, so a canceled
call cannot keep spending quota.
"""
import io
import json
import os
import re
import signal
import subprocess
import sys
import tarfile
import tempfile
import threading
import time
import uuid
from pathlib import Path

# The variables that route Claude Code to metered billing or another provider.
# The env scrub also drops every ANTHROPIC_ and CLAUDE_CODE_USE_ name. A settings file is
# checked against this list only, because it may set a harmless name such as ANTHROPIC_MODEL.
METERED = {
    "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_CUSTOM_HEADERS",
    "ANTHROPIC_PROFILE", "ANTHROPIC_FEDERATION_RULE_ID", "ANTHROPIC_ORGANIZATION_ID",
    "ANTHROPIC_WORKSPACE_ID", "ANTHROPIC_AWS_API_KEY", "ANTHROPIC_AWS_BASE_URL",
    "ANTHROPIC_AWS_WORKSPACE_ID", "AWS_BEARER_TOKEN_BEDROCK", "ANTHROPIC_BEDROCK_BASE_URL",
    "ANTHROPIC_BEDROCK_MANTLE_BASE_URL", "ANTHROPIC_VERTEX_BASE_URL", "ANTHROPIC_FOUNDRY_API_KEY",
    "ANTHROPIC_FOUNDRY_AUTH_TOKEN", "ANTHROPIC_FOUNDRY_BASE_URL", "ANTHROPIC_FOUNDRY_RESOURCE",
    "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_OAUTH_REFRESH_TOKEN", "CLAUDE_CODE_CLIENT_CERT",
    "CLAUDE_CODE_CLIENT_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
    "CLAUDE_CODE_USE_FOUNDRY",
}
# Where a container finds the arm's gadfly: a folder that is on the image's PATH.
CONTAINER_GADFLY = "/usr/local/bin/gadfly"
# The only host variable a container gets. Host paths and tools in the rest of the environment do
# not exist inside it, and account or editor settings there would make machines differ.
CONTAINER_ENV = ("CLAUDE_CONFIG_DIR",)
VALUE_OPTIONS = {"--harness", "--model", "--cwd", "--prompt", "--prompt-file", "--schema", "--timeout"}
ASK_OPTIONS = {"--model", "--prompt-file", "--system-prompt", "--timeout"}


class Refused(Exception):
    pass


def options(argv, allowed):
    opts, json_flag, i = {}, False, 1
    while i < len(argv):
        arg = argv[i]
        if arg == "--json":
            json_flag = True
            i += 1
        elif arg in allowed and i + 1 < len(argv):
            opts[arg] = argv[i + 1]
            i += 2
        else:
            raise Refused(f"unsupported argument {arg!r}")
    if not json_flag:
        raise Refused("--json is required")
    m = re.fullmatch(r"anthropic/([A-Za-z0-9][A-Za-z0-9._-]*)", opts.get("--model", ""))
    if not m:
        raise Refused("--model must be anthropic/<model id>")
    return opts, m.group(1)


def parse(argv):
    if not argv or argv[0] not in ("run", "ask"):
        raise Refused("only `run` and `ask` are supported")
    if argv[0] == "ask":
        opts, model = options(argv, ASK_OPTIONS)
        if "--prompt-file" not in opts:
            raise Refused("ask needs --prompt-file")
        return {"command": "ask", "vendor_model": opts["--model"], "model": model,
                "prompt": Path(opts["--prompt-file"]).read_text(),
                "system_prompt": opts.get("--system-prompt"),
                "timeout": seconds(opts.get("--timeout", "20m"))}
    opts, model = options(argv, VALUE_OPTIONS)
    if opts.get("--harness", "claude") != "claude":
        raise Refused("only --harness claude is supported")
    if ("--prompt" in opts) == ("--prompt-file" in opts):
        raise Refused("give exactly one of --prompt and --prompt-file")
    prompt = opts["--prompt"] if "--prompt" in opts else Path(opts["--prompt-file"]).read_text()
    schema = json.loads(Path(opts["--schema"]).read_text()) if "--schema" in opts else None
    return {"command": "run", "vendor_model": opts["--model"], "model": model,
            "cwd": Path(opts.get("--cwd", ".")).resolve(), "prompt": prompt, "schema": schema,
            "timeout": seconds(opts.get("--timeout", "90m"))}


def seconds(text):
    m = re.fullmatch(r"(\d+)([smh]?)", text)
    if not m:
        raise Refused(f"invalid --timeout {text!r}")
    return int(m.group(1)) * {"": 1, "s": 1, "m": 60, "h": 3600}[m.group(2)]


def scrubbed(env):
    return {k: v for k, v in env.items() if not metered(k)}


def metered_setting(name):
    """A settings `env` name that can route a run to a key or a metered provider.

    Every provider switch counts, including ones newer than METERED, such as
    CLAUDE_CODE_USE_MANTLE. A harmless name such as ANTHROPIC_MODEL does not.
    """
    return (name in METERED or name.startswith("CLAUDE_CODE_USE_")
            or (name.startswith("ANTHROPIC_")
                and any(part in name for part in ("KEY", "TOKEN", "BASE_URL", "HEADERS"))))


def metered(name):
    return name.startswith("ANTHROPIC_") or name.startswith("CLAUDE_CODE_USE_") or name in METERED


def main_checkout(cwd):
    """The main checkout of the git repository at cwd, or None. A worktree's local settings live there."""
    try:
        out = subprocess.run(["git", "-C", str(cwd), "rev-parse", "--path-format=absolute",
                              "--git-common-dir"], capture_output=True, text=True, timeout=30)
    except (OSError, subprocess.TimeoutExpired):
        return None
    return Path(out.stdout.strip()).parent if out.returncode == 0 and out.stdout.strip() else None


def settings_refusal(env, cwd, managed=Path("/etc/claude-code")):
    """Claude Code also loads a key from `apiKeyHelper` or `env` in a settings file, past the env scrub.

    The home folder is not a project folder: its `.claude` is the user config, which the config
    folder covers. Settings the account's server supplies cannot be read here, so `launch` also
    checks the key source that the run reports before its first model call.
    """
    home = Path(env.get("HOME") or Path.home())
    config = Path(env.get("CLAUDE_CONFIG_DIR") or home / ".claude")
    files = [managed / "managed-settings.json", *sorted(managed.glob("managed-settings.d/*.json")),
             config / "settings.json", config / "settings.local.json"]
    projects = [d for d in [cwd, *cwd.parents] if d != home]
    root = main_checkout(cwd)
    if root is not None:
        projects.append(root)
    for d in projects:
        files += [d / ".claude" / "settings.json", d / ".claude" / "settings.local.json"]
    for f in dict.fromkeys(files):
        if not f.exists():
            continue
        try:
            settings = json.loads(f.read_text())
        except (OSError, json.JSONDecodeError):
            return f"{f}: unreadable settings"
        if not isinstance(settings, dict):
            return f"{f}: settings is not an object"
        if "apiKeyHelper" in settings:
            return f"{f}: remove apiKeyHelper"
        names = settings.get("env") or {}
        if not isinstance(names, dict):
            return f"{f}: invalid env object"
        for name in names:
            if metered_setting(name):
                return f"{f}: remove env.{name}"
    return None


def docker():
    return os.environ.get("GADFLY_BENCH_DOCKER", "docker")


def kill(proc, container=None):
    """Stop the review. A container outlives its docker client, so it is killed by name first."""
    if container is not None:
        # A hung docker call MUST NOT leave the review running, so its failure falls through to the group kill below.
        try:
            out = subprocess.run([docker(), "kill", container], capture_output=True, text=True, timeout=60)
            if out.returncode != 0:
                alive = subprocess.run([docker(), "ps", "-q", "--filter", f"name=^/{container}$"],
                                       capture_output=True, text=True, timeout=60)
                if alive.returncode != 0 or alive.stdout.strip():
                    print(f"bench/launch.py: could not stop container {container}: {out.stderr.strip()}",
                          file=sys.stderr)
        except (OSError, subprocess.TimeoutExpired) as e:
            print(f"bench/launch.py: could not stop container {container}: {e}", file=sys.stderr)
        # The client exits with its container. Signaling its unreaped group fails with EPERM on macOS.
        if proc.poll() is not None:
            return
    try:
        os.killpg(proc.pid, signal.SIGKILL)
    except (ProcessLookupError, PermissionError):
        pass


IMAGE_UID = 1000
# SIGHUP is what a closed terminal sends.
STOP_SIGNALS = (signal.SIGTERM, signal.SIGINT, signal.SIGHUP)


def uid_problem(platform, uid):
    """Why this host user cannot share mounts with the image's user, or None.

    Docker Desktop on macOS maps file ownership for bind mounts. A Linux host does not, so the
    container user can write the config folder and read the judge's private scratch folder only
    when the host user has the same uid.
    """
    if platform.startswith("linux") and uid != IMAGE_UID:
        return (f"the host user is uid {uid}, but the image runs as uid {IMAGE_UID}, so the "
                "container cannot write the config folder; run the bench as a uid-1000 user")
    return None


def container_mounts(req, env):
    """(host path, read-only) for each folder the container sees, at the same path inside it.

    Each folder mounts at the path as written, not as resolved: the container has none of the
    host's links, and the settings name the plugin folder by the path they hold.
    """
    config = env.get("CLAUDE_CONFIG_DIR")
    if not config:
        raise Refused("container mode needs CLAUDE_CONFIG_DIR, the config folder for this call")
    config = Path(config)
    plugins = []
    # The plugin folder comes from BENCH_PLUGIN_ROOT, which run.sh sets per arm, and never from the settings:
    # a review can write its config folder, so its settings could otherwise mount any host folder next time.
    if req["command"] == "run":
        root = env.get("BENCH_PLUGIN_ROOT")
        plugins = [Path(root)] if root else []
        settings = config / "settings.json"
        named = []
        if settings.is_file():
            try:
                data = json.loads(settings.read_text())
            except json.JSONDecodeError as e:
                raise Refused(f"{settings}: unreadable settings: {e}") from e
            named = [Path(d) for d in (data.get("permissions") or {}).get("additionalDirectories") or []]
        for d in named:
            if d not in plugins:
                raise Refused(f"{settings} names {d}, which is not this arm's plugin folder "
                              f"(BENCH_PLUGIN_ROOT={root or ''}); bench/config.py writes it whole")
    mounts = [(req["cwd"], False), *[(d, True) for d in plugins], (config, False)]
    for path, _ in mounts:
        if not path.is_absolute():
            raise Refused(f"{path} is not absolute, so it cannot be mounted at the same path")
        if not path.is_dir():
            raise Refused(f"{path} is not a folder, so it cannot be mounted")
        if "," in str(path):
            raise Refused(f"{path} holds a comma, which docker --mount cannot take")
    if req["command"] == "run":
        for flag in ("--git-dir", "--git-common-dir"):
            out = subprocess.run(["git", "-C", str(req["cwd"]), "rev-parse", "--path-format=absolute", flag],
                                 capture_output=True, text=True, timeout=30)
            if out.returncode == 0:
                git_dir = Path(out.stdout.strip()).resolve()
                if git_dir != req["cwd"] and req["cwd"] not in git_dir.parents:
                    raise Refused(f"the working folder's git folder {git_dir} lies outside it, "
                                  "so the container would not see it")
    return mounts


def gadfly_binary(req, env):
    """The gadfly program for a review, from the folder that BENCH_GADFLY_BIN names, or None.

    A skill's file is a stub that loads its guide from the gadfly on PATH, and the guide MUST be the
    arm's own. So run.sh builds each arm's gadfly from that arm's plugin folder, and this puts it
    where the review finds it first. A judge call loads no skill and gets none.
    """
    folder = env.get("BENCH_GADFLY_BIN")
    if not folder or req["command"] != "run":
        return None
    binary = Path(folder) / "gadfly"
    if not binary.is_absolute():
        raise Refused(f"BENCH_GADFLY_BIN is not absolute: {folder}")
    if not binary.is_file() or not os.access(binary, os.X_OK):
        raise Refused(f"BENCH_GADFLY_BIN holds no gadfly program: {folder}")
    if "," in str(binary):
        raise Refused(f"{binary} holds a comma, which docker --mount cannot take")
    return binary


def image_managed_settings(image, dest):
    """Copy the image's /etc/claude-code to dest, so the settings check reads what the container loads."""
    out = subprocess.run([docker(), "run", "--rm", "--pull", "never", "--network", "none",
                          "--entrypoint", "sh", image, "-c",
                          "if [ -d /etc/claude-code ]; then tar -C /etc -cf - claude-code; fi"],
                         capture_output=True, timeout=300)
    if out.returncode != 0:
        raise Refused(f"cannot read the managed settings in image {image}: "
                      f"{out.stderr.decode(errors='replace').strip()[-400:]}")
    managed = dest / "claude-code"
    managed.mkdir()
    if out.stdout:
        with tarfile.open(fileobj=io.BytesIO(out.stdout)) as tar:
            tar.extractall(dest, filter="data")
    return managed


def container_command(req, image, name, mounts, args, env, gadfly=None):
    cmd = [docker(), "run", "--rm", "--init", "--pull", "never", "--name", name]
    if req["command"] == "ask":
        cmd.append("-i")
    for path, read_only in mounts:
        cmd += ["--mount", f"type=bind,src={path},dst={path}" + (",readonly" if read_only else "")]
    if gadfly is not None:
        # The one mount that is not at its host path: the container's PATH does not hold the host's folder.
        cmd += ["--mount", f"type=bind,src={gadfly},dst={CONTAINER_GADFLY},readonly"]
    for key in CONTAINER_ENV:
        if key in env:
            cmd += ["-e", f"{key}={env[key]}"]
    return cmd + ["-w", str(req["cwd"]), image, *args]


def matches(structured, schema):
    """The check the harness needs: an object that carries every required top-level field."""
    if schema is None:
        return True
    return isinstance(structured, dict) and all(k in structured for k in schema.get("required", []))


def claude_args(req, binary):
    args = [binary, "-p",
            "--output-format", "stream-json", "--verbose", "--model", req["model"],
            "--permission-prompts", "none"]
    if req["command"] == "ask":
        # Nothing the account or a folder adds may reach a judge, so the same prompt gets the
        # same context on every machine. A plugin the environment injects, such as Orca's agent
        # view, still loads, so the run record lists it.
        args += ["--tools", "", "--strict-mcp-config", "--disable-slash-commands",
                 "--setting-sources", "", "--no-session-persistence"]
        if req["system_prompt"] is not None:
            args += ["--system-prompt", req["system_prompt"]]
        # The prompt goes in on stdin: a judge prompt can pass the 128 KiB limit on one argument.
        return args
    if req["schema"] is not None:
        args += ["--json-schema", json.dumps(req["schema"])]
    args.append(req["prompt"])
    return args


def served_models(events, init):
    """Every model that answered, from the init event and each result's usage."""
    seen = set()
    if init and init.get("model"):
        seen.add(str(init["model"]))
    for e in events:
        if isinstance(e, dict) and e.get("type") == "result":
            seen.update((e.get("modelUsage") or {}).keys())
    return seen


def main(argv):
    try:
        req = parse(argv)
    except (Refused, OSError, json.JSONDecodeError) as e:
        print(f"bench/launch.py: refused: {e}", file=sys.stderr)
        return 2
    scratch = None
    if req["command"] == "ask":
        scratch = tempfile.TemporaryDirectory(prefix="gadfly-bench-ask-")
        req["cwd"] = Path(scratch.name).resolve()
    try:
        return launch(req)
    finally:
        if scratch is not None:
            scratch.cleanup()


def launch(req):
    image = os.environ.get("BENCH_IMAGE") or None
    try:
        gadfly = gadfly_binary(req, os.environ)
    except Refused as e:
        print(f"bench/launch.py: refused: {e}", file=sys.stderr)
        return 2
    if image is None:
        refusal = settings_refusal(os.environ, req["cwd"])
    else:
        try:
            problem = uid_problem(sys.platform, os.getuid())
            if problem:
                raise Refused(problem)
            mounts = container_mounts(req, os.environ)
            with tempfile.TemporaryDirectory(prefix="gadfly-bench-image-") as tmp:
                refusal = settings_refusal(os.environ, req["cwd"], managed=image_managed_settings(image, Path(tmp)))
        except (Refused, OSError, subprocess.TimeoutExpired) as e:
            print(f"bench/launch.py: refused: {e}", file=sys.stderr)
            return 2
    if refusal:
        print(f"bench/launch.py: refused, a metered credential could load: {refusal}", file=sys.stderr)
        return 2

    runs = Path(os.environ.get("GADFLY_BENCH_RUNS")
                or Path.home() / ".local/state/gadfly-bench/runs")
    runs.mkdir(parents=True, exist_ok=True)
    run_id = time.strftime("%Y%m%dT%H%M%S") + "-" + uuid.uuid4().hex[:8]
    record = {"id": run_id, "harness": "claude", "route": "claude-code", "command": req["command"],
              "model": req["vendor_model"], "cwd": str(req["cwd"]), "prompt": req["prompt"],
              "startedAt": int(time.time() * 1000)}

    ask = req["command"] == "ask"
    container = None
    if image is None:
        args = claude_args(req, os.environ.get("GADFLY_BENCH_CLAUDE", "claude"))
    else:
        container = f"gadfly-bench-{run_id}"
        record.update(image=image, container=container)
        args = container_command(req, image, container, mounts, claude_args(req, "claude"), os.environ, gadfly)
    child_env = scrubbed(os.environ)
    if gadfly is not None and image is None:
        # On the host the review's shell finds the arm's gadfly before any that is installed.
        child_env["PATH"] = f"{gadfly.parent}{os.pathsep}{child_env.get('PATH', '')}"

    # Each event reaches the run store as it arrives, so bench/quota.py can read the weekly
    # quota while the review runs. The file opens before the review starts, so a store that
    # cannot take it stops the run before it spends anything.
    events_file = (runs / f"{run_id}.events.jsonl").open("w")
    # The child runs in its own session, so a signal to the launcher does not reach it. Stopping
    # the launcher stops the review too, or a canceled bench keeps spending quota. The stop
    # signals stay blocked until the handlers can name the child, and the child unblocks them.
    signal.pthread_sigmask(signal.SIG_BLOCK, STOP_SIGNALS)
    try:
        proc = subprocess.Popen(args, cwd=req["cwd"], env=child_env,
                                stdin=subprocess.PIPE if ask else subprocess.DEVNULL,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                                start_new_session=True,
                                preexec_fn=lambda: signal.pthread_sigmask(signal.SIG_UNBLOCK, STOP_SIGNALS))

        def on_signal(signum, _frame):
            kill(proc, container)
            sys.exit(128 + signum)

        for signum in STOP_SIGNALS:
            signal.signal(signum, on_signal)
    finally:
        signal.pthread_sigmask(signal.SIG_UNBLOCK, STOP_SIGNALS)
    state = {"timed_out": False}
    err = []
    drain = threading.Thread(target=lambda: err.append(proc.stderr.read()), daemon=True)
    drain.start()
    if ask:
        def feed():
            try:
                proc.stdin.write(req["prompt"])
                proc.stdin.close()
            except (BrokenPipeError, OSError):
                # The child stopped early. Its exit and its events decide the outcome.
                pass
        threading.Thread(target=feed, daemon=True).start()

    def on_timeout():
        state["timed_out"] = True
        kill(proc, container)

    timer = threading.Timer(req["timeout"], on_timeout)
    # A pending timer must not hold the launcher open after a signal.
    timer.daemon = True
    timer.start()
    # The init event names the run's key source before the first model call. A subscription
    # run reports "none". Any other source would bill per token, so the run stops there.
    key_source, init, lines = None, None, []
    try:
        for line in proc.stdout:
            lines.append(line)
            events_file.write(line)
            events_file.flush()
            if key_source is not None:
                continue
            try:
                event = json.loads(line)
            except json.JSONDecodeError:
                continue
            if isinstance(event, dict) and event.get("type") == "system" and event.get("subtype") == "init":
                init = event
                key_source = str(event.get("apiKeySource"))
                if key_source != "none":
                    kill(proc, container)
                    break
                if ask and event.get("model") != req["model"]:
                    # A judge that is not the pinned model scores a different series.
                    kill(proc, container)
                    break
    except BaseException:
        # The review runs in its own session, so a failed write here would otherwise leave it running.
        kill(proc, container)
        raise
    proc.wait()
    timer.cancel()
    drain.join(timeout=5)
    events_file.close()
    timed_out, stdout, stderr = state["timed_out"], "".join(lines), "".join(err)

    events = []
    for line in (stdout or "").splitlines():
        try:
            events.append(json.loads(line))
        except json.JSONDecodeError:
            pass
    results = [e for e in events if isinstance(e, dict) and e.get("type") == "result"]
    # A background agent can make Claude Code emit one result per turn. The structured answer
    # is the last result that carries one. The error state is the last result's, so a later
    # error still fails the run.
    last = results[-1] if results else None
    answer = next((e for e in reversed(results) if "structured_output" in e), None)
    other_models = sorted(served_models(events, init) - {req["model"]}) if ask else []

    envelope = {"id": run_id, "route": "claude-code"}
    if timed_out:
        code, envelope["error"] = 7, "timeout"
    elif key_source != "none":
        code, envelope["error"] = 2, ("no init event naming the key source" if key_source is None
                                      else f"metered key source {key_source}, stopped before any model call")
    elif other_models:
        code, envelope["error"] = 8, f"asked for {req['model']}, served by {', '.join(other_models)}"
    elif proc.returncode != 0:
        code, envelope["error"] = 1, f"claude exited {proc.returncode}"
    elif last is None:
        code, envelope["error"] = 1, "no result event"
    elif last.get("is_error") or (answer is not None and answer.get("is_error")):
        code, envelope["error"] = 1, "result is an error"
        envelope["stopReason"] = str(last.get("result") or last.get("subtype") or "")[:400]
    elif ask:
        code = 0
        envelope["result"] = str(last.get("result") or "")
    elif req["schema"] is not None and (answer is None or not matches(answer["structured_output"], req["schema"])):
        code, envelope["error"] = 6, "no structured output matching the schema"
    else:
        code = 0
        if req["schema"] is not None:
            envelope["structured"] = answer["structured_output"]
    envelope["exitCode"] = code
    if code != 0 and stderr:
        envelope["stderr"] = stderr[-400:]

    if init is not None:
        record["plugins"] = [str(p.get("name")) for p in init.get("plugins") or [] if isinstance(p, dict)]
    record.update(exitCode=code, error=envelope.get("error"),
                  finishedAt=int(time.time() * 1000))
    (runs / f"{run_id}.json").write_text(json.dumps(record, indent=2) + "\n")
    print(json.dumps(envelope))
    return code


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
