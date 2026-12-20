# FACTORY — Starfield × BAND: Dark Factory

A factory of four coding-agent seats that builds a service from a specification,
stage by stage, without human help. This document is enough for another team to stand
the same factory up and run it.

## Seats and ownership

| Seat | Handle | Harness | Model | Owns |
|---|---|---|---|---|
| Architect | @architect | OpenCode | opencode-go/deepseek-v4.1-flash | Splits the spec into work items, picks the working mode, integrates, freezes and copies stage folders, writes the final report |
| Builder | @builder | OpenCode | opencode-go/deepseek-v4.1-flash | Core implementation: data model, persistence, request surface, durability, concurrency |
| Innovator | @innovator | OpenCode | opencode-go/deepseek-v4.1-flash | Second implementer: measurable objectives (benchmark first) and the user interface |
| Challenger | @challenger | OpenCode | opencode-go/deepseek-v4.1-flash | Independent requirement list, independent tests, official checks, accept/reject with evidence |

The full mandates are in `mandates/`. Each names its harness and model, and each is
generic: another team could point them at a different problem unchanged.

## Design choices and why

- **Four seats, two implementers:** two implementers keep the build moving in
  parallel while the lead owns integration and the verifier stays independent.
- **All four seats share one open-weights model for budget reasons:** every seat
  runs `opencode-go/deepseek-v4.1-flash` on OpenCode Go. Independence comes from the
  protocol (requirement list before code, the challenger's own tests, only the
  challenger runs official checks), not from model diversity. Models are a hypothesis
  to re-test in practice runs.
- **Generic mandates, track detail only in the room:** the factory is reusable, and
  the audit for track-specific wording stays clean.
- **Durable state before responding, one lock, versioned persisted formats:** simple
  correctness under concurrency and restarts; measure before adding complexity.
- **Server-rendered UI and a self-contained image:** works with no external hosts or
  runtime network, and matches the offline isolated check environment.

## Setup in Band Desktop

1. Use a fresh `<WORKSPACE>` that holds only the kickoff checkout
   (`starfield-buildathon-2026/`) and `band-work/` — no `CLAUDE.md`, `AGENTS.md` or
   private notes in it or any parent folder (seats would load them, and
   `harness usage <WORKSPACE>` would count unrelated sessions). Create the result repo
   with `git init -b main` and create `band-work/checks/`.
2. Create four seats with these handles: `architect`, `builder`, `innovator`,
   `challenger`. Name each seat after its handle, ignoring case and punctuation for
   the mandate filename. `harness check` matches every seat name in the room against
   `mandates/<name>.md` this way, so a seat called `arch-Architect` fails gate 1 against
   `mandates/architect.md`. If these handles are already taken on the Band account,
   remove the old seats rather than adding a prefix, or rename both the mandate files
   and every `@handle` in the mandates to match.
3. Configure each seat's harness and model to match the table above. All four seats
   run `opencode-go/deepseek-v4.1-flash` at high effort through the hosted OpenCode
   Go provider; configure that provider and any key outside the repository, never in
   the repo or its history.
4. Give every seat unattended permissions scoped to the result repository and the
   kickoff folder: auto-approve / bypass-approval mode so no seat ever blocks on an
   approval prompt during a stage. Grant read/write to the result repo, read access to
   the kickoff folder and harness, Docker access to the implementers so they can build
   their own images, and Docker plus browser-check permissions to the challenger. Keep
   the rest of the machine out of scope.
5. Give each seat its own git identity (name and email), and confirm direct `@handle`
   messages reach every seat and that each can reply.
6. Give every seat the absolute path of the result repository as its working
   directory. A seat works in its own sandbox and cannot resolve a relative path.
7. Add every configured seat to the room before the first handoff. If a handoff
   reports that the named seat is absent, add it and retry the handoff.
8. For the submitted run, start with saved and shared memory empty and no global
   `CLAUDE.md`, `AGENTS.md`, or loaded skills: a seat's standing instructions belong in
   `mandates/` only. Keep provider keys out of the repository and its history.
9. Prepare `<WORKSPACE>/starfield-buildathon-2026/.venv` with Python 3.12+:
   `cd <WORKSPACE>/starfield-buildathon-2026 && python3.12 -m venv .venv`;
   `.venv/bin/python -m pip install -r harness/requirements.txt`;
   `.venv/bin/python -m playwright install chromium`. Isolated runs install their
   browser inside Docker; on Linux, browser system libraries may need
   `.venv/bin/python -m playwright install --with-deps chromium`. Use
   `.venv/bin/python` for every harness command.

## The stage loop

One stage at a time, in order:

1. **Dispatch** — the human pastes one message per stage (see `DISPATCH.md`): the
   stage number, spec path, kickoff folder, venv python, track, and result repository.
   Nothing else.
