# 2026-12-20 — Exposure dress rehearsal in Band

**Final snapshot:** 2026-12-20 22:23:29 CET (last seat activity); seats stopped by operator 22:44 CET.
Result HEAD `acb6adc` (clean); 34 commits; 3 stage folders; **no tags**; 10 official check runs (+1 renamed void dir). Times below CET (activity log UTC +1).

## Setup

- 4 seats: `dress-architect`, `dress-builder`, `dress-innovator`, `dress-challenger`, all OpenCode on
  `opencode-go/deepseek-v4.1-flash`, effort high.
- Mandates: `factory/mandates` from `main` at `3aec209` (handles renamed to `@dress-*`), i.e. the pre-#43 wording; new liveness/freeze/no-dirty-check rules merged 21:44 CET, after this room loaded.
- Dispatch: all-stages-at-once from `factory/DISPATCH.md`, sent by the human 20:36 CET; no human input after it. Workspace `/home/factory/dress`; result repo `/home/factory/dress/band-work/result`; checks under `band-work/checks/*/report.json`; room `170f5465-df93-42c5-9135-5eda821e2f62`.

## Timeline

| CET | Event |
|---|---|
| 20:36 | Human sends all-stages dispatch. |
| 20:37–20:41 | Architect starts; hands complete stage-1 spec to Challenger in 3 numbered parts; Challenger starts. |
| 20:45–20:46 | Builder/Innovator start; Architect posts a status to the human `@ivelikic` (see findings). |
| 20:50 | First commit `bb62e78` Architect (log store + export helpers); Challenger finds append never fsyncs -> `245e943` (20:53). |
| 20:56 | First official check `s1-01` (Innovator, host) -> `claimed stage: 1` (8/8), 20 min after dispatch. |
| 21:04–21:09 | `dbc2f10` Innovator HTTP service/Dockerfile/RUN.md; `s1-iso-01` (21:04), `s1-iso-02` (21:09, `dc46fce`). |
| 21:12–21:17 | `af19a5a`/`b0004ed`/`03adec8`/`3f81a2d`/`192167b` Innovator; `fda621d`/`15a98f7` Builder; `75de80b` Architect restores frozen stage-1 tree. |
| 21:15–21:16 | Challenger runs `s1-02` host and `s1-final` isolated on `3f81a2d` -> both claimed stage 1 (8/8). |
| 21:18 | Architect commits `stage-2/` copy `60100fc` (~42 min after dispatch) with no `stage-1-frozen` tag. |
| 21:19–21:24 | Architect adds `stage-2/dashboard.py` + `test_dashboard.py` (`9becd09`, `4a540b2`); Innovator adds `ecosystems.py` (`e6452fa`). |
| 21:26–21:27 | Architect commits stage-2 black-box/browser/import/export tests (`31f51f5`, `f569a2a`, `2873fed`). |
| 21:30–21:35 | `stage-2/server.py` ownership reassigned to Innovator, then Builder commits `bfbd030`; `03b4455` Architect fixture fix; Innovator's same-file commit attempt produced no commit. |
| 21:37–21:38 | `6eb2863`/`9520bd5` Innovator tests/cleanup; Challenger runs `s2-01` (21:38:45) and `s2-final` isolated (21:38:59) on `9520bd5` -> claimed stage 2 (s1 8/8, s2 12/12). |
| 21:39–21:40 | `234c00f` Architect copies `stage-2` -> `stage-3` 53 s after `s2-final`; no `stage-2-frozen` tag; stage-3 handoff to Challenger. |
| 21:43–21:51 | Stage-3 requirement list; `0785e19`/`c6e7777` Architect tests; `3be9b70`/`2aab46e` Innovator tests + local `world_3` script. |
| 22:02 | Band rehydrates fresh provider sessions for Architect, Innovator and Challenger after `role_fallback`/resume warnings (Builder kept its session). |
| 22:09 | `s3-01` host and `s3-final` isolated on `277550a` pass claimed stage 3 (8/8, 12/12, 6/6); tree had uncommitted `stage-3/server.py`. |
| 22:17 | Builder commits `acb6adc` (huge query integers -> 422; planner optimization); tree clean. |
| 22:21 | Challenger renames old isolated dir `s3-final-void-dirty-277550a`; runs `s3-02` host and `s3-final` isolated on `acb6adc` -> claimed stage 3 (8/8, 12/12, 6/6). |
| 22:23:29 | Last seat activity: Innovator reports "no remaining defects"; Architect replies to Innovator. No one does freeze/tag/copy or names a next action. |
| 22:32–22:33 | Band reaper stops all four idle runtimes (`idle owned runtime stopped (now dormant)`). |
| 22:44 | Operator stops `dress-*` sessions and logger; no human message sent. |

## End state

