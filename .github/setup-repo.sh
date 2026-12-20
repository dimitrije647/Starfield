#!/usr/bin/env bash
# One-time GitHub setup for this repository: labels, then branch protection.
# Safe to run again. Branch protection needs admin rights on the repository.
# Usage: .github/setup-repo.sh [owner/repo]
set -euo pipefail
REPO=${1:-dimitrije647/Starfield}

label() { gh label create "$1" --repo "$REPO" --color "$2" --description "$3" --force >/dev/null && echo "label $1"; }
label agent-ready      0e8a16 "Well specified; any agent may take it if unassigned"
label human-only       d93f0b "Needs Band, sign-ins, harness runs or a decision"
label shared-resource  5319e7 "Who holds a shared account or machine"
label area:factory     c5def5 "factory/: mandates, FACTORY.md, dispatch"
label area:practice    c5def5 "practice/: toy kit and practice runs"
label area:box         c5def5 "box/: seat container"
label area:challenger  c5def5 "band-work/challenger and checks"
label area:repo        c5def5 "GitHub, CI and collaboration"

# main: PRs only, CI green, code owners approve their files, no force pushes or deletion.
gh api -X PUT "repos/$REPO/branches/main/protection" --input - <<'JSON' >/dev/null
{
  "required_status_checks": {"strict": false, "contexts": ["mandates", "shellcheck", "secrets"]},
  "enforce_admins": false,
  "required_pull_request_reviews": {"required_approving_review_count": 0, "require_code_owner_reviews": true},
  "restrictions": null,
  "allow_force_pushes": false,
  "allow_deletions": false
}
JSON
echo "protected main"

# practice-result is evidence: no force pushes or deletion, otherwise free.
gh api -X PUT "repos/$REPO/branches/practice-result/protection" --input - <<'JSON' >/dev/null
{
  "required_status_checks": null,
  "enforce_admins": false,
  "required_pull_request_reviews": null,
  "restrictions": null,
  "allow_force_pushes": false,
  "allow_deletions": false
}
JSON
echo "protected practice-result"
