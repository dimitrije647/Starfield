# RUNBOOK — submitted run

**Dev-only.** This file is for the operators. Never copy it to the result repository or
to the seats' workspace: anything a seat can load becomes standing instructions outside
the room. (Guide: Build and check each stage)

The official rules are in `starfield-buildathon-2026/docs/participant-guide.md` ("the
guide" below); they win over this file. Deadline: **2026-12-21 17:00 UTC (18:00 CET)**,
confirmed on the event page (the guide itself does not state the date). The **cut** is
**Mon 2026-12-21 14:00 CET** (issue #13).

All commands below use the container option from `box/README.md` (`box/box.sh`). If you
use the separate-`factory`-user setup instead, follow `HANDOVER.md` steps 1–5 and use
`~/dark-factory` as the workspace; the rest of the checklist is the same.

Run all **host** commands in one terminal, from this repository root. Replace the two
quoted values once:

```bash
export RESULT_REPO_URL='https://github.com/OWNER/REPO.git'
export BAND_HANDLE='your-band-handle-without-at'
export WORKSPACE_HOST="$HOME/factory-home/dark-factory"
export RESULT_HOST="$WORKSPACE_HOST/band-work/result"
```

The seats see the same result repository inside the box as
`/home/factory/dark-factory/band-work/result`. Keep that absolute path in every seat and
dispatch setting. (Guide: Prepare; The repository you submit)

## Before the T-60 checklist: host and box

One-time host setup. Band Desktop and sign-ins are human steps; the box has no browser,
so use `box/box.sh urls` for links and open them on the host. (Guide: Prepare;
`box/README.md`)

```bash
box/box.sh build
box/box.sh up
box/box.sh setup "$BAND_HANDLE"
box/box.sh gui
box/box.sh urls
```

Sign in by hand:

1. In the Band Desktop window opened by `box/box.sh gui`, sign in to Band. The CLI is
   refused inside the box. (unverified: exact Band sign-in dialog is not in the
   sources.)
2. In `box/box.sh shell`, run `opencode auth login` for OpenCode Go, because all four
   submitted mandates name `opencode-go/deepseek-v4.1-flash`. (Guide: The repository
   you submit; `box/README.md`.)

All four seats run `opencode-go/deepseek-v4.1-flash` on OpenCode Go (hosted) at high
effort. Make `factory/mandates/` and `factory/FACTORY.md` match whatever the run
actually uses. Each mandate must start with the harness, exact model id, provider and
effort the seat actually runs. (Guide: The repository you submit; `HANDOVER.md`,
"The factory".)

## 1. Reset — T-60 min

Start with saved and shared memory empty; no global `CLAUDE.md`, `AGENTS.md`, or loaded
skills; a fresh room; and a fresh result repository. (Guide: Build and check each stage;
The repository you submit)

Stop the box, clean the seats' home, and rebuild a clean workspace:

```bash
box/box.sh down
box/box.sh up
box/box.sh shell
```

Inside the box shell, clear OpenCode's state. Delete the state, database and memory
so no prior sessions remain (`opencode.db`, `opencode.db-wal`, `opencode.db-shm`,
`log/`, `repos/`, `shell/`, `snapshot/`, observed in the `#33` rehearsal), but keep
`~/.local/share/opencode/auth.json` so the OpenCode Go sign-in survives. Deleting the
whole directory also deletes that sign-in; if `auth.json` is missing, sign in again
below.

```bash
rm -rf ~/dark-factory ~/dark-factory-operator
oc_state="$HOME/.local/share/opencode"
if [ -f "$oc_state/auth.json" ]; then
  find "$oc_state" -mindepth 1 -maxdepth 1 ! -name auth.json -exec rm -rf -- {} +
else
  rm -rf "$oc_state"
fi
opencode auth list || echo "no OpenCode credential survived; sign in again after setup"
ls -la ~
ls -la "$oc_state" 2>/dev/null || true
exit
```

Recreate the clean workspace/kickoff checkout and its Python venv, then remove the
practice operator files that `setup` writes into the seats' home:

```bash
box/box.sh setup "$BAND_HANDLE"
box/box.sh shell
rm -rf ~/dark-factory-operator
```

Still inside the box shell, verify the OpenCode Go sign-in survived the reset:

```bash
opencode auth list
```

If no OpenCode Go credential is listed, sign in again:

```bash
opencode auth login
```

Still inside the box shell, verify there is no `CLAUDE.md`, `AGENTS.md`, or `skills`
directory in the seats' home or any parent of their working directory, that the
practice clone is not present, and that the box has no unrelated containers:

```bash
for d in /home/factory/dark-factory/band-work/result \
         /home/factory/dark-factory/band-work \
         /home/factory/dark-factory /home/factory /home /; do
  for f in CLAUDE.md AGENTS.md; do
    [ ! -e "$d/$f" ] || echo "FOUND: $d/$f"
  done
  [ ! -e "$d/skills" ] || echo "FOUND: $d/skills"
done
find /home/factory -maxdepth 5 \( -name AGENTS.md -o -name CLAUDE.md -o -type d -name skills \) -print
test ! -e /home/factory/starfield && echo "no dev clone in box"
docker ps -a
exit
```

The first two commands must print nothing. `docker ps -a` must list no unrelated
containers (HANDOVER preflight).

## 2. Result repository

Create a new **empty public** GitHub repository for the submission. Do not initialise it
with a README, `.gitignore` or licence: the seats' history starts it. Record its URL and
the local absolute path in the shared-resources issue (#2). (Guide: The repository you
submit; issue #19)

Click path on GitHub: **New repository** → owner and name chosen in #19 → **Public** →
leave **Add a README**, **Add .gitignore** and **Choose a license** off → **Create
repository** → copy the repository URL into `RESULT_REPO_URL` above.

On the host, initialise the result repository at the absolute path the seats can see
and add the remote without any credentials in it:

```bash
mkdir -p "$RESULT_HOST/stage-1" "$WORKSPACE_HOST/band-work/checks"
git -C "$RESULT_HOST" init -b main
git -C "$RESULT_HOST" config user.name "Your Name"
git -C "$RESULT_HOST" config user.email you@example.test
git -C "$RESULT_HOST" remote add origin "$RESULT_REPO_URL"
git -C "$RESULT_HOST" remote -v
```

Keep credentials out of the result repository and its history. The seats get no push
credentials; the human pushes from the host after the run. (Guide: Prepare; Agent
Teamwork evidence; `box/README.md`.)

The guide also says to configure Git names and emails for each seat. The box shares one
Linux user. Seats committing under their own author names was verified in the toy
practice run (`#4`, 2026-12-20; `#4` remains open for the full toy run, but its
recorded stage-1 commits were under `builder` and `challenger`); in the `#33` dress
rehearsal the seats had to override Band's `--git-author-name` with per-commit
`git -c user.name=...`. The mandates require each seat to commit under its own seat
author name, so confirm after the first commits with
`git -C "$RESULT_HOST" log --format='%h %an <%ae>'` (also checked at the +1 h
checkpoint and before submission). A shared-user command that sets this automatically
is not documented in the sources. (Guide: Prepare; The repository you submit; `#4`;
`#33`.)

## 3. Pre-dispatch checklist

Complete this checklist before the single dispatch. These are operator checks; do not
send the results or any follow-up instructions into the submitted room.

- [ ] New room and result repository; no practice room, reused repo, or prior agent
  memory. Confirm OpenCode state reset and no repo/global instructions are loaded.
- [ ] Four configured seat identities are exactly Architect, Builder, Innovator and
  Challenger, with the handles `architect`, `builder`, `innovator`, `challenger`.
  Remove ALL stale remote seats from the Band account before creating the new four,
  not only seats with colliding handles: the `#33` rehearsal hit the account's
  remote-agent limit and old `arch-*` seats had to be removed. If seat creation hits
  that limit, remove old seats and retry. Verify real reciprocal mentions in a
  separate test room, not the submitted room (verified in `#3` and `#4`; `#4` remains
  open for the full toy run).
- [ ] Each mandate header matches the actual harness, model, provider and effort.
  Current decision in `#34` (2026-12-20): all four seats run
  `opencode-go/deepseek-v4.1-flash` on OpenCode Go (hosted) at high effort.
- [ ] OpenCode Go quota headroom and account exclusivity: the `#33` dress rehearsal's
  final token DB snapshot measured 451,445,698 tokens over 1.767 h (255.5 Mtok/h
  whole run, ~351 Mtok/h peak interval). The only dashboard readings were 11.9 min
  apart early on (20:05:56Z → 20:17:48Z, when the rate was ~179M tokens/h): weekly
  +5.1 pts/h, rolling +12.7 pts/h, monthly +2.5 pts/h; these are upper bounds
  because the interval also included other agents on the same account, and no later
  dashboard reading was captured. Linear scaling of the first reading to the observed
  255–351 Mtok/h would consume roughly 95–130% of the weekly window over 13 h.
  Capacity is therefore unverified: start after the 01:00 CET weekly reset, keep
  other agents and Paseo workers off the same OpenCode Go account during the run,
  and check rolling/weekly usage at the stage-2 point because later stages burn more.
  A fallback provider is optional, not required (`#34`).
- [ ] Docker daemon is running; build the box, prebuild the harness runner image in
  the box's Docker (an isolated check/probe does this), and confirm Chromium works for
  a browser check in isolated mode.
- [ ] Check available host and box memory and disk space; confirm Band and model
  authentication without placing credentials in a repository or command history.
- [ ] Kickoff checkout, Python 3.12+ virtual environment, harness dependencies and
  stage specifications are present. The full specification set is available at
  kickoff, but give seats only the current stage's material when it starts.
- [ ] Submission scripts and usage/cost tooling are present and their documented
  prerequisites are met. OpenCode-only `usage.json` handling is on `main` (`#38` / `#42`);
  verify the exact `harness usage` output, `assemble_submission.sh` and
  `preflight_submit.sh` on the target Linux box before claiming submission readiness.

## 4. Seats

Create the four submitted seats with the seat script for the submitted run, passing the
absolute result-repository path as its argument:

```bash
box/box.sh factory-seats --dry-run /home/factory/dark-factory/band-work/result
box/box.sh factory-seats /home/factory/dark-factory/band-work/result
```

`factory-seats` copies only the seat script and mandates into the box and invokes
`factory/scripts/create_seats.sh` (flags: `[--dry-run] [--prefix <p>]
<absolute-result-repo>`); `--dry-run` prints the proposed creates. It sends no messages.
Use the unprefixed seat names/handles `architect`, `builder`, `innovator`,
`challenger` so every seat name matches its mandate file (`mandates/architect.md`, …);
a prefix such as `arch-` risks gate 1. Remove ALL stale remote seats from the Band
account first, not only colliding handles; if creation hits the Band account's
remote-agent limit (as happened in the `#33` rehearsal, where old `arch-*` seats had
to be removed), remove old seats and retry. Verified in `#3` (closed): `box/box.sh`
build/up/setup/seats and the harness probe `claimed stage: 4` in host and isolated
mode (`box/README.md`). `#9`'s 2026-12-20 preparation on the operator's laptop box
exercised `box/box.sh factory-seats` with the unprefixed names/handles on OpenCode Go;
that was preparation, not the submitted run. On the run machine, follow this section
from the start: remove ALL stale remote seats (including any leftover practice or
preparation seats), create the four seats for this run, and verify mandate loading and
reciprocal mentions. Do not assume seats from an earlier preparation match the frozen
mandates or belong to the submitted run. (Guide: The repository you submit;
`factory/README.md` Step 2.)

Band CLI note: in the `#33` rehearsal, `band ...` inside a non-interactive
`docker exec ... bash -lc '<command>'` refused or exited non-zero unless `; true` was
appended. When checking seat activity or stopping seats that way from the host, append
it, for example `docker exec -u factory dark-factory bash -lc 'band list; true'`.
Interactive `box/box.sh shell` does not need the workaround.

Reconfirm the `@handle` exchange in a **separate test room**:

1. In Band Desktop, create a new test room and add all four seats.
2. Send a direct message from one seat to another using the literal `@handle` from
   Band's mention picker, and have the other reply by `@handle`.
3. Repeat in the other direction and confirm every seat can reply.

Real `@[[id]]` mentions and replies in both directions are verified in the box test
room (`#3`, closed) and in the toy practice stage-1 run (`#4`, 2026-12-20; `#4`
remains open because that toy run stopped on the free-model HTTP 429 before stage 1
was frozen). The guide states the requirement in Four gates, Prepare, and Build and
check each stage; the exact Band UI click path is not recorded in the sources.

## 5. Room and dispatch

Fill in the **all-stages-at-once** dispatch from `factory/DISPATCH.md` before opening the
real room, and save it to a file on the host. This command extracts that block and
replaces its placeholders for the Exposure track:

```bash
export WORKSPACE=/home/factory/dark-factory
export KICKOFF="$WORKSPACE/starfield-buildathon-2026"
export TRACK=exposure
export SPECS="$KICKOFF/challenges/$TRACK/spec"
{
  awk '/^## All-stages-at-once dispatch/{found=1} found' factory/DISPATCH.md
} | sed -n '/^--- BEGIN ---$/,/^--- END ---$/{/^--- /d;p}' \
  | sed -e "s#<WORKSPACE>#$WORKSPACE#g" \
        -e "s#<KICKOFF>#$KICKOFF#g" \
        -e "s#<TRACK>#$TRACK#g" \
        -e "s#<SPECS>#$SPECS#g" \
  > "$HOME/dispatch-exposure-all.txt"
if [ ! -s "$HOME/dispatch-exposure-all.txt" ]; then
  echo "ERROR: dispatch extraction is empty; check the heading in factory/DISPATCH.md" >&2
  false
elif grep -nE '<(WORKSPACE|KICKOFF|TRACK|SPECS)>' "$HOME/dispatch-exposure-all.txt"; then
  echo "ERROR: unreplaced placeholders shown above" >&2
  false
else
  echo "ok: extracted dispatch; only the literal <N> stage placeholders remain"
fi
cat "$HOME/dispatch-exposure-all.txt"
```

The check must print `ok:` and find none of the four substituted placeholders; an
empty extraction fails. The literal `<N>` placeholders (`For each stage <N>`,
`--stage <N>`, `s<N>-NN`) are intentionally left for the seats — do not flag them (the
`#33` rehearsal's `<[A-Z]` check did so falsely). The dispatch carries the only human
input for the whole run: no design hints, verdicts, or later-stage material. (Guide:
Build and check each stage; `factory/DISPATCH.md`.)

Now create a **new** room in Band Desktop and add all four seats before the first
handoff. Do not reuse the test room or a practice room. (Guide: Build and check each
stage; Agent Teamwork evidence; `factory/README.md` Step 7.) The exact Band UI click
path for creating a room and adding seats is not recorded in the sources; rooms were
created in Band Desktop in `#3` and `#4`.

## 6. Dispatch once, then watch only

In the new room, paste the complete contents of `~/dispatch-exposure-all.txt` and send
it **once**:

1. Delete the typed `@architect` at the start and re-insert the Architect seat from
   Band's `@` mention picker so it is a real mention. (Guide: Build and check each
   stage; `factory/DISPATCH.md`; `HANDOVER.md` Step 6.)
2. Send the message once. Do not send a second dispatch or any follow-up. (Guide: Build
   and check each stage: a "looks good, continue" is steering, and dispatching the same
   stage twice is a rerun.)
3. After that, watch only. Send no messages, give no approvals, confirmations,
   clarifications, hints, or verdicts, and do not answer questions from seats. If the
   band cannot proceed, the coordinator records the blocker as the stage outcome.
   (Guide: Build and check each stage; `factory/DISPATCH.md`.)

Watch for the real room log to show at least two seats addressing each other by
`@handle` with a reply in each direction; this is gate 2. (Guide: Four gates; Agent
Teamwork evidence; Check and submit.)

### Read-only factory observer

Issue #37's read-only observer is `factory/scripts/watch_run.sh` (merged in `#41`),
taking `<result-repo> <checks-dir>` and optional `--idle-min 30`, `--interval 120`
(seconds), and `--box`. Example:

```bash
factory/scripts/watch_run.sh "$RESULT_HOST" "$WORKSPACE_HOST/band-work/checks" \
  --idle-min 30 --interval 120
```

It reports recent commits/authors, stage folders, frozen tags (`Frozen tags:`), the
latest check report with its `claimed stage`/`state`, and whether new commits or check
results appeared. An idle alert means only that the observer saw no such change for
the configured interval; it is informational, not proof of failure. Confirm status
from the recorded repo/check evidence only. The optional `--box` process inspection
and notification behavior require verification on the target Linux box; do not treat
them as verified here. The observer is read-only and must not message or intervene in
the Band room.

At checkpoints, check frozen tags with `git -C "$RESULT_HOST" tag -l
'stage-*-frozen'` (or the observer's `Frozen tags:` line). In the `#33` dress
rehearsal the band froze stage-1 and copied it to stage-2 without creating the
required `stage-1-frozen` tag. If a required `stage-<N>-frozen` tag is missing, record
it as a finding in `FACTORY.md`; do not send anything into the room or modify
`stage-*/`.

## 7. Timeline and cut — Mon 14:00 CET

Issue #22's proposed schedule; the actual start time and deadline remain subject to
confirmation in `#18`. The 08:00 and 12:00 observations are read-only and must not send
messages or otherwise steer the submitted room.

- **~01:00 CET — dispatch once.** Start after the OpenCode Go weekly quota reset and
  confirm no other agents or Paseo workers are using the same Go account (`#34`).
- **+1 h (~02:00) — first commit and seat identities.** Confirm commits exist and are
  under the four seat author names, not the shared Linux user or host config. In the
  `#33` rehearsal seats had to override Band's `--git-author-name` with
  `git -c user.name=...`; the toy run (`#4`) committed under seat names `builder` and
  `challenger`. Every seat must commit under its own seat author name.
- **+3 h (~04:00) — stage-1 claimed and frozen.** Check the observer's `Frozen tags:`
  line or `git tag`; `stage-1-frozen` must exist when stage 1 is frozen. If a folder
  is frozen or copied forward without its `stage-<N>-frozen` tag (as happened for
  stage 1 in the `#33` rehearsal), record the missing tag as a finding in `FACTORY.md`
  — do not message the room or edit `stage-*/`.
- **08:00 and 12:00 — read-only human look.** Use `watch_run.sh` if available (or read
  commits/checks directly): commits/authors, stage folders, frozen tags, latest check
  report. At the stage-2 point check OpenCode Go rolling quota usage (`#34`: later
  stages burn more). Record findings in `FACTORY.md`; send nothing to the room.
- **14:00 — cut** per §9.

Run these read-only checks at the +1 h and +3 h checkpoints (and at 08:00/12:00):

```bash
git -C "$RESULT_HOST" log --format='%h %an <%ae>'
git -C "$RESULT_HOST" tag -l 'stage-*-frozen'
```

## 8. Abort and fresh-run policy (confirmed 2026-12-20; `#49`)

The participant guide treats reruns until a passing result as an autonomy failure.
Do not restart a run for a poor result, slow progress, or a failed stage. A fresh run
may be considered only when a fixable factory or infrastructure defect invalidates
the run, and only after the defect is corrected; it requires a fresh room, result
repository and empty agent memory. Cutoff: abort only if stage 1 is not frozen by
05:30 CET, permit at most one fresh dispatch by 06:00 CET, and never abort once
stage 1 is frozen. Mark the abandoned run as practice and never submit it. These
timing defaults from `#36` were confirmed in PR review on 2026-12-20. Decision for
`#49`: the human operator running the submission decides whether to invoke the
abort/fresh-run policy and whether a defect qualifies, before dispatch or at the
05:30 CET cutoff; at most one fresh dispatch by 06:00 CET is allowed.

For quota exhaustion, agent inactivity, infrastructure failure, repeated stage
failure, or insufficient remaining time: do not intervene in the active room. Record
the observable blocker, let the run reach its documented outcome/cut, and do not
reroll for luck. The fresh-run policy may be used only for a corrected, fixable
factory or infrastructure defect and only within the cutoff above. No human
intervention or message may steer active seats; the only permitted operator actions
while the room is active are read-only observation (§6, §7) and the documented
stop/cut procedure (§9).

## 9. Cut procedure

At **Mon 2026-12-21 14:00 CET**, stop the seats whatever state they are in. Do not send
them a wrap-up message; that would be additional human input. (Issue #13; Guide: Build
and check each stage.)

In the box setup, stop the box from the host:

```bash
box/box.sh down
```

`box/box.sh down` keeps the home and Docker data. If you stop seats individually from
the host with a non-interactive `docker exec ... bash -lc '<band command>'`, append
`; true` (see §4; `#33` rehearsal). (If you use the native separate-user setup, stop
Band Desktop/the seats by hand; unverified: no source command.) Do **not** edit or
delete anything under `stage-*/`: an empty or half-finished folder costs nothing, and
the code under `stage-N/` must be left to the band. (Guide: The repository you submit;
Agent Teamwork evidence.)

Record what happened for `FACTORY.md`: the stage reached, whether each frozen stage
has its `stage-<N>-frozen` tag (check `git -C "$RESULT_HOST" tag -l 'stage-*-frozen'`;
record a missing tag as a finding, do not intervene in the room), harness verdict
lines, any blocker, and the final report/commit facts, without touching `stage-*/`.
(Guide: Check and submit; Before you submit; The repository you submit.)

## 10. After the run

### 10.1 Download the room log

Download the full session from the Band console in the host browser; nothing in the box
is needed for this (`box/README.md`):

1. In Band Desktop, open the room you worked in, click the `⋮` menu at the top right of
   the room, and choose **Open in Band**. The room opens in the Band console under
   **Sessions**.
2. In the console, click the room's `⋮` menu at the top right, then **Download** →
   **Download full session**. Do not use **Download filtered**.
3. Save it **unchanged** as `room.json` at the root of the result repository. Band names
   the file after the room, for example `Exposure.json`. Replace the example filename
   with the actual download name:

```bash
mv "$HOME/Downloads/Exposure.json" "$RESULT_HOST/room.json"
git -C "$RESULT_HOST" status --short
```

One room was used for the whole run, so commit `room.json`; use one `room-N.json` per
room only if each stage had its own room, with no `room.json` as well. (Guide: Record the
room.)

Read `room.json` before committing. Nothing redacts it; `harness check` scans for
credential shapes, but if you find a private value, rotate the credential and replace the
value in `room.json` with `[REDACTED]`. (Guide: Record the room; Before you submit.)

### 10.2 Generate `usage.json`

Run `harness usage` inside the box, against the seats' home only, so the operator's dev
sessions on the host are excluded. It prints the sessions it counted:

```bash
box/box.sh shell
cd /home/factory/dark-factory/starfield-buildathon-2026
.venv/bin/python -m harness usage /home/factory/dark-factory \
  --home /home/factory/.claude \
  --out /home/factory/dark-factory/band-work/result/usage.json
exit
```

If the counted list includes a session that touched the workspace but was not a seat's,
rerun the same command adding `--exclude <session-id-or-name-fragment>` for that session.
(Guide: The repository you submit.) `usage.json` covers only Claude Code and Codex
sessions, and no seat runs either, so it will contain no seat sessions. Record every
seat's model, provider, tokens, time and spend by hand in `FACTORY.md`.

### 10.3 Costs and factory documents

Run the cost tool for per-seat tokens, time and spend, and use it plus the room facts to
finish the documents:

```bash
python3 -I factory/scripts/seat_costs.py --help
```

Use its documented flags; it reads the seats' OpenCode store and `usage.json`, and can
take `--prices` and `--room "$RESULT_HOST/room.json"`. The script requires explicit
seat/session mapping to attribute shared-home OpenCode sessions; do not infer missing
usage, tokens or cost.

On the host, fill in `factory/README.md` (team name/members and track) and
`factory/FACTORY.md` (the measured cost/time table, OpenCode seats, practice
observations, final report and no remaining task markers or placeholders). Write them
yourself; the assemble script checks `README.md` and `FACTORY.md` for task markers and
placeholders before reporting readiness.

(Guide: Check and submit; Before you submit; The repository you submit.)

### 10.4 Assemble and check the result repository

Run the assemble script against the result repository; it copies README, FACTORY and
mandates, never touches `stage-*/`, checks `room.json`/`usage.json`, rejects placeholders,
runs gitleaks, runs `harness check`, and prints the git commands for you to run:

```bash
factory/scripts/assemble_submission.sh "$RESULT_HOST"
```

Fix anything it reports. Then run the guide's offline check directly as well:

```bash
cd starfield-buildathon-2026
.venv/bin/python -m harness check "$RESULT_HOST" --track exposure
cd ..
```

`harness check` validates layout, gate 1 mandates, gate 2 `@handle` evidence, gate 4
generic mandates, and credential shapes; it builds nothing. (Guide: Check and submit;
Four gates.) You can also run the mandate checker with the room download:

```bash
factory/scripts/check_mandates.sh "$RESULT_HOST/room.json"
```

### 10.5 Commit and push without rewriting history

Run the `git add`/`git commit`/`git push` commands printed by `assemble_submission.sh`,
or these exact commands from the host. Do not amend, rebase, squash, or force-push; push
the seats' commits exactly as the band made them. Leave code under `stage-*/` to the
band. (Guide: Agent Teamwork evidence; Check and submit.)

```bash
cd "$RESULT_HOST"
git status
git add room.json usage.json README.md FACTORY.md mandates
git commit -m "Assemble submission"
git push -u origin main
cd -
```

The seats had no push credentials, so this host push publishes the history the band
made. (Guide: Agent Teamwork evidence; Prepare.)

### 10.6 Fresh-clone preflight

Run the fresh-clone preflight script with `--isolated` and the published repository URL:

```bash
factory/scripts/preflight_submit.sh "$RESULT_REPO_URL" --isolated
```

It clones into a new temporary directory, runs `harness check`, fails on gitlinks,
nested `.git`, symlinks or `.gitmodules`, summarises the room, and with `--isolated` runs
`harness run --track exposure --repo <clone> --all --mode isolated` with a fresh `--out`.
(Guide: Before you submit; Check and submit.)

The guide's equivalent manual fresh-clone commands are:

```bash
CLONE="$(mktemp -d /tmp/starfield-submit.XXXXXX)"
git clone "$RESULT_REPO_URL" "$CLONE"
cd starfield-buildathon-2026
.venv/bin/python -m harness check "$CLONE" --track exposure
.venv/bin/python -m harness run --track exposure --repo "$CLONE" \
  --all --mode isolated --out "${CLONE}-isolated"
cd ..
```

Each folder must claim its stage in the `--all` run; a folder counts only if every
earlier folder counts too. (Guide: The repository you submit; Before you submit.)

### 10.7 Before you submit checklist

Work through the guide's fresh-clone checks before submitting:

1. Follow each committed stage folder's `RUN.md` by hand in a clean environment, then
   use the UI in a browser. No offline check covers this; for `stage-1/` it is gate 3.
   Read the file first with `cat "$CLONE/stage-1/RUN.md"` (replace the stage number for
   each folder you completed). (Guide: Before you submit item 3.)
2. Read `room.json` and confirm the reciprocal `@handle` exchange between two seats is
   really there, and confirm no history was rewritten with
   `git -C "$CLONE" log --format='%h %an <%ae> %s'`. Confirm the commits carry the four
   seats' own author names, not the shared Linux user:
   `git -C "$RESULT_HOST" log --format='%h %an <%ae>'` (also checked at the +1 h
   checkpoint; the `#33` rehearsal seats overrode Band's `--git-author-name` with
   `git -c user.name=...`). Also check `git -C "$CLONE" tag -l 'stage-*-frozen'` for
   every frozen stage and record any missing `stage-<N>-frozen` tag as a finding in
   `FACTORY.md`. (Guide: Before you submit item 4; Agent Teamwork evidence; `#4`;
   `#33`.)
3. Confirm `README.md` and `FACTORY.md` have no placeholders. (Guide: Before you submit
   item 5.)
4. Re-read every mandate and confirm a team building something else could use it:
   nothing naming track endpoints, fields, error codes or test ids. Run
   `factory/scripts/check_mandates.sh "$CLONE/room.json"`. (Guide: Before you submit
   item 6; Your mandates must be generic.)
5. Skim the repository for private values that automatic redaction would not recognise;
   if you find a credential, rotate it. (Guide: Before you submit item 7.)

## 11. Submit

Send the repository URL, the presentation, and the video to the event lead through the
submission channel announced for this event. Keep the receipt. The organizer records the
judged commit at the deadline. (Guide: Check and submit; Before you submit item 8;
Eligibility.)

The video must show the factory working: the room, a handoff between seats, and the
result it produced; a slideshow about the factory is not the same. (Guide: Eligibility.)
The exact submission portal/channel and receipt format are **unverified**: the guide
refers to the channel announced for the event and the sources do not name it.
