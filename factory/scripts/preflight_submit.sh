#!/usr/bin/env bash
# Preflight a submission repository from a fresh clone: run `harness check` on it, scan
# for gitlinks, nested .git directories, symlinks and .gitmodules, summarise room.json
# with the harness's own parser, and optionally run the isolated check.
#
# Usage: preflight_submit.sh <git-url> [--isolated] [--dry-run]
#   --isolated  also run `harness run --track exposure --repo <clone> --all --mode isolated`
#   --dry-run   print the isolated command instead of running it
set -uo pipefail

# Derive paths from this script's location, so it works from anywhere.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FACTORY="$(cd "$SCRIPT_DIR/.." && pwd)"
REPO_ROOT="$(cd "$FACTORY/.." && pwd)"
KICKOFF="$REPO_ROOT/starfield-buildathon-2026"
PY="$KICKOFF/.venv/bin/python"

usage() {
  echo "usage: preflight_submit.sh <git-url> [--isolated] [--dry-run]" >&2
}

GIT_URL=""
ISOLATED=0
DRY_RUN=0
for arg in "$@"; do
  case "$arg" in
    --isolated) ISOLATED=1 ;;
    --dry-run) DRY_RUN=1 ;;
    -h|--help) usage; exit 0 ;;
    -*) echo "unknown option: $arg" >&2; usage; exit 2 ;;
    *)
      if [ -z "$GIT_URL" ]; then
        GIT_URL="$arg"
      else
        echo "unexpected argument: $arg" >&2
        usage
        exit 2
      fi
      ;;
  esac
done
if [ -z "$GIT_URL" ]; then
  usage
  exit 2
fi
if [ ! -x "$PY" ]; then
  echo "error: $PY is missing; set up $KICKOFF/.venv first" >&2
  exit 2
fi

TMP="$(mktemp -d /tmp/factory-preflight.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT
CLONE="$TMP/repo"
FAILED=0

echo "=== fresh clone ==="
if ! git clone --quiet "$GIT_URL" "$CLONE"; then
  echo "error: git clone failed: $GIT_URL" >&2
  exit 1
fi
echo "cloned $GIT_URL"
echo "commit: $(git -C "$CLONE" rev-parse HEAD)"
echo

echo "=== harness check ==="
CHECK_OUT="$TMP/harness-check.txt"
if (cd "$KICKOFF" && "$PY" -m harness check "$CLONE" --track exposure) >"$CHECK_OUT" 2>&1; then
  CHECK_STATUS=0
else
  CHECK_STATUS=$?
fi
cat "$CHECK_OUT"
if [ "$CHECK_STATUS" -eq 0 ]; then
  echo "harness check: ok"
else
  echo "harness check: FAILED (exit $CHECK_STATUS)"
  FAILED=1
fi
if [ ! -f "$CLONE/usage.json" ]; then
  echo "usage.json: FAILED (missing)"
  FAILED=1
else
  USAGE_OUT="$(python3 -I -c 'import json,sys;
try:
 with open(sys.argv[1],encoding="utf-8") as f: d=json.load(f)
except (OSError,json.JSONDecodeError) as e: raise SystemExit(f"usage.json is unreadable or invalid: {e}")
if not isinstance(d,dict) or not isinstance(d.get("models"),dict): raise SystemExit("usage.json must be an object with a models object")
print("empty" if not d["models"] else "models")' "$CLONE/usage.json" 2>&1)"
  USAGE_STATUS=$?
  if [ "$USAGE_STATUS" -ne 0 ]; then
    printf '%s\n' "$USAGE_OUT"
    echo "usage.json: FAILED (expected an object with a models object)"
    FAILED=1
  elif [ "$USAGE_OUT" = "empty" ]; then
    echo "warning: usage.json contains no Claude Code or Codex models; OpenCode seat usage is reported in FACTORY.md"
  else
    echo "usage.json: ok (models present)"
  fi
fi
echo

echo "=== structural scan ==="
SCAN_FAILED=0

report_scan() {
  local label="$1" found="$2" item
  if [ -n "$found" ]; then
    echo "$label: FOUND"
    while IFS= read -r item; do
      [ -n "$item" ] || continue
      printf '  %s\n' "${item#"$CLONE"/}"
    done <<< "$found"
    return 1
  fi
  echo "$label: none"
  return 0
}

GITLINKS="$(git -C "$CLONE" ls-files -s \
  | awk -F '\t' '{split($1, fields, " "); if (fields[1] == "160000") print $2}')"
if ! report_scan "gitlinks (mode 160000)" "$GITLINKS"; then
  SCAN_FAILED=1
fi

NESTED_GIT="$(find "$CLONE" -mindepth 1 -path "$CLONE/.git" -prune -o -name .git -print)"
if ! report_scan "nested .git" "$NESTED_GIT"; then
  SCAN_FAILED=1
fi

SYMLINKS="$(find "$CLONE" -path "$CLONE/.git" -prune -o -type l -print)"
if ! report_scan "symlinks" "$SYMLINKS"; then
  SCAN_FAILED=1
fi

GITMODULES="$(find "$CLONE" -path "$CLONE/.git" -prune -o -name .gitmodules -print)"
if ! report_scan ".gitmodules" "$GITMODULES"; then
  SCAN_FAILED=1
fi

if [ "$SCAN_FAILED" -ne 0 ]; then
  echo "structural scan: FAILED"
  FAILED=1
else
  echo "structural scan: ok"
fi
echo

echo "=== room summary ==="
if python3 -I "$SCRIPT_DIR/room_summary.py" "$CLONE"; then
  echo "room summary: ok"
else
  echo "room summary: FAILED"
  FAILED=1
fi
echo

if [ "$ISOLATED" -eq 1 ]; then
  echo "=== isolated run ==="
  ISOLATED_OUT="$TMP/isolated-run"
  printf 'command: cd %q && %q -m harness run --track exposure --repo %q --all --mode isolated --out %q\n' \
    "$KICKOFF" "$PY" "$CLONE" "$ISOLATED_OUT"
  if [ "$DRY_RUN" -eq 1 ]; then
    echo "dry run: not executing"
  elif (cd "$KICKOFF" && "$PY" -m harness run --track exposure --repo "$CLONE" \
      --all --mode isolated --out "$ISOLATED_OUT"); then
    echo "isolated run: ok"
  else
    echo "isolated run: FAILED"
    FAILED=1
  fi
  echo
fi

if [ "$FAILED" -ne 0 ]; then
  echo "preflight: FAILED"
  exit 1
fi
echo "preflight: PASSED"
exit 0
