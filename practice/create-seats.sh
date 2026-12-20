#!/usr/bin/env bash
# Creates the four practice seats in Band. Run it only after setup-workspace.sh and after you have
# signed in to Band on this computer. It sends no message and starts no stage.
# Usage: practice/create-seats.sh [--dry-run] [workspace]
set -euo pipefail
DRY=(); [ "${1:-}" != --dry-run ] || { DRY=(--dry-run); shift; }
W=$(realpath -m "${1:-$HOME/dark-factory}"); OP="$W-operator"
. "$OP/settings.env"
for s in architect builder innovator challenger; do
  if grep -qE "(^|[[:space:]])$OWNER/$PREFIX$s([[:space:]]|$)" < <(band list); then
    echo "Stop: $OWNER/$PREFIX$s already exists. Use another seat prefix." >&2; exit 1
  fi
done
mk() {
  local s=$1 n=$2; shift 2
  # Band does not accept an instructions file in a dry run.
  local last=(--instructions-file "$OP/mandates/$s.md")
  [ ${#DRY[@]} -eq 0 ] || last=(--dry-run)
  band agent create --session "$PREFIX$s" --name "$PREFIX$n" --handle "$PREFIX$s" \
    --cwd "$WORKSPACE/band-work/toy-result" --description "$n seat, toy practice" \
    "$@" "${last[@]}" --json > "$OP/create-$s.json"
  [ ${#DRY[@]} -gt 0 ] || band agent skills none --session "$PREFIX$s"
  echo "ok: $PREFIX$s"
}
# All four seats run OpenCode on the free model; practice needs no Claude sign-in.
for s in architect:Architect builder:Builder innovator:Innovator challenger:Challenger; do
  mk "${s%%:*}" "${s##*:}" --transport opencode --runtime-model opencode/deepseek-v4.1-flash-free
done
[ ${#DRY[@]} -gt 0 ] || band list
