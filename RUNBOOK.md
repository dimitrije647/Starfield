# RUNBOOK — submitted run

**Dev-only.** This file is for the operators. Never copy it to the result repository or
to the seats' workspace: anything a seat can load becomes standing instructions outside
the room. (Guide: Build and check each stage)

The official rules are in `starfield-buildathon-2026/docs/participant-guide.md` ("the
guide" below); they win over this file. Deadline noted in `HANDOVER.md`: **2026-12-21
18:00 CET**; confirm it on the event page (unverified: the guide does not state the
date). The **cut** is **Mon 2026-12-21 14:00 CET** (issue #13).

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
2. In `box/box.sh shell`, run `claude`, then `/login`, and choose the Claude
   subscription. (Guide: Prepare requires model-provider access; `box/README.md`.)
3. In `box/box.sh shell`, run `opencode auth login` for OpenCode Go, because the
   submitted mandates currently name `opencode-go/deepseek-v4.1-flash`. (Guide: The
   repository you submit; `box/README.md`.)

Decide the OpenCode model and provider before the run and make `factory/mandates/` and
`factory/FACTORY.md` match it. Each mandate must start with the harness, exact model id,
and effort the seat actually runs. (Guide: The repository you submit; `HANDOVER.md` open
item 2.)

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

Inside the box shell, clear Claude Code's saved project memory and OpenCode's state.
Delete memory, not sign-ins where you can; sign in again afterward if needed. The exact
paths are **unverified**: the sources name the memory rule but not every Claude Code
memory path.

```bash
rm -rf ~/dark-factory ~/dark-factory-operator
rm -rf ~/.claude/CLAUDE.md ~/.claude/projects ~/.claude/skills
rm -rf ~/.local/share/opencode
ls -la ~
exit
```

Recreate the clean workspace/kickoff checkout and its Python venv, then remove the
practice operator files that `setup` writes into the seats' home:

```bash
box/box.sh setup "$BAND_HANDLE"
box/box.sh shell
rm -rf ~/dark-factory-operator
```

Inside the box shell, redo any sign-in wiped above:

```bash
opencode auth login
```

If Claude Code asks for sign-in, run `claude`, then `/login`, and choose the
subscription. (Guide: Prepare; `box/README.md`.)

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
Linux user, so confirm before dispatch that each seat commits under its own identity
(the mandates require it, and `git log --format='%an <%ae>'` after the run must show
them). The exact per-seat Git configuration command is **unverified**: the sources give
the rule but no shared-user command. (Guide: Prepare; The repository you submit.)

## 3. Seats

Create the four submitted seats with the seat script for the submitted run, passing the
absolute result-repository path as its argument:

```bash
# TODO: #12 — factory/scripts/create_seats.sh does not exist yet.
factory/scripts/create_seats.sh --dry-run /home/factory/dark-factory/band-work/result
factory/scripts/create_seats.sh /home/factory/dark-factory/band-work/result
```

If #12 adds a `box/box.sh` wrapper, use the wrapper it documents. (TODO: #12.) The script
reads the mandate headers and sends no messages. Use the unprefixed seat names/handles
`architect`, `builder`, `innovator`, `challenger` so every seat name matches its mandate
file (`mandates/architect.md`, …); a prefix such as `arch-` risks gate 1. (Guide: The
repository you submit; `factory/README.md` Step 2.)

Reconfirm the `@handle` exchange in a **separate test room**:

1. In Band Desktop, create a new test room and add all four seats.
2. Send a direct message from one seat to another using the literal `@handle` from
   Band's mention picker, and have the other reply by `@handle`.
3. Repeat in the other direction and confirm every seat can reply.

(unverified: the sources give no Band UI command or click path for creating a room or
sending as a seat; the guide only states the requirement in Four gates, Prepare, and
Build and check each stage.)

## 4. Room and dispatch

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
! grep -n '<[A-Z]' "$HOME/dispatch-exposure-all.txt"
cat "$HOME/dispatch-exposure-all.txt"
```

`grep` must find no placeholder. The dispatch carries the only human input for the
whole run: no design hints, verdicts, or later-stage material. (Guide: Build and check
each stage; `factory/DISPATCH.md`.)

Now create a **new** room in Band Desktop and add all four seats before the first
handoff. Do not reuse the test room or a practice room. (Guide: Build and check each
stage; Agent Teamwork evidence; `factory/README.md` Step 7.) The exact Band UI steps for
creating a room and adding seats are **unverified**: the sources name the requirement
but no command or click path.

## 5. Dispatch once, then watch only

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

## 6. Cut rule — Mon 14:00 CET

At **Mon 2026-12-21 14:00 CET**, stop the seats whatever state they are in. Do not send
them a wrap-up message; that would be additional human input. (Issue #13; Guide: Build
and check each stage.)

In the box setup, stop the box from the host:

```bash
box/box.sh down
```

`box/box.sh down` keeps the home and Docker data. (If you use the native separate-user
setup, stop Band Desktop/the seats by hand; unverified: no source command.) Do **not**
edit or delete anything under `stage-*/`: an empty or half-finished folder costs
nothing, and the code under `stage-N/` must be left to the band. (Guide: The repository
you submit; Agent Teamwork evidence.)

Record what happened for `FACTORY.md`: the stage reached, harness verdict lines, any
blocker, and the final report/commit facts, without touching `stage-*/`. (Guide: Check
and submit; Before you submit; The repository you submit.)

## 7. After the run

### 7.1 Download the room log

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

### 7.2 Generate `usage.json`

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
(Guide: The repository you submit.) `usage.json` covers Claude Code and Codex only;
record each OpenCode seat's model, provider, tokens or time, and spend in `FACTORY.md`.
(Guide: The repository you submit.)

### 7.3 Costs and factory documents

Run the cost tool for per-seat tokens, time and spend, and use it plus the room facts to
finish the documents:

```bash
# TODO: #16 — factory/scripts/seat_costs.py does not exist yet.
python3 factory/scripts/seat_costs.py
```

Use its documented flags (it reads the seats' OpenCode store and `usage.json`, and can
take `--prices` and `--room "$RESULT_HOST/room.json"`). (TODO: #16.)

On the host, fill in `factory/README.md` (team name/members and track) and
`factory/FACTORY.md` (the measured cost/time table, OpenCode seats, practice
observations, final report and no remaining `TODO` or placeholders). Write them yourself
and confirm no placeholders remain:

```bash
grep -RInE 'TODO|<TEAM NAME>|<[A-Z][A-Z ]+>' factory/README.md factory/FACTORY.md || echo "no placeholders"
```

(Guide: Check and submit; Before you submit; The repository you submit.)

### 7.4 Assemble and check the result repository

Run the assemble script against the result repository; it copies README, FACTORY and
mandates, never touches `stage-*/`, checks `room.json`/`usage.json`, rejects placeholders,
runs gitleaks, runs `harness check`, and prints the git commands for you to run:

```bash
# TODO: #14 — factory/scripts/assemble_submission.sh does not exist yet.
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

### 7.5 Commit and push without rewriting history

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

### 7.6 Fresh-clone preflight

Run the fresh-clone preflight script with `--isolated` and the published repository URL:

```bash
# TODO: #15 — factory/scripts/preflight_submit.sh does not exist yet.
factory/scripts/preflight_submit.sh "$RESULT_REPO_URL" --isolated
```

It clones into a new temporary directory, runs `harness check`, fails on gitlinks,
nested `.git`, symlinks or `.gitmodules`, summarises the room, and with `--isolated` runs
`harness run --track exposure --repo <clone> --all --mode isolated` with a fresh `--out`.
(Guide: Before you submit; Check and submit; TODO: #15.)

If #15 is not available yet, run the guide's fresh-clone commands directly:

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

### 7.7 Before you submit checklist

Work through the guide's fresh-clone checks before submitting:

1. Follow each committed stage folder's `RUN.md` by hand in a clean environment, then
   use the UI in a browser. No offline check covers this; for `stage-1/` it is gate 3.
   Read the file first with `cat "$CLONE/stage-1/RUN.md"` (replace the stage number for
   each folder you completed). (Guide: Before you submit item 3.)
2. Read `room.json` and confirm the reciprocal `@handle` exchange between two seats is
   really there, and confirm no history was rewritten with
   `git -C "$CLONE" log --format='%h %an <%ae> %s'`. (Guide: Before you submit item 4;
   Agent Teamwork evidence.)
3. Confirm `README.md` and `FACTORY.md` have no placeholders. (Guide: Before you submit
   item 5.)
4. Re-read every mandate and confirm a team building something else could use it:
   nothing naming track endpoints, fields, error codes or test ids. Run
   `factory/scripts/check_mandates.sh "$CLONE/room.json"`. (Guide: Before you submit
   item 6; Your mandates must be generic.)
5. Skim the repository for private values that automatic redaction would not recognise;
   if you find a credential, rotate it. (Guide: Before you submit item 7.)

## 8. Submit

Send the repository URL, the presentation, and the video to the event lead through the
submission channel announced for this event. Keep the receipt. The organizer records the
judged commit at the deadline. (Guide: Check and submit; Before you submit item 8;
Eligibility.)

The video must show the factory working: the room, a handoff between seats, and the
result it produced; a slideshow about the factory is not the same. (Guide: Eligibility.)
The exact submission portal/channel and receipt format are **unverified**: the guide
refers to the channel announced for the event and the sources do not name it.
