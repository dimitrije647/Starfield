#!/usr/bin/env bash
# Assemble the submission layout in an existing result repository: copy README.md,
# FACTORY.md and mandates/*.md into it, then check for the files the final run still
# has to supply (room.json or room-N.json per stage, usage.json), leftover
# placeholders, secrets with gitleaks, and harness check problems.
#
# It never writes inside stage-*/ and never runs git; it only prints the git add,
# commit and push commands to run by hand.
#
# Usage: assemble_submission.sh <result-repo>
set -uo pipefail

# Derive paths from this script's location, so it works from anywhere.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FACTORY="$(cd "$SCRIPT_DIR/.." && pwd)"
REPO_ROOT="$(cd "$FACTORY/.." && pwd)"
KICKOFF="$REPO_ROOT/starfield-buildathon-2026"
PY="$KICKOFF/.venv/bin/python"

if [ "$#" -ne 1 ]; then
  echo "Usage: $(basename "$0") <result-repo>" >&2
  exit 2
fi

if [ ! -d "$1" ]; then
  echo "error: $1 is not a directory" >&2
  exit 2
fi
REPO="$(cd "$1" && pwd)"

PROBLEMS=0
problem() {
  echo "PROBLEM: $*"
  PROBLEMS=$((PROBLEMS + 1))
}

echo "result repo: $REPO"
echo "=== copy submission files ==="
cp "$FACTORY/README.md" "$REPO/README.md"
cp "$FACTORY/FACTORY.md" "$REPO/FACTORY.md"
mkdir -p "$REPO/mandates"
cp "$FACTORY"/mandates/*.md "$REPO/mandates/"
echo "copied README.md, FACTORY.md and mandates/*.md"
echo "stage-*/ folders were not modified"

echo
echo "=== required room and usage files ==="
ROOM_COUNT=0
if [ -f "$REPO/room.json" ]; then
  ROOM_COUNT=$((ROOM_COUNT + 1))
  for stage_room in "$REPO"/room-[1-4].json; do
    if [ -f "$stage_room" ]; then
      problem "room.json and $(basename "$stage_room") are both present; keep either room.json or one room-N.json per stage"
    fi
  done
else
  for stage_room in "$REPO"/room-[1-4].json; do
    if [ -f "$stage_room" ]; then
      ROOM_COUNT=$((ROOM_COUNT + 1))
    fi
  done
  if [ "$ROOM_COUNT" -eq 0 ]; then
    problem "room.json is missing (or one room-N.json per stage with no room.json)"
  else
    for stage_dir in "$REPO"/stage-[1-4]; do
      if [ -d "$stage_dir" ]; then
        stage_name="$(basename "$stage_dir")"
        stage_num="${stage_name#stage-}"
        if [ ! -f "$REPO/room-$stage_num.json" ]; then
          problem "$stage_name/ has no room-$stage_num.json (one room-N.json per stage required)"
        fi
      fi
    done
  fi
fi
if [ "$ROOM_COUNT" -ne 0 ]; then
  echo "ok: found room file(s)"
fi

if [ ! -f "$REPO/usage.json" ]; then
  problem "usage.json is missing (generate it with: python -m harness usage <WORKSPACE> --out <result-repo>/usage.json)"
else
  USAGE_OUT="$(python3 -I -c 'import json,sys;
try:
 with open(sys.argv[1],encoding="utf-8") as f: d=json.load(f)
except (OSError,json.JSONDecodeError) as e: raise SystemExit(f"usage.json is unreadable or invalid: {e}")
if not isinstance(d,dict) or not isinstance(d.get("models"),dict): raise SystemExit("usage.json must be an object with a models object")
print("empty" if not d["models"] else "models")' "$REPO/usage.json" 2>&1)"
  USAGE_RC=$?
  if [ "$USAGE_RC" -ne 0 ]; then
    printf '%s\n' "$USAGE_OUT"
    problem "usage.json is malformed or has no models object"
  elif [ "$USAGE_OUT" = "empty" ]; then
    echo "warning: usage.json contains no Claude Code or Codex models; OpenCode seat usage is reported in FACTORY.md"
  else
    echo "ok: usage.json contains model usage"
  fi
fi

echo
echo "=== placeholders in README.md and FACTORY.md ==="
PLACEHOLDER_HITS="$(cd "$REPO" && grep -nEi '\b(TODO|FIXME|TBD|PLACEHOLDER)\b|<TEAM NAME>' \
  README.md FACTORY.md 2>/dev/null || true)"
if [ -n "$PLACEHOLDER_HITS" ]; then
  printf '%s\n' "$PLACEHOLDER_HITS"
  problem "README.md/FACTORY.md still contain placeholders or TODOs (above)"
else
  echo "none"
fi

echo
echo "=== gitleaks (directory scan, includes room.json) ==="
GITLEAKS_OUT="$(docker run --rm -v "$REPO:/repo:ro" \
  ghcr.io/gitleaks/gitleaks:v8.30.1 dir /repo --redact 2>&1)"
GITLEAKS_RC=$?
printf '%s\n' "$GITLEAKS_OUT"
if [ "$GITLEAKS_RC" -ne 0 ]; then
  problem "gitleaks reported findings or failed to run (exit $GITLEAKS_RC)"
else
  echo "ok: no secrets found"
fi

echo
echo "=== harness check ==="
HARNESS_OUT="$(cd "$KICKOFF" && "$PY" -m harness check "$REPO" --track exposure 2>&1)"
HARNESS_RC=$?
printf '%s\n' "$HARNESS_OUT"
if [ "$HARNESS_RC" -ne 0 ]; then
  problem "harness check reported problems (exit $HARNESS_RC)"
else
  echo "ok: harness check passed"
fi

echo
echo "=== git commands (not run by this script) ==="
printf 'git -C %q add README.md FACTORY.md mandates usage.json\n' "$REPO"
if [ -f "$REPO/room.json" ]; then
  printf 'git -C %q add room.json\n' "$REPO"
else
  printf 'git -C %q add room-1.json   # or each room-N.json you committed\n' "$REPO"
fi
printf 'git -C %q commit -m %q\n' "$REPO" "Assemble submission"
printf 'git -C %q push\n' "$REPO"

echo
if [ "$PROBLEMS" -eq 0 ]; then
  echo "submission is ready: no problems reported."
  exit 0
else
  echo "$PROBLEMS problem(s) reported; fix them before committing."
  exit 1
fi
