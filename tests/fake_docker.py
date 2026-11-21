#!/usr/bin/env python3
"""A docker stand-in for the bench tests. Only the image gadfly-bench:test exists to inspect.

`image ls` lists FAKE_DOCKER_IMAGES, and `image rm` succeeds. FAKE_DOCKER_HANG makes every call hang.

`run` writes the plugin records that the real `claude plugin` commands write, unless
FAKE_DOCKER_NO_RECORD is set. Each call is logged to DOCKER_LOG, or to BENCH_DIR/docker.jsonl,
with the number of review calls that bench/run.sh's stub had logged before it.
"""
import json
import os
import sys
from pathlib import Path

argv = sys.argv[1:]
bench_dir = os.environ.get("BENCH_DIR")
log = os.environ.get("DOCKER_LOG") or (bench_dir and os.path.join(bench_dir, "docker.jsonl"))
if log:
    reviews = Path(bench_dir, "calls.jsonl") if bench_dir else None
    before = len(reviews.read_text().splitlines()) if reviews and reviews.exists() else 0
    with open(log, "a") as f:
        f.write(json.dumps({"argv": argv, "reviews_before": before}) + "\n")

if os.environ.get("FAKE_DOCKER_HANG"):
    import time
    time.sleep(60)
if argv[:2] == ["image", "ls"]:
    # FAKE_DOCKER_IMAGES holds one "repository:tag size" line per image.
    for line in os.environ.get("FAKE_DOCKER_IMAGES", "").splitlines():
        ref, size = line.split()
        repo, tag = ref.rsplit(":", 1)
        print(json.dumps({"Repository": repo, "Tag": tag, "Size": size}))
    sys.exit(0)
if argv[:2] == ["image", "rm"]:
    sys.exit(0)
if argv[:2] == ["image", "inspect"]:
    if argv[-1] != "gadfly-bench:test":
        sys.exit(1)
    print("arm64" if "{{.Architecture}}" in argv else "sha256:feed")
    sys.exit(0)
if argv[:1] != ["run"]:
    sys.exit(1)

cfg = next(a.split("=", 1)[1] for i, a in enumerate(argv) if argv[i - 1] == "-e" and a.startswith("CLAUDE_CONFIG_DIR="))
command = argv[argv.index("gadfly-bench:test") + 1:]
plugins = Path(cfg, "plugins")
if os.environ.get("FAKE_DOCKER_NO_RECORD"):
    sys.exit(0)
if command[:4] == ["claude", "plugin", "marketplace", "add"]:
    plugins.mkdir(parents=True, exist_ok=True)
    root = command[4]
    (plugins / "known_marketplaces.json").write_text(json.dumps(
        {"gadfly": {"source": {"source": "directory", "path": root}, "installLocation": root}}))
elif command == ["claude", "plugin", "install", "gadfly@gadfly"]:
    plugins.mkdir(parents=True, exist_ok=True)
    (plugins / "installed_plugins.json").write_text(json.dumps(
        {"version": 2, "plugins": {"gadfly@gadfly": [{"scope": "user", "version": "3.3.0",
                                                      "installPath": str(plugins / "cache/gadfly/gadfly/3.3.0")}]}}))