2. **Requirements first** — the architect's first handoff sends the complete task and
   full requirements to the challenger, who derives its own numbered requirement list
   before seeing any code and replies by `@handle`.
3. **Split and build** — the architect splits the spec into scoped work items and
   hands each to an implementer with the challenger's list. The challenger writes
   independent tests in parallel with the build.
4. **Verify** — the challenger runs the official checks itself (one at a time, the
   final run in isolated mode) against a handoff that contains the complete
   requirements.
5. **Accept or reject** — the challenger accepts with evidence or rejects with the
   failing command and output; the fix comes back through the room.
6. **Freeze and copy forward** — when the stage is accepted, the architect freezes the
   folder, tags the commit `stage-<N>-frozen` (where `<N>` is the stage number), and
   then posts "stage-<N> frozen at <hash>". At the start of the next stage the architect
   copies the folder forward and removes any nested `.git` from the copy. Frozen
   folders never change.

Repeat for stages 2, 3 and 4. No seat opens a later stage's spec or other material
until the current folder is frozen. "Done" is the check run's own verdict line
(`claimed stage: N`); the next stage's line, when there is one, is expected to fail and
is not a failure. After the last stage the architect posts the outcome per stage and
writes the final report.

## Working modes

- **Direct (default):** one seat implements, the challenger verifies.
- **Parallel:** two seats build independent parts against an interface agreed in the
  room before they start.
- **Competitive:** only for a measurable goal that already has a working baseline.
  Each candidate is built in its own git worktree outside the result folder; never
  switch branches in the shared tree. Both seats implement; among candidates that keep
  every check green, the one with the better measured number is merged and the loser's
  branch is kept for the record.
- **Recovery:** after the same failure twice, a different seat diagnoses it, or the
  work is restored to the last verified commit with a new commit (`git revert`); never
  `git reset`. The architect decides which recovery applies.

## How bad work is caught and recovered

- The challenger verifies every item against a requirement list it derived
  independently, before reading any code, so the implementation is tested against the
  spec, not against itself.
- The challenger writes independent tests in parallel with the build, beyond the
  shipped checks, and alone runs the official checks.
- A rejection names the failing command and its output and the requirement it breaks;
  the fix must come back through the room before the item is accepted.
- The challenger rejects outright any code that special-cases check inputs or targets
  shipped checks instead of the requirements.
- Every handoff carries the complete task and complete requirements, and every reply
  is addressed by `@handle` to the seat that sent the work, so no decision is made
  from a truncated message.
- The same failure twice triggers Recovery: a different seat diagnoses it, or the
  work is restored to the last verified commit with a new commit (`git revert`); never
  `git reset`.

## Check hygiene

- Only the challenger runs the official checks, one at a time; parallel checks
  overload the machine and time out.
- Each run uses a fresh `--out` directory; the harness refuses to overwrite an
  existing one.
- Run the final check of each stage in isolated mode, which is how the entry is
  graded: no outbound network, 2 vCPU, 3 GiB.
- Run models hosted, not on the machine running the checks, so a seat generating does
  not starve the service under test.

## Cost and time

No seat runs Claude Code or Codex, so `usage.json` will hold no seat sessions. Every
seat's model, provider, tokens, time and spend are recorded here by hand.

| Seat | Harness | Model | Provider | Tokens in | Tokens out | Wall time | Spend (USD) |
|---|---|---|---|---|---|---|---|
| architect | OpenCode | opencode-go/deepseek-v4.1-flash | OpenCode Go (hosted) | TODO | TODO | TODO | TODO |
| builder | OpenCode | opencode-go/deepseek-v4.1-flash | OpenCode Go (hosted) | TODO | TODO | TODO | TODO |
| innovator | OpenCode | opencode-go/deepseek-v4.1-flash | OpenCode Go (hosted) | TODO | TODO | TODO | TODO |
| challenger | OpenCode | opencode-go/deepseek-v4.1-flash | OpenCode Go (hosted) | TODO | TODO | TODO | TODO |

The cells still marked as to-do are filled in after the submitted run with measured
values, never with estimates.

## Practice-run observations (rehearsal outside Band, not the submitted run)

Everything in this section comes from the 2026-12-19 stage-1 MVP rehearsal, run
**outside Band Desktop** with seats simulated as Paseo agents in a practice repo (not a
submission). None of it was observed in a Band room or in the submitted run:

- The first drafts used `deepseek-v4-pro`. They were judged weaker and outdated, so
  the band switched to `opencode-go/deepseek-v4.1-flash` (high), which rewrote most
  of the service and the test suite. Independent reviews used Claude Opus 5.5.
- The implementer built a Go standard-library service with an append-only fsync'd
  log, one mutex and group commit. The challenger wrote 86 spec requirements and 103
  black-box tests, plus a restart test and an independent starting-policy oracle.