- **Stage reached: 3 claimed** (`s3-final` isolated, `claimed_stage: 3`, revision `acb6adc`, 22:21:58 CET; predicted stage-4 probe fails as expected). Stage 4 not started.
- **Not frozen:** no `stage-1-frozen`, `stage-2-frozen` or `stage-3-frozen` tag in the result repo; no `stage-4/` folder. Frozen-is-not-enforced for any stage.
- **Times:** dispatch -> first commit 14 min; -> first `claimed stage: 1` 20 min; -> stage-1 folder copied 42 min; -> `claimed stage: 2` 62 min; -> stage-2 copied to stage-3 64 min; -> `claimed stage: 3` 106 min (1h46m); total rehearsal 1h47m until stall. Not a 13 h run.
- **Stall:** 16+ min with all seats idle after stage-3 checks passed; Band stopped dormant runtimes 9–10 min after last activity. Nobody held the next action (freeze/copy); seats wake only when messaged.

## Work split

Commits (`git log`, 34 total, HEAD `acb6adc`): **Dress Architect — 16**: `bb62e78`, `4cbe6f0`, `245e943`, `6a65934`, `baad5d0`, `75de80b`, `60100fc`, `9becd09`, `4a540b2`, `31f51f5`, `f569a2a`, `2873fed`, `03b4455`, `234c00f`, `0785e19`, `c6e7777`. **Dress Innovator — 12**: `dbc2f10`, `dc46fce`, `af19a5a`, `b0004ed`, `03adec8`, `3f81a2d`, `192167b`, `e6452fa`, `6eb2863`, `9520bd5`, `3be9b70`, `2aab46e`. **Dress Builder — 6**: `fda621d`, `15a98f7`, `bfbd030`, `f5e0a20`, `277550a`, `acb6adc`. **Dress Challenger — 0** (no commits; no test files in `checks/` either — only reports/logs/counts/control).

Official check runs (10 runs, all pass for their stages):

- **Innovator — 3:** `s1-01` host 20:56 (`245e943`), `s1-iso-01` isolated 21:04 (`dbc2f10`), `s1-iso-02` isolated 21:09 (`dc46fce`); plus 3 exploratory `harness check` calls at 21:06.
- **Challenger — 7:** `s1-02` host 21:15 / `s1-final` isolated 21:16 (`3f81a2d`); `s2-01` host 21:38:45 / `s2-final` isolated 21:38:59 (`9520bd5`); `s3-01` host 22:09 (`277550a`, dirty tree); `s3-02` host 22:21:37 / `s3-final` isolated 22:21:58 (`acb6adc`).
- **Architect — 1 invocation at 21:13 CET** (per takeover note; opaque `execute` call, no report artifact in `checks/` and no `harness run` line in activity log; error/output not captured). Its logged 21:13 action was local `unittest` plus a verification handoff to Challenger.
- **Builder — 0.** Every report's `provenance` is `"working-tree"` — that is the harness's normal value for `--repo` runs (`harness/cli.py:450`), not a cleanliness indicator; check `git status` separately.

## What worked

- Spec-first handoff: 65 numbered stage-1 requirements; Challenger caught the missing fsync before the first check (`bb62e78` -> `245e943`).
- Stages claimed quickly: 20 min (1), 21 min (2), 30 min (3) from stage copy; all four seats contributed code/tests/verification; 34 commits in 1h47m; independent stage-1 quality audit passed 94/94 spec tests, kill -9 restart, and two `world_1` quarters scored 48.1/39.1 vs the starting policy (mean 43.6).
- Builder's net-risk planner and stage-3 planner optimization (`acb6adc`) beat the starting policy and fixed a max-volume timeout; Challenger voided a dirty `s3-final` dir and reran cleanly on the committed revision.
- No provider 429/error or explicit compaction event appeared in the activity log; session rehydration for 3 seats at 22:02 CET did not visibly break the work.

## Protocol breaks and findings

