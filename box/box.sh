#!/usr/bin/env bash
# Runs the seats' computer as a container, so no sudo and no second host user is needed.
# Usage: box/box.sh build | up | shell | root | gui | urls | setup <band-owner> [prefix] | seats [--dry-run] | factory-seats [--dry-run] [--prefix <p>] <result-repo> | down | status
#   FACTORY_HOME  host folder mounted as the seats' home (default ~/factory-home)
#   BOX_NAME      container name (default dark-factory)
set -euo pipefail
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd); REPO=$(cd "$HERE/.." && pwd)
NAME=${BOX_NAME:-dark-factory}; IMAGE=dark-factory-box; FH=${FACTORY_HOME:-$HOME/factory-home}
KIT=/home/factory/.kit/practice  # copied in by `setup`, never the whole repository

running() { [ "$(docker inspect -f '{{.State.Running}}' "$NAME" 2>/dev/null)" = true ]; }
as_factory() { local t=(-i); [ -t 0 ] && t=(-it); docker exec "${t[@]}" -u factory -w /home/factory "$NAME" "$@"; }

case "${1:-}" in
build)
  docker build -t "$IMAGE" "$HERE" ;;
up)
  running && { echo "$NAME is already running"; exit 0; }
  docker rm "$NAME" >/dev/null 2>&1 || true
  mkdir -p "$FH"
  case "$FH/" in "$REPO"/*) echo "Stop: FACTORY_HOME must be outside this repository." >&2; exit 1;; esac
  # --privileged is for the box's own dockerd. It hides the host's containers and files from
  # the seats, but a seat that set out to escape could; see box/README.md.
  docker run -d --name "$NAME" --hostname "$NAME" --privileged --init=false \
    --shm-size 2g -v "$FH:/home/factory" -v "$NAME-docker:/var/lib/docker" \
    -v /tmp/.X11-unix:/tmp/.X11-unix:ro -e DISPLAY="${DISPLAY:-:0}" \
    "$IMAGE" >/dev/null
  for _ in $(seq 60); do docker exec "$NAME" docker info >/dev/null 2>&1 && break; sleep 1; done
  docker exec "$NAME" docker info >/dev/null 2>&1 || { docker logs "$NAME"; exit 1; }
  echo "$NAME is up; seats' home is $FH" ;;
shell)  as_factory bash -l ;;
root)   docker exec -it "$NAME" bash -l ;;
gui)
  # Band's launcher forces GDK_BACKEND=x11, so the window comes through XWayland.
  docker exec -d -u factory -w /home/factory -e DISPLAY="${DISPLAY:-:0}" "$NAME" \
    bash -lc 'band-desktop >/home/factory/band-desktop.log 2>&1'
  echo "Band Desktop starting; log: $FH/band-desktop.log" ;;
setup)
  shift; OWNER=${1:?Give your Band handle, without @}; PREFIX=${2-arch-}
  docker exec -u factory "$NAME" rm -rf "${KIT%/*}"
  docker exec -u factory "$NAME" mkdir -p "$KIT"
  # Only the kit: no AGENTS.md, no harness probe (it holds a solved toy service).
  tar -C "$REPO/practice" -cf - setup-workspace.sh create-seats.sh mandates dispatch \
    | docker exec -i -u factory "$NAME" tar -C "$KIT" -xf -
  as_factory bash "$KIT/setup-workspace.sh" "$OWNER" "$PREFIX" /home/factory/dark-factory ;;
seats)
  shift; as_factory bash "$KIT/create-seats.sh" "$@" /home/factory/dark-factory ;;
factory-seats)
  # The real factory's seat script and mandates, copied in on use (never the dev repo).
  shift; FKIT=/home/factory/.kit/factory
  docker exec -u factory "$NAME" rm -rf "$FKIT"
  docker exec -u factory "$NAME" mkdir -p "$FKIT/scripts"
  tar -C "$REPO/factory" -cf - scripts/create_seats.sh mandates \
    | docker exec -i -u factory "$NAME" tar -C "$FKIT" -xf -
  as_factory bash "$FKIT/scripts/create_seats.sh" "$@" ;;
urls)   tail -n 5 "$FH/open-urls.txt" 2>/dev/null || echo "no URLs yet" ;;
down)   docker stop "$NAME" >/dev/null && echo "$NAME stopped (home and Docker data kept)" ;;
status) running && docker exec "$NAME" bash -c 'band --version; opencode --version; claude --version; docker ps -a' || echo "$NAME is not running" ;;
*) sed -n 2,5p "$0"; exit 2 ;;
esac