- On the local binary, 103 of 103 challenger tests passed. The kill -9 restart test
  passed, and two audited runs were clean. Losses were 80,301,721 and 73,894,441,
  equal to the starting-policy baseline (score 0).
- The official stage-1 check passed in host mode in 13 s. Isolated mode passed in
  3 min 7 s on its first run, including building the 1.9 GB runner image. The stage-2
  probe failed as intended.
- Independent review by a model outside the factory (Claude Opus 5.5, from a
  different model family) caught real defects every round. Each was fixed through the
  owning seat. The service defects included integer
  overflow in day arithmetic, an unparseable last log line blocking startup, state
  mutated before persist, and fsync under the global lock (with a simulated 10 ms
  fsync, group commit cut maximum latency from 537 ms to 32 ms). The test defects
  included an oracle off-by-one at zero capacity, invalid random inputs, and a restart
  script that killed only the shell. The factory-document defects included dispatch
  not addressed to the lead, no guaranteed `@handle` reciprocity, an overshoot suite
  read as a failure, implementers running official checks, and a recovery rule that
  contradicted never rewriting history.
- Lessons: in the rehearsal, a reviewer on a different model family paid for itself
  each round. The factory still runs all four seats, the challenger included, on one
  model for budget reasons (see "Design choices and why"), so its independence comes
  from the protocol; a different-family reviewer is the first change to test when the
  budget allows. Tell the challenger which tests are normative and which are starting-point
  material, or it will pin non-required behaviour. Later stages import the previous
  stage's export, so persisted formats must be versioned and readable forward. Docker
  bridge networking needs the running kernel's modules, or `harness run` fails before
  any test.
- TODO (filled in after the submitted run): record measured wall time and model
  spend per seat and per stage in a Band Desktop run. The rehearsal measured local
  check time only.
- TODO (filled in after the submitted run): record a working mode or handoff format
  that slowed the band down in a timed comparison. No practice run has measured this
  yet.
- TODO (filled in after the submitted run): record the submitted Band Desktop run.
  The rehearsal above was outside Band Desktop and its planner was still the starting
  policy. Reciprocal `@handle` mentions between real OpenCode seats are already proven
  in Band practice rooms: in a four-seat test room each seat answered the architect
  with a real `@[[id]]` mention, and the toy stage-1 run used real mentions in both
  directions for every handoff and reply (practice only, not the submitted run).

Default stack (operator notes only, **not delivered to the seats**: no mandate or
dispatch contains it, so the band chooses its own stack from each stage's spec):

- **Go with `net/http`** — one static binary, a small image, no runtime surprises.
- **SQLite (pure Go driver) in WAL mode with full sync, commit before responding** —
  durability without a second process.
- **Append-only log of accepted requests as the source of truth** — state, replayed
  retries and export/import all replay from it.
- **Hand-written domain logic** — no library from an existing product in the domain.
- **Server-rendered UI with plain JS and CSS, served by the service** — no external
  hosts, works with no outbound network.
- **Multi-stage Docker build into a small static image** — no network at run time.
- **Rust** is the alternative to measure if the band runs mostly on frontier models.

## Submission

1. After the last stage, copy `mandates/`, `FACTORY.md`, and `README.md` into the
   result repository and commit them. Do this only after the last stage, never into the
   seats' working directory during the run — the stack notes in `FACTORY.md` would
   count as steering.
2. Commit the result in the result repository without rewriting history, and push it
   to a public GitHub repository. Push the seats' commits as they happened; never
   amend, rebase, or squash them.
3. Download the room: in Band Desktop open the room's `⋮` menu → **Open in Band**,
   then in the Band console open the room's `⋮` menu → **Download** → **Download full
   session** (not filtered), save it unchanged as `room.json` at the repository root
   (or one `room-N.json` per stage if each stage used its own room). Read it before
   committing; rotate any real credential and replace the value with `[REDACTED]`.
4. Generate usage: `python -m harness usage <WORKSPACE> --out
   <WORKSPACE>/band-work/result/usage.json`, then commit `usage.json`. It reports only
   Claude Code and Codex seats, and no seat runs either, so `usage.json` holds no
   seat sessions; every OpenCode seat's model, provider, tokens, time and spend stay
   in the table above, reported by hand.
5. Clone the pushed repository somewhere new and run `harness check` there:
   `cd <KICKOFF> && .venv/bin/python -m harness check <CLONE> --track <TRACK>`.
   Also run `cd <KICKOFF> && .venv/bin/python -m harness run --track <TRACK> --repo
   <CLONE> --all --mode isolated`, and follow each stage's `RUN.md` by hand in a clean
   environment.
6. Confirm `room.json` really contains the reciprocal `@handle` exchange between two
   seats, that `README.md` and `FACTORY.md` have no placeholders, and that every
   mandate is generic. Submit the repository URL, presentation, and video.
