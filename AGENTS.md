# AGENTS.md

This repo is where we design and rehearse our entry for **Starfield × BAND: Dark Factory**.
We are building a *factory*: a band of coding-agent seats in Band Desktop that builds a
service from a spec, stage by stage, without human help. Our own work here is the factory
itself (mandates, protocol, `FACTORY.md`, practice runs), not the service.

The kickoff package is `starfield-buildathon-2026-main.zip`. Unpack it to
`starfield-buildathon-2026/`. Its `docs/participant-guide.md` is the authoritative source
for the rules. If anything here disagrees with it, the guide wins.

> **Scope of this file.** It guides agents helping us *develop* the factory. It must not be
> loaded by seats during the submitted run. Any instructions a seat loads count as part of
> its mandate, and mandates must be generic. Keep it out of the result repo and out of the
> seats' working directories.

## Goals, in priority order

1. **Pass the gates.** Missing any of these disqualifies the entry:
   - at least 3 seats, each with a mandate naming its harness and model
   - two seats exchange `@handle` messages, with a reply in each direction
   - `stage-1/` builds and serves from a clean container
   - mandates are generic
2. **Build to the spec, not to the tests.** Only 3–9% of tests ship. Anything the spec says
   is assumed to be tested.
3. **Push the chain as far as it holds.** Each `stage-N/` must claim its stage in isolated
   mode before the next stage starts.
4. **Beat the starting policy.** Do this once the service is correct. Stages 3–4 carry 70%
   of the Exposure score, and every failed check scales it down.
5. **Stay fast and cheap.** Delivery time breaks ties, and cost is reported in
   `FACTORY.md`.

## The factory

Four seats in one Band Desktop room:

| Seat | Owns | Default model |
|---|---|---|
| Architect | Splits the current spec into work items, picks the working mode, integrates, freezes and copies stage folders, writes the final report | Open weights (OpenCode) |
| Builder | Core implementation: data, storage, API, durability, concurrency | Open weights (OpenCode) |
| Innovator | Second implementer. Owns measurable objectives (benchmark first) and the UI | Open weights (OpenCode) |
| Challenger | Requirement list from the spec, independent tests, official checks, accepts or rejects with evidence | Claude Code (frontier) to start |

**Working modes:**
- **Direct** is the default.
- **Parallel** is for independent parts with an agreed interface.
- **Competitive** is only for measurable goals with a working baseline.
- **Recovery:** after the same failure twice, a different seat diagnoses it, or the work
  resets to the last verified commit.

Models are a hypothesis. Swap them on the evidence from practice runs.

## Default service stack

These are the defaults we expect the band to reach. Deviate when you have a reason, and
write the reason down.

- **Go** with `net/http`, hand-written request validation (the spec fixes the order of
  checks), and one lock around state changes.
- **SQLite** (`modernc.org/sqlite`, no cgo) in WAL mode with full sync. Commit before
  responding.
- **An append-only log of accepted requests** is the source of truth. State, replayed
  retries and export/import all come from it.
- **Domain logic written by hand,** e.g. version ordering. No libraries from existing
  products in the domain.
- **Dashboard:** server-rendered HTML with plain JS and CSS, served by the service, no
  external hosts.
- **Docker:** multi-stage build into a small static image. No network at run time.
- **Rust** is the alternative to measure if the band runs mostly on frontier models.

## Rules that don't bend

- **Mandates are generic:** no endpoints, field names, error codes or track vocabulary.
  Check them against `challenges/exposure/vocabulary.json` and run `harness check`.
- **Spec gating:** no seat sees stage N's spec until `stage-(N-1)/` is final, and frozen
  folders never change.
- **The submitted run starts fresh:** new room, new result repo, empty memory. The only
  human input is one dispatch per stage. Seats never ask the human anything.
- **Model reporting:** OpenCode seats aren't in `usage.json`. Report their model, provider,
  tokens, time and spend in `FACTORY.md`.
- **Check hygiene:** run checks one at a time. Run final checks with `--mode isolated`.
  Run models hosted, not on the machine running checks.
- **No secrets** in any repo or in `room.json`. Never rewrite the result repo's history.

## How to work here

Use your judgement. Prefer the smallest thing that moves a goal above. Test an idea in a
practice run (on the toy or a practice Exposure stage) rather than arguing about it. Write
down what you tried, what it cost and what happened. That record becomes `FACTORY.md`.

## Collaborating

Two people, each with their own agents, share this repository. Work is tracked in GitHub
issues on `dimitrije647/Starfield`.

1. **Take only `agent-ready` issues that have no assignee.** Pick from the pinned plan issue,
   earliest milestone first. Claim with `.github/take-issue.sh <issue> <slug> <agent-name>`.
   It refuses issues that are taken or not `agent-ready`, settles races between agents on
   the same GitHub account, and creates the branch `<person>/<issue>-<slug>` in the
   worktree `../starfield-<issue>`. If it fails, pick another issue. `human-only` issues are
   never yours. Those cover Band, sign-ins, harness runs and decisions.
2. **Work only in that worktree and touch only the files in the issue's scope.** Scopes are
   chosen so that open agent-ready issues never share a file.
3. **Open a PR that says `Closes #N` and includes the evidence.** Never push to `main`, never
   force-push, and never rewrite `practice-result`. CI checks the mandates, shell scripts
   and secrets. Changes to mandates, `FACTORY.md`, this file or `.github/` need the other
   person's approval.
4. **Never touch** a result repository, Band, the seats' container or any sign-in. If an
   issue turns out to need one, comment why, relabel it `human-only` and unassign yourself.
5. **Before you stop,** comment on the issue with where it stands.

Write new practice-log entries as their own file in `factory/practice-log/`, not in
`PRACTICE-LOG.md`. Check the pinned `shared-resource` issue before you use the Band account,
the Claude subscription or the machine that runs checks.
