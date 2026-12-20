#!/usr/bin/env bash
# Creates the four factory seats in Band from the mandates in factory/mandates/.
# It sends no message and starts no stage. Run it only after signing in to Band and to
# every harness the mandates name (OpenCode Go for the current mandates; Claude Code
# only if a mandate names it).
# Usage: factory/scripts/create_seats.sh [--dry-run] [--prefix <handle-prefix>] <result-repo>
#   --dry-run         print the create commands; pass --dry-run to Band, create nothing
#   --prefix <p>      prepend <p> to each seat's session and @handle only; display names
#                     stay unprefixed so mandates/<name>.md still matches the seat
#   <result-repo>     absolute path to the result repository, used as every seat's --cwd
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
MANDATES_DIR="$SCRIPT_DIR/../mandates"

usage() {
  echo "Usage: $0 [--dry-run] [--prefix <handle-prefix>] <absolute-result-repo>" >&2
}

DRY=0
PREFIX=""
RESULT_REPO=""
while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1; shift ;;
    --prefix)
      [ $# -ge 2 ] || { echo "Stop: --prefix needs a value." >&2; usage; exit 2; }
      PREFIX=$2; shift 2 ;;
    --prefix=*) PREFIX=${1#*=}; shift ;;
    -h|--help) usage; exit 0 ;;
    -*)
      echo "Stop: unknown option: $1" >&2; usage; exit 2 ;;
    *)
      [ -z "$RESULT_REPO" ] || { echo "Stop: give one result-repo path." >&2; usage; exit 2; }
      RESULT_REPO=$1; shift ;;
  esac
done

[ -n "$RESULT_REPO" ] || { echo "Stop: give the absolute result-repo path." >&2; usage; exit 2; }
case "$RESULT_REPO" in
  /*) ;;
  *) echo "Stop: result-repo path must be absolute: $RESULT_REPO" >&2; exit 2 ;;
esac
if [ -e "$RESULT_REPO" ] && [ ! -d "$RESULT_REPO" ]; then
  echo "Stop: result-repo path is not a directory: $RESULT_REPO" >&2; exit 2
fi
if [ "$DRY" -eq 0 ] && [ ! -d "$RESULT_REPO" ]; then
  echo "Stop: result-repo directory does not exist: $RESULT_REPO" >&2; exit 2
fi

if [ -n "$PREFIX" ]; then
  case "$PREFIX" in
    *[!A-Za-z0-9_-]*)
      echo "Stop: prefix may contain only letters, digits, '_' and '-': $PREFIX" >&2
      exit 2 ;;
  esac
  echo "Warning: prefix '$PREFIX' applies to session names and @handles only; display" >&2
  echo "  names stay unprefixed (Architect, Builder, Innovator, Challenger). Gate 1" >&2
  echo "  matches each room seat name against mandates/<name>.md, so a prefixed display" >&2
  echo "  name such as '${PREFIX}Architect' would fail gate 1 against mandates/architect.md." >&2
  echo "  The mandates address @architect, @builder, @innovator and @challenger; with a" >&2
  echo "  prefix the room handles are @${PREFIX}architect and so on." >&2
fi

[ -d "$MANDATES_DIR" ] || { echo "Stop: mandates folder not found: $MANDATES_DIR" >&2; exit 1; }
shopt -s nullglob
mandates=("$MANDATES_DIR"/*.md)
shopt -u nullglob
[ ${#mandates[@]} -gt 0 ] || { echo "Stop: no mandates found in $MANDATES_DIR" >&2; exit 1; }

field() {
  local line
  line=$(grep -m1 -E "^$2:[[:space:]]*" "$1" || true)
  line=${line#*:}
  line=$(printf '%s' "$line" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')
  printf '%s' "$line"
}

stems=()
names=()
transports=()
models=()
efforts=()
files=()

for f in "${mandates[@]}"; do
  stem=$(basename "$f" .md)
  name=${stem^}
  harness=$(field "$f" Harness)
  model=$(field "$f" Model)
  effort=$(field "$f" Effort)
  [ -n "$harness" ] || { echo "Stop: $f has no Harness: header line." >&2; exit 1; }
  [ -n "$model" ] || { echo "Stop: $f has no Model: header line." >&2; exit 1; }
  case "$harness" in
    OpenCode) transport="opencode" ;;
    "Claude Code") transport="claude-code-cli" ;;
    *) echo "Stop: $f names unsupported harness '$harness' (expected OpenCode or Claude Code)." >&2; exit 1 ;;
  esac
  stems+=("$stem")
  names+=("$name")
  transports+=("$transport")
  models+=("$model")
  efforts+=("$effort")
  files+=("$f")
done

if ! LIST=$(band list); then
  echo "Stop: 'band list' failed; is Band running and signed in?" >&2
  exit 1
fi
for i in "${!stems[@]}"; do
  slug=${stems[$i]}
  name=${names[$i]}
  handle="$PREFIX$slug"
  if grep -Eq "(^|[[:space:]@])([^[:space:]]*/)?$handle([[:space:]]|$)" <<<"$LIST" \
    || grep -Eq "(^|[[:space:]])$name([[:space:]]|$)" <<<"$LIST"; then
    echo "Stop: a seat for $name ($handle) already exists. Remove it or use another --prefix." >&2
    exit 1
  fi
done

for i in "${!stems[@]}"; do
  slug=${stems[$i]}
  name=${names[$i]}
  transport=${transports[$i]}
  model=${models[$i]}
  effort=${efforts[$i]}
  mandate=${files[$i]}
  session="$PREFIX$slug"
  handle="$PREFIX$slug"

  cmd=(band agent create --session "$session" --name "$name" --handle "$handle"
    --cwd "$RESULT_REPO" --description "$name seat, Dark Factory"
    --transport "$transport" --runtime-model "$model")
  [ -z "$effort" ] || cmd+=(--runtime-effort "$effort")
  if [ "$transport" = claude-code-cli ]; then
    cmd+=(--claude-permission-mode auto --claude-context-mode local_config
      --runtime-auth subscription --claude-strict-mcp-config)
  fi
  if [ "$DRY" -eq 1 ]; then
    # Band does not accept an instructions file in a dry run.
    cmd+=(--dry-run)
  else
    cmd+=(--instructions-file "$mandate")
  fi
  cmd+=(--json)

  printf 'create:'
  printf ' %q' "${cmd[@]}"
  printf '\n'
  "${cmd[@]}"
  if [ "$DRY" -eq 0 ]; then
    band agent skills none --session "$session"
  fi
  echo "ok: $session"
done

[ "$DRY" -eq 1 ] || band list
