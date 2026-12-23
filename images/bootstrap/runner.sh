#!/bin/sh

# Dispatch to the appropriate runner based on the effective uid of the
# container: rootful jobs run as root (the image default), rootless jobs set
# runAsUser/runAsGroup to the unprivileged kubevirtci user (uid/gid 1000).
# See README.md.

if [ "$(id -u)" -eq 0 ]; then
    exec /usr/local/bin/runner-rootful.sh "$@"
else
    exec /usr/local/bin/runner-rootless.sh "$@"
fi
