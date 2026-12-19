# Practice log (feeds FACTORY.md "Practice-run observations")

## 2026-12-19 — MVP rehearsal, stage 1 (outside Band Desktop, Paseo-orchestrated)

Setup: seats simulated as Paseo agents. Implementers/architect/challenger drafts on
OpenCode `opencode-go/deepseek-v4.1-flash` (high), independent reviews by Claude Opus 5.5.
Practice repo: `band-work/practice-result` (not a submission — not built in a Band room).

What happened
- First drafts were made with `deepseek-v4-pro`; judged weaker/outdated and replaced by
  v4.1-flash, which rewrote most of the service and the test suite. Use v4.1-flash.
- Builder (flash) produced a Go stdlib service: append-only fsync'd log, one mutex,
  group commit. Final practice commit `dfa4c89`.
- Challenger (flash) produced 86 spec requirements / 103 black-box tests, restart test,
  independent starting-policy oracle.
- Independent review caught real defects every round (all fixed through the owning seat):
  factory docs — dispatch not addressed to the lead, no guaranteed @handle reciprocity,
  overshoot suite read as a failure, implementers running official checks, "reset"
  contradicting never-rewrite-history; tests — oracle off-by-one at zero capacity, invalid
  random inputs, restart script killing only the shell; service — integer overflow in
  day arithmetic, unparseable last log line blocking startup, state mutated before persist,
  fsync under the global lock (simulated 10 ms fsync: 537 ms → 32 ms max with group commit).
- Results on the local binary: 103/103 challenger tests, kill -9 restart PASS, two
  `world_1` quarters (seeds 7, 11) audited clean; losses 80,301,721 / 73,894,441 (= starting
  policy baseline, score 0).

Lessons for the mandates/protocol
- An independent reviewer on a different model family pays for itself each round.
- Tell the challenger which tests are normative vs. "starting point" material, or it will
  pin non-required behaviour.
- The harness `upgraded` fixture imports the previous stage's export: persisted formats
  must be versioned and readable by later stages (now a builder principle).
- Host prerequisite: Docker bridge networking needs the running kernel's modules
  (Arch: reboot after a kernel upgrade) — otherwise `harness run` fails before any test.

Open
- Official `harness run --stage 1`: host mode `claimed stage: 1` (13 s); isolated mode `claimed stage: 1` (3 min 7 s on first run, incl. building the 1.9 GB runner image). Stage-2 probe fails as intended (overshoot check).
- Planner is still the starting policy; beating it is the next measurable goal.
- Gate 2 still unproven: need a toy run in Band Desktop to confirm OpenCode seats emit
  real `@[[id]]` mentions.