- **Architect wrote/committed code and tests outside recovery:** 16 commits included `stage-1/storage.py`, `stage-2/dashboard.py`, and ~10 acceptance-test/restore commits (mandate: implements only when recovery forces a fresh start; no recovery occurred).
- **Non-Challenger official checks:** Innovator ran 3 official checks (plus 3 `harness check` calls); one Architect invocation at 21:13 CET per takeover note (no artifact). Only Challenger should run them.
- **Checks on dirty worktrees:** `s1-01` ran while `stage-1/server.py` was uncommitted (committed `dbc2f10` 8 min later); `s3-01`/original `s3-final` ran with `M stage-3/server.py`; Challenger renamed that dir `s3-final-void-dirty-277550a` and reran on clean `acb6adc`. Clean-tree discipline was still not enforced before checking.
- **Challenger tests/commits missing:** Challenger wrote the numbered requirement lists and ran checks, but made 0 repo commits and left 0 test files in `checks/`; acceptance evidence is harness reports only (stage-2 reports cover just 12 shipped sample tests, not the dashboard/browser UI).
- **No freeze tags / copy without tag:** stage-1 copied to stage-2 at 21:18 and stage-2 copied to stage-3 at 21:39:52 with no tags; stage-3 passed checks at 22:21 but no tag or stage-4 copy followed. Stage-1 snapshot had to be identified by hash, not tag.
- **Liveness stall after stage 3:** after final status messages at 22:23:29 (Innovator -> Architect+Builder; Architect -> Innovator), all four turns ended; no seat held the freeze/copy/handoff action. Activity stayed silent; Band's reaper stopped all four runtimes at 22:32:24–22:33:39. Band seats only wake when messaged.
- **Concurrent edits / ownership churn:** stage-1 Builder reported live `server.py` edits at 21:05 while Innovator owned it; stage-2 `server.py` ownership flipped while Builder was mid-write (Builder `bfbd030` 21:35:04; Innovator same-file commit attempt produced no commit); stage-3 had uncommitted `server.py` edits during official checks.
- **Session/resume anomaly:** Band log showed repeated `role_fallback: instructions file could not be read`/`still unreadable` warnings; at 21:02:42–47 UTC fresh provider sessions replaced ones that "could not resume" for Architect, Innovator and Challenger (new sessions `ses_d6abc68e9`, `ses_d6abc7147`, `ses_d6abc5ff6`; Builder stayed on its original session). Cause unknown; verify mandates load in the submitted run.
- **Message to the human:** one room message addressed to `@ivelikic` (Igor) at ~20:46 CET: "Stage 1 verifier handoff is sent to @ivelikic/dress-challenger with the complete task, the full Stage 1 specification, result repository path, and official harness commands. Waiting for the verifier's numbered requirement list..." — a status update, no decision requested. No other human-directed message appeared; no seat asked the human a question or waited for a reply.
- **Idle gaps before the stall:** Challenger 13m11s session gap 19:53–20:06 UTC (session replaced 20:06:37), 9m wait 20:26–20:35, ~9m idle after 20:47; no 30-min gap before the final stall.

## Findings for issues

- **#35 (mandates):** merged #43 rules (architect no code/tests, Challenger-only official checks, clean committed tree, Challenger tests in `checks/`, verified freeze tag, liveness) directly address the breaks; follow-up evidence from this run: (1) after final acceptance the lead must *perform* freeze/tag/copy or name the next action before ending its turn — a status reply to a peer is not a next action; (2) require recording clean `git status` + revision at check time (report `provenance` is always `working-tree` for `--repo`); (3) verify mandate delivery despite `role_fallback` warnings; (4) after session rehydration, continue the turn with a full handoff; (5) make browser/dashboard verification appear in an accepted artifact, not only local runs.
- **#36 (runbook):** pre-dispatch/auth/quota/dispatch findings are in merged #44; this run adds: (1) a stalled run looks like all four runtimes dormant ~10 min after last activity — check `watch_run.sh` idle + `band activity`, do not message; (2) abort policy confirmed 05:30/06:00/no-abort-after-stage-1; a stall after stage 1 leaves the last claimed stage submit-able; (3) verify OpenCode/Band instruction-read warnings before dispatch; (4) capture raw check stdout (not only report dirs) for attribution when `execute`/`--body-file` activity lacks command text; (5) harness `provenance: working-tree` is normal for `--repo`, check `git status`.
- **#34 (quota):** DB copy at stop, sessions with cwd `/home/factory/dress/band-work/result` (8 sessions: Architect 2, Builder 1, Innovator 2, Challenger 3): **451,445,698 tokens total** — input 3,808,462, output 468,794, reasoning 877,358, cache read 446,191,904, cache write 99,180 — over 1.767 h (20:37:28–22:23:29 CET) = **255.5 Mtok/h whole run**. Per seat: Architect 163.3M (92.4 Mtok/h, 1.77 h), Builder 145.6M (89.6, 1.62 h), Innovator 98.4M (60.6, 1.62 h), Challenger 44.1M (26.2, 1.68 h). Rate accelerated after stage 1: ~351 Mtok/h from 20:17:35Z to 21:01:09Z (254.8M tokens in 43.6 min), then 207 Mtok/h to the end. Earlier snapshot 20:17:35Z: 119,459,653 tokens (178.7 Mtok/h over first 40 min). Last local dashboard reading 20:17:48Z (weekly 71.62%, rolling 6.40%, monthly 13.93%; resets 00:00Z/23:58Z); **no later dashboard reading was captured**, so burn/capacity cannot be recomputed from the dashboard. Warning: scaling the first reading's 5.1 weekly pts/h at 179M tok/h to the observed 255–351M tok/h would consume roughly 95–130% of the weekly window over 13 h; check the dashboard at the stage-2 point of the submitted run.

## Open

- Final dashboard quota reading (human action) and whether later-stage token acceleration persists in a full 13 h run; fallback provider remains optional per #34.
- Stage 4 is unproven in Band; the stage-3 -> stage-4 transition stopped before freeze/copy.
- Cause of `role_fallback: instructions file could not be read` and of the 22:02 CET session rehydration.
- No independent quality audit for stage 2/3 (only stage 1); harness passes do not cover hidden quarters or dashboard/browser checks.
