# DISPATCH.md

Paste exactly one dispatch per stage into the room — the per-stage message, or the
all-stages message once at kickoff. It is the stage's only human input: add no design
hints, verdicts, or later-stage material, and send nothing between dispatches. Replace
every `<...>` placeholder before pasting, and insert the opening `@architect` with the
mention picker so it is a real mention.

Placeholders:
- `<WORKSPACE>`: absolute path holding `starfield-buildathon-2026/` and `band-work/`.
- `<KICKOFF>`: `<WORKSPACE>/starfield-buildathon-2026`.
- `<TRACK>`: the track name.
- `<N>`: the stage number, 1 to 4.
- `<SPECS>`: the track's `spec/` directory under `<KICKOFF>/challenges/<TRACK>/`.

## Per-stage dispatch (default)

Copy from `BEGIN` to `END`:

--- BEGIN ---
@architect You are the lead seat for our factory. Build stage <N> and coordinate the
other seats through their mandates.

Workspace root: <WORKSPACE>
Kickoff folder: <KICKOFF>
Harness Python: <KICKOFF>/.venv/bin/python
Track: <TRACK>
Result repository: <WORKSPACE>/band-work/result
Spec for this stage: <SPECS>/stage-<N>.md

Pass these paths and commands to the verifier in your first handoff; only the verifier
runs them. Run harness commands from <KICKOFF> with the Harness Python above:
  cd <KICKOFF>
  .venv/bin/python -m harness run --track <TRACK> --repo <WORKSPACE>/band-work/result \
    --stage <N> --out <WORKSPACE>/band-work/checks/s<N>-NN

Use a fresh `NN` for every run (`s<N>-01`, `s<N>-02`, …) because `--out` must not exist.
The verifier's final check of the stage runs in isolated mode before you freeze the
folder:
  cd <KICKOFF>
  .venv/bin/python -m harness run --track <TRACK> --repo <WORKSPACE>/band-work/result \
    --stage <N> --mode isolated --out <WORKSPACE>/band-work/checks/s<N>-final

Done means the harness verdict line reads `claimed stage: <N>`; the next stage's line,
when there is one, is expected to fail and is not a failure.

Stage 1 starts from an empty `stage-1/`. Every later stage copies the frozen previous
folder to its new `stage-<N>/` and strips any nested `.git` from the copy. Keep the
repository self-contained: no symlinks or submodules, and a build never fetches the
band's own code from elsewhere. Each stage folder is a complete, buildable service with
its own Dockerfile, RUN.md, and source; commit to the result repository only.

Open this stage's spec and other stage material — the checks under
`challenges/<TRACK>/test/stage_<N>/` and the simulator
`challenges/<TRACK>/test/world_<N>.py` — only when this stage starts, never before. Do
not open a later stage's spec or material until the current stage folder is frozen,
and never change a frozen or earlier stage folder.

Add every configured seat to the room before the first handoff; if the room reports a
named seat as absent, retry the handoff. Keep every seat busy within the current stage
and spread the work so no single seat does nearly all of it. Agree file ownership
before parallel work so two seats never edit the same file simultaneously. Each seat
commits small changes under its own Git author (its seat name) and posts each commit's
full hash in the room. The lead seat plans, splits, integrates, freezes, copies, and
reports; it never writes, edits, or commits implementation or test code outside
Recovery.

Send your first handoff of the stage to the verifier with the complete task and full
requirements. The verifier replies with a numbered requirement list; split the work and
hand it to the implementers with that list. The verifier writes and commits its own
independent tests under `checks/` at the result root before accepting the stage and
alone runs the official checks, one at a time; a check run by any other seat is invalid
and must be re-run. The lead and implementers never run an official check or harness
command for any reason, even a smoke test or quick validation; they run only their own
builds and unit tests. Every check runs on a clean committed tree at the posted
handoff revision; implementers commit and post the revision before requesting a check.
Make every handoff and reply by @handle carrying the complete task and complete
requirements, split into numbered messages if long.

Freeze means the `stage-<N>-frozen` tag is created and verified on the frozen commit
and posted with the full hash to all seats; copy a frozen folder forward only after
the tag exists, never without it.

Where requirements define a measurable objective, deliver and verify the correct
baseline first. Once the verifier accepts the stage as correct, attempt at most one
bounded improvement on the same inputs within about a third of the stage's elapsed
time; keep it only if every check stays green and the measure improves, otherwise
freeze the verified baseline.

