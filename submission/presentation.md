---
marp: true
theme: default
paginate: true
---

# Dark Factory

**A band of coding agents builds a service from a spec — no human in the loop.**

Starfield × BAND · track: exposure

---

## The problem

- Build **Exposure**: deployments, advisories, scans, and a daily patch plan.
- Four stages, all released at kickoff; each builds on the frozen previous folder.
- Only 3–9% of tests ship — build to the spec, not the tests.
- Seats must split the work, review it independently, and stay autonomous.
- The room log has to show the code came from the band.

---

## Factory design: four seats

| Seat | Harness · model | Owns |
|---|---|---|
| **Architect** | OpenCode · opencode-go/deepseek-v4.1-flash | Plan, split, integrate, freeze, report |
| **Builder** | OpenCode · opencode-go/deepseek-v4.1-flash | Data, storage, API, durability, concurrency |
| **Innovator** | OpenCode · opencode-go/deepseek-v4.1-flash | Measurable goals and the UI |
| **Challenger** | OpenCode · opencode-go/deepseek-v4.1-flash | Requirement list, tests, official checks, verdict |

All four seats share one open-weights model for budget reasons; independence comes from the protocol, not model diversity.
Provider: OpenCode Go (hosted); effort: high.
Mandates are generic — no track vocabulary.

---

## Working modes

- **Direct (default):** one implementer builds, the challenger verifies.
- **Parallel:** two implementers build against an interface agreed in the room.
- **Competitive:** measurable goal with a baseline; candidates in separate worktrees, keep the better number.
- **Recovery:** same failure twice → a different seat diagnoses it, or `git revert` to the last verified commit. Never `git reset`.

---

## Handoff and review protocol

- **Requirements first:** challenger derives a numbered requirement list before seeing code.
- Every handoff addresses a seat by `@handle` and carries the complete task and requirements; long ones split 1/n, 2/n, …
- Challenger writes independent tests in parallel and alone runs official checks — one at a time, final run isolated.
- Rejections carry the failing command, output, and broken requirement; the fix returns through the room.
- Done is the harness verdict line, not a green shipped sample.

---

## A bad result the factory caught

**Practice run, outside Band** *(not the submitted run)*
- Integer overflow in day arithmetic.
- An unparseable last log line blocked startup.
- State mutated before it was persisted.
- Fsync under the global lock: 537 ms → 32 ms max latency with group commit.

**Submitted run**
- <<FILL>>

All fixed through the owning seat.

---

## Cost and time

- Submitted run, total wall-clock time: **<<FILL>>**
- Submitted run, per-seat tokens, wall time and spend: **<<FILL>>** (table in `FACTORY.md`).
- Practice, stage 1 harness *(labelled practice)*: 13 s host; 3 min 7 s isolated first run, including the 1.9 GB runner image.
- No seat runs Claude Code or Codex, so `usage.json` holds no seat sessions; every seat's model, tokens, time and spend are reported by hand in `FACTORY.md`.

---

## Stage reached

- **Submitted run:** stage **<<FILL>>** of 4.
- Final isolated check: `claimed stage: <<FILL>>`.
- Frozen stage tags: **<<FILL>>**.
- **Practice** *(outside Band):* stage 1 — `claimed stage: 1` in host and isolated mode; 103/103 independent tests; `kill -9` restart passed.

---

## What we'd change

- Prove gate 2 in a Band toy room before every run, as we did in practice: open-weight OpenCode seats emitted real `@handle` mentions in both directions.
- Pin model and provider in `mandates/` and `FACTORY.md` before the run.
- Have the challenger mark normative vs starting-point tests, so reviews don't pin non-required behaviour.
- Beat the starting policy next: stages 3–4 carry 70% of Exposure.
- Check Docker networking after kernel updates before starting a run.

---

## What to look at

- `FACTORY.md` and `mandates/` — enough to stand the factory up again.
- `stage-N/` folders — each a complete, buildable service.
- `room.json` — handoffs, rejections, frozen stages, the verdict.
- Video: the room, a handoff, a rejection fixed in the room, a frozen stage, the verdict, the UI.
- Mandates stay generic; track detail lives only in the dispatch and specs.
