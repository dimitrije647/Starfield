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
   before seeing any code and replies by `@handle`. The challenger writes and commits
   independent tests under `checks/` at the result repository root in parallel with the
   build; acceptance with no committed tests there is invalid (#35, PR #43).
3. **Split and build** — the architect never writes, edits, or commits implementation
   or test code outside Recovery. It splits the spec into scoped work items, agrees
   file ownership so two seats never edit the same file at once, and starts each
   implementer on a scoped item with the challenger's list; the innovator owns the
   improvement item when one exists, or the UI. Implementers commit and post the full
   revision before requesting a check (#35, PR #43).
4. **Verify** — only the challenger runs the official checks, one at a time, with the
   final run in isolated mode, on a clean committed tree at the posted handoff
   revision; a check run by any other seat is invalid. The challenger derives cases
   independently from the requirements, runs any simulator/replay/load tool end to end
   against the built image, and tests stated limits (data volume, per-request time,
   concurrency, a SIGKILL restart, previous-stage data), parse/order/compare boundaries
   and mixed cases, a real browser at narrow and wide viewports with every named state,
   error/recovery/regression/negative cases, and records requirement, test and
   evidence for each acceptance decision (#35, PR #43).
5. **Accept or reject** — the challenger accepts with evidence or rejects with the
   failing command and output and the requirement it breaks; the fix comes back through
   the room as a new commit (#35, PR #43).
6. **Baseline, then improve** — when requirements define a measurable number with a
   baseline behavior, the band first builds and verifies the correct baseline. After
   the challenger accepts correctness and before freezing, the architect opens one
   time-boxed improvement item in Competitive mode, bounded to at most about a third of
   the stage's elapsed time. It is merged only if every check stays green and the
   number improves on the same inputs; otherwise the verified baseline is frozen
   (#35, PR #43).
7. **Freeze and copy forward** — when the stage is accepted, the architect creates and
   verifies the `stage-<N>-frozen` tag on the frozen commit (where `<N>` is the stage
   number), then posts "stage-<N> frozen at <full hash>" and the tag by `@handle` to
   all seats. It copies the folder to `stage-<N+1>` only after that tag exists and
   removes any nested `.git` from the copy; never copy forward without the tag. Frozen
   folders never change (#35, PR #43).

Every seat ends every turn with an `@handle` message that gives a named seat its next
action, or with the final outcome; never end a turn waiting silently and never reply to
a bare acknowledgement. If a seat you depend on reports an error or a provider limit,
resend the complete request once, then the architect applies Recovery and reassigns
the item (#35, PR #43).

Repeat for stages 2, 3 and 4. No seat opens a later stage's spec or other material
until the current folder is frozen. "Done" is the check run's own verdict line
(`claimed stage: N`); the next stage's line, when there is one, is expected to fail and
is not a failure. After the last stage the architect posts the outcome per stage and
writes the final report.

## Working modes

- **Direct (default):** one seat implements, the challenger verifies.
- **Parallel:** two seats build independent parts against an interface agreed in the
  room before they start, with file ownership agreed so two seats never edit the same
  file simultaneously (#35, PR #43).
- **Competitive:** only for a measurable goal that already has a working baseline,
  improved only after the work is correct. After the challenger accepts the stage and
  before freezing, the architect opens at most one time-boxed improvement item bounded
  to about a third of the stage's elapsed time; merge only if every check stays green
  and the measurable number improves on the same inputs (#35, PR #43). Each candidate
  is built in its own git worktree outside the result folder; never switch branches in
  the shared tree. Both seats implement; among candidates that keep every check green,
  the one with the better measured number is merged and the loser's branch is kept for
  the record.
- **Recovery:** after the same failure twice, a different seat diagnoses it, or the
  work is restored to the last verified commit with a new commit (`git revert`); never
  `git reset`. The architect decides which recovery applies.

## How bad work is caught and recovered

- The architect never writes, edits, or commits implementation or test code outside
  Recovery; code or tests it writes never count as work split (#35, PR #43).
- The challenger verifies every item against a requirement list it derived
  independently, before reading any code, so the implementation is tested against the
  spec, not against itself.
- The challenger writes and commits independent tests under `checks/` in parallel with
  the build, beyond the shipped checks; acceptance without them is invalid. It alone
  runs the official checks on a clean committed tree at the posted revision, verifies
  `git status` and records the revision, and rejects or re-runs evidence from a dirty
  tree or mismatched revision (#35, PR #43).
- The challenger verifies at the depth the requirements imply: independent cases from
  the requirement text, simulator/replay/load tools end to end, volume/time/concurrency/
  SIGKILL/previous-stage data limits, boundary and mixed cases for parse/order/compare
  rules, real-browser narrow and wide viewports, and error/recovery/regression/negative
  cases, recording requirement, test and evidence for each acceptance (#35, PR #43).
- A rejection names the failing command and its output and the requirement it breaks;
  the fix must come back through the room as a new commit before the item is accepted.
- The challenger rejects outright any code that special-cases check inputs or targets
  shipped checks instead of the requirements.
- Every handoff carries the complete task and complete requirements, and every reply
  is addressed by `@handle` to the seat that sent the work, so no decision is made
  from a truncated message; every turn ends with a named next action or the final
  outcome, never silently (#35, PR #43).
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

## What we tried that failed or we dropped

- **`deepseek-v4-pro`** — first drafts in the 2026-12-19 rehearsal were judged weaker
  and outdated and replaced by `opencode-go/deepseek-v4.1-flash` high
  (`factory/PRACTICE-LOG.md`, 2026-12-19 entry).
- **The free tier (`opencode/deepseek-v4.1-flash-free`)** — the toy run in Band hit
  HTTP 429 `provider.free-limit` after about 7 minutes, before stage 1 was frozen; it
  cannot carry a full run, so the band chose OpenCode Go (#4, #5).
- **Claude as reviewer** — dropped for budget; no Claude is used anywhere, and all four
  seats stay on one model (#5, #34), although the 2026-12-19 practice log found a
  reviewer on a different model family paid for itself each round
  (`factory/PRACTICE-LOG.md`).
- **Separate-user isolation** — replaced by the `box/` container, where seats run as
  user `factory` (uid 1000) with their own Docker daemon and no host home, after
  isolation blocked practice (#3; `box/README.md`).

## Practice-run observations (practice only, not the submitted run)

### 2026-12-19 stage-1 MVP rehearsal (outside Band Desktop)

This rehearsal ran **outside Band Desktop** with seats simulated as Paseo agents in a
practice repo (not a submission), and its planner was still the starting policy (see
`factory/PRACTICE-LOG.md`, 2026-12-19 entry):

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

### 2026-12-20 Toy practice in Band (#4)

Practice only, not the submitted run; all four seats ran
`opencode/deepseek-v4.1-flash-free` under older mandates with no human input after the
one dispatch (#4):

- About 7 minutes end to end to accepted stage 1: dispatch 19:14:09Z, Challenger
  accepted at 19:21:11Z. Every handoff and reply used real `@[[id]]` mentions in both
  directions.
- Four commits under seat author names `builder` and `challenger`; operator check
  `claimed stage: 1` (100%), stage 2 fails as intended.
- Stopped at 19:21:22Z by the free model's HTTP 429 `provider.free-limit`; stage 1 was
  never frozen or tagged.

### 2026-12-20 Exposure dress rehearsal in Band (#33)

Practice only, not the submitted run. Source:
`factory/practice-log/2026-12-20-exposure-dress.md` and issue #33. Four seats
(`dress-architect`, `dress-builder`, `dress-innovator`, `dress-challenger`) on
`opencode-go/deepseek-v4.1-flash` through OpenCode Go (hosted), effort high, used
mandates from `main` at `3aec209` (pre-#43/#44) with the all-stages-at-once dispatch
sent 2026-12-20 20:36 CET and no human message after dispatch. Workspace
`/home/factory/dress`; result repository `/home/factory/dress/band-work/result`; harness
check outputs under `band-work/checks/*/report.json`. The practice room ID is kept in
the dev-only practice log.

- **Stage reached:** `claimed stage: 3` on the shipped checks (`s3-final` isolated on
  clean revision `acb6adc`, 22:21:58 CET; stage suites 8/8, 12/12, 6/6). Stage 1 was
  claimed 20 minutes after dispatch, stage 2 at 62 minutes, stage 3 at 106 minutes
  (1h46m). The rehearsal stalled after stage 3 at 22:23:29 CET and was stopped at 22:44
  CET; there are no `stage-*-frozen` tags and no stage 4. Stage 4 remains unproven in
  Band (#33).
- **Work split:** 34 commits (Architect 16, Innovator 12, Builder 6, Challenger 0
  commits and 0 test files under `checks/`); 10 official check runs (Innovator 3,
  Challenger 7, all passing) plus one reported Architect invocation without an artifact
  (#33).
- **What worked:** spec-first handoff with 65 numbered stage-1 requirements; the
  challenger caught a missing fsync before the first check; all four seats contributed;
  the independent stage-1 audit passed 94/94 spec tests, kill -9 restart, and two
  `world_1` quarters scored 48.1/39.1 against the starting policy (mean 43.6); the
  builder's net-risk planner and stage-3 planner optimization beat the starting policy
  and fixed a max-volume timeout; the challenger voided a dirty `s3-final` directory and
  reran cleanly on the committed revision; no provider 429/error or explicit compaction
  event appeared (#33).
- **What broke:** a liveness stall after last seat activity at 22:23:29 CET — no seat
  held the freeze/tag/copy action and Band reaped the dormant runtimes 9–10 minutes
  later; the architect wrote and committed implementation and tests outside Recovery;
  non-challenger seats ran official checks; checks ran on dirty worktrees; concurrent
  edits and ownership churn occurred; the challenger committed no tests under `checks/`;
  one status message was addressed to the human; Band rehydrated fresh provider
  sessions for three seats at 22:02 CET after `role_fallback`/unreadable-instruction
  warnings of unknown cause (#33).
- **Measured cost:** 451,445,698 tokens over 1.767 h (255.5 Mtok/h overall, ~351 Mtok/h
  peak interval), from 8 sessions with cwd `/home/factory/dress/band-work/result`.
  Per seat: Architect 163.3M tokens / 1.77 h (92.4 Mtok/h), Builder 145.6M / 1.62 h
  (89.6 Mtok/h), Innovator 98.4M / 1.62 h (60.6 Mtok/h), Challenger 44.1M / 1.68 h
  (26.2 Mtok/h). No USD spend was measured for this practice run (#33, #34).
- **What changed and what remains unverified:** these findings drove the mandate
  changes in #43 (via #35) and the runbook changes in #44 (via #36). The new mandates
  have not yet run in Band; stage 4 is unproven; stages 2–3 have no independent quality
  audit beyond the shipped-check claims (hidden quarters and dashboard/browser checks
  are unverified); and no later dashboard quota reading was captured, so full-run quota
  capacity remains unverified (#33, #34).

### Measured results and open gaps

- Measured wall time and tokens: the toy stage 1 took about 7 minutes end to end (#4);
  the Exposure dress rehearsal took 1h47m until the stall, claimed stage 3 at 1h46m, and
  used 451,445,698 tokens over 1.767 h (#33, #34). Per-seat submitted-run wall time and
  spend remain open until the submitted run fills the cost table above; no practice run
  has yet measured the submitted configuration.
- Working mode comparison: no practice run has timed a working mode or handoff format
  against another. The dress rehearsal exposed concurrent edits and ownership churn
  (#33), which the file-ownership rule from #35/#43 addresses, but the change is
  unmeasured. Open gap.
- Stages 2–3 hidden quality and stage 4 remain unverified in Band: the dress rehearsal's
  stage-2/3 evidence is shipped-check reports only (no independent quality audit, and
  stage-2 reports cover only 12 shipped sample tests, not the dashboard/browser UI);
  stage 4 was never started (#33).
- Submitted Band Desktop run: not yet run. Both in-Band practice runs above are practice
  only and used older configurations: the toy on the free model with older mandates
  (#4), and the Exposure dress rehearsal with pre-#43/#44 mandates (#33). The first Band
  Desktop run with the frozen mandates (#35, PR #46) is still to come. Reciprocal `@handle`
  mentions are proven in Band practice: in a four-seat test room each seat answered the
  architect with a real `@[[id]]` mention (#3), and the toy stage 1 used real mentions in
  both directions for every handoff and reply (#4).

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