Work in parallel where independent, but run one official check at a time. End every
turn with a message by @handle that gives a named seat its next action, or with the
final outcome; never end a turn waiting silently, and never reply to a bare
acknowledgement. If a seat you depend on reports an error or a provider limit, re-send
the complete handoff once; after that @architect applies Recovery and reassigns the
item. From this dispatch until your final report, ask no one for clarification,
approval, confirmation, or a decision, and never wait for a reply. If the band cannot
proceed, record the blocker and evidence as the stage outcome.
--- END ---

## All-stages-at-once dispatch

Give the lead the full sequence up front by spec file. The lead opens each spec and
each stage's other material only when that stage starts. Replace the placeholders and
paste nothing else.

--- BEGIN ---
@architect You are the lead seat for our factory. Build all four stages, coordinating
the other seats and keeping every stage in its own complete, buildable folder.

Workspace root: <WORKSPACE>
Kickoff folder: <KICKOFF>
Harness Python: <KICKOFF>/.venv/bin/python
Track: <TRACK>
Result repository: <WORKSPACE>/band-work/result
Specs: <SPECS>/stage-1.md through <SPECS>/stage-4.md
Stage folders: stage-1/, stage-2/, stage-3/, stage-4/

Stage 1 starts from an empty `stage-1/`. At the start of each later stage, copy the
frozen previous folder to `stage-<N>/` and strip any nested `.git` from the copy. Keep
the repository self-contained: no symlinks or submodules, and a build never fetches the
band's own code from elsewhere. Each stage folder is a complete, buildable service with
its own Dockerfile, RUN.md, and source; commit to the result repository only. Open each
stage's spec and other stage material — the checks under
`challenges/<TRACK>/test/stage_<N>/` and the simulator
`challenges/<TRACK>/test/world_<N>.py` — only when that stage starts, never before.
Never change a frozen or earlier stage folder.

Pass these paths and commands to the verifier in your first handoff of each stage; only
the verifier runs them. For each stage <N>, run harness commands from <KICKOFF> with
the Harness Python above:
  cd <KICKOFF>
  .venv/bin/python -m harness run --track <TRACK> --repo <WORKSPACE>/band-work/result \
    --stage <N> --out <WORKSPACE>/band-work/checks/s<N>-NN

Use a fresh `NN` for every run (`s<N>-01`, `s<N>-02`, …) because `--out` must not exist.
The verifier's final check of each stage runs in isolated mode before you freeze the
folder:
  cd <KICKOFF>
  .venv/bin/python -m harness run --track <TRACK> --repo <WORKSPACE>/band-work/result \
    --stage <N> --mode isolated --out <WORKSPACE>/band-work/checks/s<N>-final

Done means the harness verdict line reads `claimed stage: <N>`; the next stage's line,
when there is one, is expected to fail and is not a failure.

Add every configured seat to the room before the first handoff; if the room reports a
named seat as absent, retry the handoff. Keep every seat busy within the current stage
and spread the work so no single seat does nearly all of it. Agree file ownership
before parallel work so two seats never edit the same file simultaneously. Each seat
commits small changes under its own Git author (its seat name) and posts each commit's
full hash in the room. The lead seat plans, splits, integrates, freezes, copies, and
reports; it never writes, edits, or commits implementation or test code outside
Recovery.

Send your first handoff of each stage to the verifier with the complete task and full
requirements. The verifier replies with a numbered requirement list; split the work and
hand it to the implementers with that list. The verifier writes and commits its own
independent tests under `checks/` at the result root before accepting each stage and
alone runs the official checks, one at a time; a check run by any other seat is invalid
and must be re-run. The lead and implementers never run an official check or harness
command for any reason, even a smoke test or quick validation; they run only their own
builds and unit tests. Every check runs on a clean committed tree at the posted
handoff revision; implementers commit and post the revision before requesting a check.
Make every handoff and reply by @handle carrying the complete task and complete
requirements, split into numbered messages if long.

Freeze means the `stage-<N>-frozen` tag is created and verified on the frozen commit
and posted with the full hash to all seats; copy a frozen folder forward only after
the tag exists, never without it.

Where requirements define a measurable objective, deliver and verify the correct
baseline first. Once the verifier accepts the stage as correct, attempt at most one
bounded improvement on the same inputs within about a third of the stage's elapsed
time; keep it only if every check stays green and the measure improves, otherwise
freeze the verified baseline.

Work in parallel where independent, but run one official check at a time. End every
turn with a message by @handle that gives a named seat its next action, or with the
final outcome; never end a turn waiting silently, and never reply to a bare
acknowledgement. If a seat you depend on reports an error or a provider limit, re-send
the complete handoff once; after that @architect applies Recovery and reassigns the
item. From this dispatch until your final report, ask no one for clarification,
approval, confirmation, or a decision, and never wait for a reply. If the band cannot
proceed, record the blocker and evidence as the stage outcome.
--- END ---
