#!/usr/bin/env bash
# Read-only progress monitor for a factory result repository and harness checks.
set -uo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: watch_run.sh <result-repo> <checks-dir> [--idle-min 30] [--interval 120] [--box]
  --box       also report whether OpenCode processes are alive in BOX_NAME (default: dark-factory)
EOF
}

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  usage
  exit 0
fi

if [ "$#" -lt 2 ]; then
  usage
  exit 2
fi

REPO=$1
CHECKS=$2
shift 2
IDLE_MIN=30
INTERVAL=120
CHECK_BOX=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --idle-min|--interval)
      option=$1
      [ "$#" -ge 2 ] || { echo "error: $option needs a value" >&2; usage; exit 2; }
      value=$2
      case "$value" in ''|*[!0-9]*) echo "error: $option must be a positive integer" >&2; exit 2;; esac
      [ "$value" -gt 0 ] || { echo "error: $option must be greater than zero" >&2; exit 2; }
      if [ "$option" = --idle-min ]; then IDLE_MIN=$value; else INTERVAL=$value; fi
      shift 2
      ;;
    --box) CHECK_BOX=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "error: unknown option: $1" >&2; usage; exit 2 ;;
  esac
done

if [ ! -d "$REPO" ]; then
  echo "error: result repository directory not found: $REPO" >&2
  exit 2
fi
REPO=$(cd "$REPO" && pwd -P)
if [ ! -d "$CHECKS" ]; then
  echo "error: checks directory not found: $CHECKS" >&2
  exit 2
fi
CHECKS=$(cd "$CHECKS" && pwd -P)
if ! git -C "$REPO" rev-parse --git-dir >/dev/null 2>&1; then
  echo "error: not a Git repository: $REPO" >&2
  exit 2
fi

BOX_NAME=${BOX_NAME:-dark-factory}
IDLE_SECONDS=$((IDLE_MIN * 60))
STARTED=$(date +%s)
LAST_SIGNATURE=
ALERTED=0

newest_commit() {
  git -C "$REPO" log -1 --format='%H%x09%an%x09%ct' 2>/dev/null || true
}

newest_check_dir() {
  find "$CHECKS" -mindepth 1 -maxdepth 1 -type d -printf '%f\t%T@\n' 2>/dev/null \
    | sort -k2,2nr | head -n 1
}

check_signature() {
  find "$CHECKS" -mindepth 1 -maxdepth 1 -type d -printf '%f\n' 2>/dev/null | sort | tr '\n' ','
}

seed_last_activity() {
  local now=$1 best=0 commit stamp checkdir checkstamp t
  commit=$(newest_commit)
  if [ -n "$commit" ]; then
    IFS=$'\t' read -r _ _ stamp <<< "$commit"
    case "$stamp" in
      ''|*[!0-9]*) ;;
      *) if [ "$stamp" -gt "$best" ]; then best=$stamp; fi ;;
    esac
  fi
  checkdir=$(newest_check_dir)
  if [ -n "$checkdir" ]; then
    checkstamp=${checkdir#*$'\t'}
    t=$(awk -v t="$checkstamp" 'BEGIN {printf "%d", t}')
    if [ "$t" -gt "$best" ]; then best=$t; fi
  fi
  if [ "$best" -eq 0 ] || [ "$best" -gt "$now" ]; then best=$now; fi
  printf '%s\n' "$best"
}

LAST_ACTIVITY=$(seed_last_activity "$STARTED")

report_summary() {
  local report
  report=$(find "$CHECKS" -mindepth 2 -maxdepth 2 -type f -name report.json -printf '%T@\t%p\n' 2>/dev/null \
    | sort -k1,1nr | head -n 1 | cut -f2-)
  if [ -z "$report" ]; then
    echo 'Latest check: no report.json found'
    return
  fi
  if command -v python3 >/dev/null 2>&1; then
    python3 -I -c 'import json,sys; p=sys.argv[1];
try:
 d=json.load(open(p,encoding="utf-8"))
 if not isinstance(d, dict): raise ValueError("report is not a JSON object")
 print("Latest check: {} | claimed stage: {} | state: {}".format(p, d.get("claimed_stage", "unknown"), d.get("state", "unknown")))
except (OSError, ValueError) as e: print("Latest check: {} | incomplete or invalid report ({})".format(p, e))' "$report" 2>/dev/null || echo "Latest check: $report | report could not be read"
  else
    echo "Latest check: $report | python3 unavailable; report details not parsed"
  fi
}

