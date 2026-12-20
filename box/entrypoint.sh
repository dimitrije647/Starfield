#!/bin/bash
# Starts the box's own Docker daemon as root, then drops to `factory` for everything else.
set -euo pipefail
mkdir -p /run/user/1000 && chown factory:factory /run/user/1000 && chmod 700 /run/user/1000
# cgroup v2: leave the root cgroup to the inner daemon's children, as docker:dind does,
# otherwise runc fails with "cannot enter cgroupv2 ... it is in threaded mode".
if [ -f /sys/fs/cgroup/cgroup.controllers ]; then
  mkdir -p /sys/fs/cgroup/init
  xargs -rn1 < /sys/fs/cgroup/cgroup.procs > /sys/fs/cgroup/init/cgroup.procs 2>/dev/null || :
  sed -e 's/ / +/g' -e 's/^/+/' < /sys/fs/cgroup/cgroup.controllers \
    > /sys/fs/cgroup/cgroup.subtree_control
fi
dockerd >/var/log/dockerd.log 2>&1 &
for _ in $(seq 60); do docker info >/dev/null 2>&1 && break; sleep 1; done
docker info >/dev/null 2>&1 || { echo "dockerd did not start; see /var/log/dockerd.log" >&2; exit 1; }
exec setpriv --reuid=factory --regid=factory --init-groups env HOME=/home/factory USER=factory "$@"
