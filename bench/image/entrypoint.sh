#!/bin/sh
# The bench mounts the reviewed checkout at its host path, owned by the host user, so git refuses
# it as a dubious owner unless it is marked safe.
set -eu
git config --global --add safe.directory "$(pwd)"
exec "$@"
