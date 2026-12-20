#!/usr/bin/env bash
# Claim an agent-ready issue and open a worktree for it, safely when several agents race.
# Both people's agents may share a GitHub account, so the claim is a comment carrying a
# unique token; the earliest claim comment wins and later claimers back off.
# Usage: .github/take-issue.sh <issue> <slug> [agent-name]
#   e.g. .github/take-issue.sh 12 submission-tools "igor/claude-1"
set -euo pipefail
N=${1:?issue number}; SLUG=${2:?short-slug}; AGENT=${3:-${USER}@$(hostname)}
REPO=${REPO:-dimitrije647/Starfield}
ROOT=$(git rev-parse --show-toplevel)
WHO=$(gh api user --jq .login)

info=$(gh issue view "$N" -R "$REPO" --json state,labels,assignees \
  --jq '[.state, ([.labels[].name] | join(",")), ([.assignees[].login] | join(","))] | @tsv')
IFS=$'\t' read -r state labels assignees <<<"$info"
[ "$state" = OPEN ] || { echo "#$N is $state" >&2; exit 1; }
case ",$labels," in *,agent-ready,*) ;; *) echo "#$N is not agent-ready ($labels)" >&2; exit 1;; esac
[ -z "$assignees" ] || { echo "#$N is already taken by $assignees" >&2; exit 1; }

TOKEN="claim:$(date +%s)-$$-$RANDOM"
gh issue comment "$N" -R "$REPO" -b "$TOKEN by agent \`$AGENT\`" >/dev/null
sleep 3
first=$(gh api "repos/$REPO/issues/$N/comments" --paginate \
  --jq '[.[] | select(.body | startswith("claim:"))][0].body' | cut -d' ' -f1)
if [ "$first" != "$TOKEN" ]; then
  gh issue comment "$N" -R "$REPO" -b "Backing off; $AGENT lost the claim race." >/dev/null
  echo "#$N was claimed first by someone else" >&2; exit 1
fi
gh issue edit "$N" -R "$REPO" --add-assignee "$WHO" >/dev/null

PERSON=$(printf '%s' "$WHO" | tr '[:upper:]' '[:lower:]')
BRANCH="$PERSON/$N-$SLUG"; DIR="$(dirname "$ROOT")/starfield-$N"
git -C "$ROOT" fetch -q origin main
git -C "$ROOT" worktree add -q -b "$BRANCH" "$DIR" origin/main
echo "claimed #$N; work in $DIR on branch $BRANCH"
echo "when done: push the branch, then gh pr create -R $REPO with a body that follows"
echo "  .github/pull_request_template.md and starts with 'Closes #$N'"