show_snapshot() {
  local commit hash author stamp age refs stages counts checkdir checkstamp checkage now
  now=$(date +%s)
  commit=$(newest_commit)
  if [ -n "$commit" ]; then
    IFS=$'\t' read -r hash author stamp <<< "$commit"
    age=$(((now - stamp) / 60))
    printf 'Newest commit: %.12s by %s (%s min ago)\n' "$hash" "$author" "$age"
    counts=$(git -C "$REPO" log --format='%an' 2>/dev/null | sort | uniq -c | awk '{$1=$1; print}' | awk 'NR>1{printf ", "}{printf "%s",$0}')
    printf 'Commits per author: %s\n' "${counts:-none}"
  else
    echo 'Newest commit: none (empty repository)'
    echo 'Commits per author: none'
  fi

  stages=$(find "$REPO" -mindepth 1 -maxdepth 1 -type d -name 'stage-*' -printf '%f\n' 2>/dev/null | sort -V | awk 'NR>1{printf ", "}{printf "%s",$0}')
  printf 'Stage folders: %s\n' "${stages:-none}"
  refs=$(git -C "$REPO" for-each-ref --format='%(refname:short)' refs/tags 2>/dev/null \
    | awk '/^stage-[0-9]+-frozen$/ {printf "%s%s", sep, $0; sep=", "}')
  printf 'Frozen tags: %s\n' "${refs:-none}"
  checkdir=$(newest_check_dir)
  if [ -n "$checkdir" ]; then
    checkstamp=${checkdir#*$'\t'}
    checkage=$(awk -v now="$now" -v t="$checkstamp" 'BEGIN {printf "%d", (now-t)/60}')
    printf 'Newest checks directory: %s (%s min ago)\n' "${checkdir%%$'\t'*}" "$checkage"
  else
    echo 'Newest checks directory: none'
  fi
  report_summary
  if [ "$CHECK_BOX" -eq 1 ]; then
    if command -v docker >/dev/null 2>&1 && docker exec "$BOX_NAME" pgrep -af opencode >/dev/null 2>&1; then
      printf 'OpenCode in box %s: alive\n' "$BOX_NAME"
    else
      printf 'OpenCode in box %s: not detected (box stopped, unavailable, or process absent)\n' "$BOX_NAME"
    fi
  fi
}

send_alert() {
  local idle last_age stage report
  idle=$((( $(date +%s) - LAST_ACTIVITY ) / 60))
  last_age=unknown
  local commit stamp
  commit=$(newest_commit)
  if [ -n "$commit" ]; then
    IFS=$'\t' read -r _ _ stamp <<< "$commit"
    last_age=$((( $(date +%s) - stamp ) / 60))
  fi
  report=$(find "$CHECKS" -mindepth 2 -maxdepth 2 -type f -name report.json -printf '%T@\t%p\n' 2>/dev/null \
    | sort -k1,1nr | head -n 1 | cut -f2-)
  stage=unknown
  if [ -n "$report" ] && command -v python3 >/dev/null 2>&1; then
    stage=$(python3 -I -c 'import json,sys; d=json.load(open(sys.argv[1],encoding="utf-8")); print(d.get("claimed_stage", "unknown") if isinstance(d, dict) else "unknown")' "$report" 2>/dev/null || echo unknown)
  fi
  message="Idle ${idle} min, last commit ${last_age} min ago, stage ${stage}"
  printf '\aALERT: %s\n' "$message" >&2
  if command -v notify-send >/dev/null 2>&1; then
    notify-send "Factory run idle" "$message" || echo 'warning: desktop notification failed' >&2
  fi
  if [ -n "${WATCH_NTFY_URL:-}" ] && command -v curl >/dev/null 2>&1; then
    curl --fail --silent --show-error --max-time 10 -X POST --data-binary "$message" "$WATCH_NTFY_URL" >/dev/null \
      || echo 'warning: ntfy notification failed' >&2
  fi
}

while :; do
  printf '\n=== %s ===\n' "$(date -Is)"
  show_snapshot
  signature="$(newest_commit)|$(check_signature)"
  if [ -n "$LAST_SIGNATURE" ] && [ "$signature" != "$LAST_SIGNATURE" ]; then
    LAST_ACTIVITY=$(date +%s)
    ALERTED=0
    echo 'Progress: new commit or checks directory detected'
  elif [ -n "$LAST_SIGNATURE" ]; then
    echo 'Progress: no new commit or checks directory'
  else
    echo 'Progress: monitoring baseline recorded'
  fi
  LAST_SIGNATURE=$signature
  if [ "$(( $(date +%s) - LAST_ACTIVITY ))" -ge "$IDLE_SECONDS" ] && [ "$ALERTED" -eq 0 ]; then
    send_alert
    ALERTED=1
  fi
  sleep "$INTERVAL"
done
