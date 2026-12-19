#!/usr/bin/env bash
# Build a throwaway submission layout from these mandates and run `harness check` on
# it, then separate the expected "missing room download" failure from any real
# mandate/vocabulary problem. Also greps mandates for every literal word in the
# track's vocabulary.json, including plain words the identifier-shaped harness scan
# does not flag.
#
# Usage: check_mandates.sh [path/to/room.json]
#   The optional argument is a real Band full-session download to copy in as room.json.
set -uo pipefail

# Derive paths from this script's location, so it works from anywhere.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FACTORY="$(cd "$SCRIPT_DIR/.." && pwd)"
REPO_ROOT="$(cd "$FACTORY/.." && pwd)"
KICKOFF="$REPO_ROOT/starfield-buildathon-2026"
PY="$KICKOFF/.venv/bin/python"
VOCAB="$KICKOFF/challenges/exposure/vocabulary.json"

# Optional: path to a real room.json download to copy into the throwaway repo.
ROOM_ARG="${1:-}"

TMP="$(mktemp -d /tmp/factory-check.XXXXXX)"
trap 'rm -rf "$TMP"' EXIT

# --- build the throwaway submission layout --------------------------------
mkdir -p "$TMP/mandates" "$TMP/stage-1"
cp "$FACTORY"/mandates/*.md "$TMP/mandates/"
# Copy the REAL README and FACTORY so the credential scan sees the actual text.
cp "$FACTORY/README.md" "$TMP/README.md"
cp "$FACTORY/FACTORY.md" "$TMP/FACTORY.md"
if [ -n "$ROOM_ARG" ]; then
  cp "$ROOM_ARG" "$TMP/room.json"
fi
cat > "$TMP/stage-1/Dockerfile" <<'EOF'
FROM scratch
EOF
cat > "$TMP/stage-1/RUN.md" <<'EOF'
# Run

Build the image and start the service.
EOF

echo "throwaway repo: $TMP"
echo "=== raw harness check output ==="
OUT="$(cd "$KICKOFF" && "$PY" -m harness check "$TMP" --track exposure 2>&1 || true)"
printf '%s\n' "$OUT"
echo

# --- literal vocabulary grep across mandates ------------------------------
echo "=== vocabulary grep in mandates ==="
VOCAB_HITS=0
while IFS= read -r term; do
  [ -z "$term" ] && continue
  if matches="$(grep -RIniF -- "$term" "$FACTORY/mandates" 2>/dev/null)"; then
    echo "VOCAB HIT '$term':"
    printf '%s\n' "$matches"
    VOCAB_HITS=1
  fi
done < <("$PY" -c 'import json,sys; print("\n".join(json.load(open(sys.argv[1]))))' "$VOCAB")
if [ "$VOCAB_HITS" -eq 0 ]; then
  echo "none"
fi
echo

# --- classify -------------------------------------------------------------
echo "=== classification ==="
EXPECTED="$(printf '%s\n' "$OUT" | grep -F 'room.json is missing' || true)"
if [ -n "$EXPECTED" ]; then
  echo "expected (not a mandate/vocabulary problem — the throwaway repo has no room download):"
  printf '%s\n' "$EXPECTED"
else
  echo "expected: none"
fi
echo "note: usage.json is not checked by 'harness check'; it is generated at submission"
echo "      time with 'python -m harness usage <workspace> --out <result>/usage.json'."
echo

REAL="$(printf '%s\n' "$OUT" \
  | grep -vF 'room.json is missing' \
  | grep -vE '^[0-9]+ problem\(s\)$' \
  | grep -vE '^ok — ' || true)"
if [ -n "$REAL" ]; then
  echo "REAL PROBLEMS (fix these):"
  printf '%s\n' "$REAL"
fi
if [ "$VOCAB_HITS" -ne 0 ]; then
  echo "REAL PROBLEMS: mandate(s) contain literal vocabulary words (above)."
fi
if [ -n "$REAL" ] || [ "$VOCAB_HITS" -ne 0 ]; then
  exit 1
else
  echo "no real mandate or vocabulary problems — mandates are clean."
  exit 0
fi
