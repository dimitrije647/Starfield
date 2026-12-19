#!/usr/bin/env bash
# Prepares the Toy practice workspace on Linux. Starts no agent and signs in to nothing.
# Usage: practice/setup-workspace.sh <band-owner> [seat-prefix] [workspace]
#   band-owner   your Band handle without @
#   seat-prefix  default "arch-", so new seats do not clash with seats that already exist
#   workspace    default ~/dark-factory; the operator's files go to <workspace>-operator
set -euo pipefail
OWNER=${1:?Give your Band handle, without @}; PREFIX=${2-arch-}; W=$(realpath -m "${3:-$HOME/dark-factory}")
SRC=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd); REPO=$(cd "$SRC/.." && pwd); OP="$W-operator"
KICKOFF_REV=eaa253c6a54a2c5bb65bc094519f5508f76f1979

# Seats must not load the development AGENTS.md, which happens if it is in the workspace or above it.
d=$W
while :; do
  for f in AGENTS.md CLAUDE.md; do [ ! -e "$d/$f" ] || { echo "Stop: $d/$f would be loaded by the seats." >&2; exit 1; }; done
  [ "$d" != / ] || break
  d=$(dirname "$d")
done
case "$W/" in "$REPO"/*) echo "Stop: the workspace must be outside this repository." >&2; exit 1;; esac

K="$W/starfield-buildathon-2026"
mkdir -p "$W/band-work/checks" "$W/band-work/toy-result" "$OP/mandates" "$OP/dispatch"
[ -d "$K/.git" ] || git clone -q https://github.com/band-ai/starfield-buildathon-2026 "$K"
git -C "$K" checkout -q "$KICKOFF_REV"
[ -d "$W/band-work/toy-result/.git" ] || git -C "$W/band-work/toy-result" init -q -b main

for f in "$SRC"/mandates/*.md "$SRC"/dispatch/*.txt; do
  sed -e "s#{{OWNER}}#$OWNER#g" -e "s#{{PREFIX}}#$PREFIX#g" -e "s#{{WORKSPACE}}#$W#g" "$f" \
    > "$OP/$(basename "$(dirname "$f")")/$(basename "$f")"
done
printf 'OWNER=%q\nPREFIX=%q\nWORKSPACE=%q\n' "$OWNER" "$PREFIX" "$W" > "$OP/settings.env"

cd "$K"
[ -x .venv/bin/python ] || python3 -m venv .venv
.venv/bin/python -m pip install -q -r harness/requirements.txt
.venv/bin/python -m playwright install chromium
echo "Workspace: $W"
echo "Operator files (keep them away from the seats): $OP"
