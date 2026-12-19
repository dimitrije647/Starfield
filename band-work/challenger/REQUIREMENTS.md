# REQUIREMENTS.md — Exposure Stage 1 acceptance checklist

Every testable requirement in `challenges/exposure/spec/stage-1.md`, numbered and
referenced by section (R1–R86). Each `R` below is exercised by one or more tests in
`test_spec.py` (a test's docstring names its R-number) or by `restart_test.py`.

## §1 Scope (rules that bind every operation)

- **R1** (§1 rule 1) What a deployment runs is what its latest scan reported; nothing
  else changes it. A plan must not change what a deployment runs.
- **R2** (§1 rule 2) A deployment is exposed to an advisory exactly while it runs the
  advisory's package at a version inside one of its ranges.
- **R3** (§1 rule 3) A plan upgrades only deployments whose windows include the day, only
  packages the deployment runs, only to a released version newer than the one it runs;
  at most `slots` upgrades; at most one per deployment and package.
- **R4** (§1 rule 4) A plan makes fewer than `slots` upgrades only when no further
  rule-3 upgrade would close an open exposure.
- **R5** (§1 rule 5) An exposure's fix-by day is set when it opens and never changes.

## §2 Delivery and deployment

- **R6** (§2) Deliver an HTTP service, a `Dockerfile`, and a `RUN.md` with a build+start
  command. *Not HTTP-observable; checked by the harness build, not by these tests.*
- **R7** (§2) State survives a restart, including `kill -9` (no chance to shut down);
  every response already sent stays true. → `restart_test.py`.
- **R8** (§2) Resource limits: 2 vCPU / 3 GiB, start ≤ 60 s, up to 50 concurrent
  requests, per-request timeout 1 s (10 s for `/_test/reset` and `/_test/import`), no
  outbound network at run time, data-volume caps (20 teams, 300 deployments, 100
  packages, 3000 releases, 600 advisories, 30 packages/deployment, 180 days).
  Concurrency and the data-volume performance are tested (R86 is the opt-in volume
  test); the remaining resource limits are harness-measured.

## §3 Days and versions

- **R9** (§3) Every state-changing request carries `day`, an integer ≥ 0, taken from the
  request and never from a clock.
- **R10** (§3) A request whose `day` is lower than the highest accepted day is refused
  `409 stale_time`, changing nothing.
- **R11** (§3) The highest accepted day rises only with a `200` or `201` response
  (including: a refusal at a higher day must not raise it).
- **R12** (§3) Day `d` is in a deployment's windows when `d mod 7` is one of its `windows`.
- **R13** (§3) A version is `MAJOR.MINOR.PATCH`: three non-negative integers of at most
  9 digits each, separated by dots, no leading zero (`0` allowed), nothing else.
- **R14** (§3) Versions compare component by component as numbers (`1.10.0` > `1.9.0`).
- **R15** (§3) Any other text where a version is expected is `422 validation_failed`
  (including in a scan, before the `409 unknown_release` state check).
- **R16** (§3) A range is `{"introduced": <version|null>, "fixed": <version|null>}`; `v`
  is inside iff (introduced null or `v` ≥ introduced) and (fixed null or `v` < fixed).
- **R17** (§3) When both bounds are versions, `introduced` is older than `fixed`.
- **R18** (§3) Package name matches `^[a-z0-9][a-z0-9-]{0,63}$`.
- **R19** (§3) Ids (`team_id`, `deployment_id`, `advisory_id`) match
  `^[A-Za-z0-9_.:-]{1,64}$`.
- **R20** (§3) Where names/ids give an order they compare as strings, char by char.

## §4 Runtime contract

- **R21** (§4) `GET /health` returns `200`.
- **R22** (§4) Errors are `{"error": {"code": "<code>", "message": "<text>"}}`; the
  message is a string.
- **R23** (§4) Malformed body (including non-JSON, a JSON array or JSON null), missing
  field, wrong type or out-of-range value → `422 validation_failed`.
- **R24** (§4) A body, or an object inside it, with a field not named for it →
  `422 validation_failed`.
- **R25** (§4) An unknown id in a path → `404 not_found`.
- **R26** (§4) Check order, first failure wins: (1) token → (2) what the caller may do →
  (3) ids in the path → (4) the body → (5) a repeated key (§12) → (6) `stale_time` (§3)
  → (7) the state the request needs.
- **R27** (§4) `POST /_test/reset` replaces all state and returns `204`; invalid body →
  `422`, changing nothing.
- **R28** (§4) Reset body `{teams, deployments, feed_token, scanner_token, ops_token}`:
  ids and tokens unique non-empty strings (across teams, deployments and all tokens);
  `criticality` 1–5; `windows` non-empty list of distinct ints 0–6; every deployment's
  `team_id` is a listed team.
- **R29** (§4) After reset the highest accepted day is 0 and there are no releases,
  advisories, scans or plans.

## §5 Callers

- **R30** (§5) Every endpoint except `/health` and `/_test/` requires
  `Authorization: Bearer <token>` (GETs too).
- **R31** (§5) Missing or unknown token → `401 unauthenticated`.
- **R32** (§5) Known token not allowed to make the call → `403 forbidden` (including
  team POSTs, ops scans, and feed/scanner reads of `/exposures`).
- **R33** (§5) Caller permissions: feed publishes releases/advisories and flags
  exploited; scanner reports scans; team reads its own deployments and their exposures;
  ops asks for plans, changes deployments, gives tokens, reads every deployment /
  exposure / advisory and the summary.
- **R34** (§5) Another team's deployment is `404 not_found` to a team, not `403`.
- **R35** (§5) `POST /tokens` (ops): body names `token`+`day` and exactly one of
  `role` (`feed` or `scanner` only; anything else such as `ops` is `422`) or `team_id`;
  anything else `422`; unknown team `404`; a token any caller holds **or has held**
  (including a retired reset token) is `409 token_taken`; old token becomes unknown;
  the answer does not repeat the token.
- **R36** (§5) Token rotation: from then on the caller's old token is unknown and the
  new one acts as that caller.

## §6 Releases

- **R37** (§6) `POST /releases` (feed) `201` with
  `{"release": {"package", "version", "day"}}`.
- **R38** (§6) A package exists once it has a release.
- **R39** (§6) Releasing an already-released package+version → `409 already_released`.

## §7 Advisories

- **R40** (§7) `POST /advisories` (feed) `201` with
  `{"advisory": {advisory_id, package, ranges, severity, likelihood, published_day,
  exploited_day: null}}`.
- **R41** (§7) `ranges` holds 1 to 10 ranges.
- **R42** (§7) `severity` 0–100; `likelihood` 0–1000 (per mille).
- **R43** (§7) The package need not have a release yet.
- **R44** (§7) Known `advisory_id` → `409 already_exists`.
- **R45** (§7) `POST /advisories/{id}/exploited` (feed) `200`, sets `exploited_day`.
- **R46** (§7) Already-flagged advisory → `409 already_exploited`.
- **R47** (§7) `GET /advisories/{id}` (ops) → `{"advisory": {...}}`.

## §8 Deployments and scans

- **R48** (§8) `POST /deployments/{id}/scans` (scanner) `200` `{"deployment": {...}}`.
- **R49** (§8) The list replaces everything the deployment runs; an empty list means it
  runs nothing.
- **R50** (§8) A package listed twice → `422 validation_failed`.
- **R51** (§8) A package+version not released → `409 unknown_release`.
- **R52** (§8) `GET /deployments/{id}` (team own / ops) returns
  `{deployment_id, team_id, criticality, windows, packages, last_scan_day}`; `packages`
  in package order; `last_scan_day` `null` before the first scan.
- **R53** (§8) `POST /deployments/{id}/changes` (ops) carries `day` and at least one of
  `criticality`/`windows`, each as in §4.
- **R54** (§8) From the change's `day` on, the deployment has the new values (record,
  weights, later plans — including a windows change enabling or removing a later plan's
  upgrade on a given day).
- **R55** (§8) A change does not move the fix-by day of an already-open exposure.

## §9 Exposures

- **R56** (§9) Exposure fields:
  `{deployment_id, advisory_id, package, version, opened_day, fix_by, exploited, overdue}`.
- **R57** (§9) Opens on the day rule 2 starts to hold (via scan or publication); closes
  the day it stops; a re-open is a new exposure (new `opened_day`).
- **R58** (§9) `fix_by = opened_day + 7` (sev ≥ 90), `+30` (70–89), `+90` (40–69),
  `+180` (< 40).
- **R59** (§9) `exploited` true once the advisory has an `exploited_day`.
- **R60** (§9) `overdue` true when the highest accepted day > `fix_by`.
- **R61** (§9) `GET /exposures` → `{"exposures": [...], "has_more": bool}`: open
  exposures in `deployment_id` then `advisory_id` order; a team sees only its own.
- **R62** (§9) Query `deployment_id` filters; unknown, or another team's to a team →
  `404 not_found`.
- **R63** (§9) Query `limit` 1–500 (default 100, so 101+ exposures return 100 and
  `has_more: true`); outside → `422 validation_failed`.
- **R64** (§9) Query `after` = `<deployment_id>/<advisory_id>`; anything not two ids
  joined by `/` → `422`; `has_more` drives pagination; a valid `after` pair need not
  exist and continues from its sort position.
- **R65** (§10) `POST /plans` (ops) `201` `{"plan": {"day", "slots", "upgrades": [...]}}`
  with each upgrade `{deployment_id, package, version}`.
- **R66** (§10) `slots` is an integer 0–1000.
- **R67** (§10) One plan per day: a repeat day → `409 already_planned`.
- **R68** (§10) Plans follow §1 rules 3 and 4 (see R3/R4).
- **R69** (§11) Weight on day `d` = `criticality(d) × severity × (10 if exploited_day ≤ d
  else 1) × (5 if d > fix_by else 1)`.
- **R70** (§11) `GET /summary` (ops) as of the highest accepted day:
  `{day, open_exposures, overdue, exploited_open, risk}`; `exploited_open` counts open
  exposures with `exploited` true; `risk` is the sum of open-exposure weights.

## §12 Retries (idempotency)

- **R71** (§12) `POST /releases`, `/advisories`, `/advisories/{id}/exploited`,
  `/deployments/{id}/scans`, `/deployments/{id}/changes`, `/tokens`, `/plans` require an
  `Idempotency-Key` header of 1–200 chars; missing or invalid → `422 validation_failed`.
- **R72** (§12) Keys are scoped to the caller, not its token: a caller keeps its keys
  across a token rotation; different callers' key namespaces are independent.
- **R73** (§12) Repeating a request with the same key and body returns the first response
  (status and body) and changes nothing.
- **R74** (§12) A first response that was a refusal is replayed too (see R84 for which
  refusals are stored).
- **R75** (§12) The same key with a different body or on a different path →
  `409 idempotency_key_reuse` (including when the different body has a stale day:
  key-reuse check precedes `stale_time`).
- **R76** (§12) A repeat is recognised before the `stale_time` check.
- **R77** (§12) A repeat is recognised after a container restart. → `restart_test.py`.
- **R78** (§13) `GET /_test/export` returns a JSON document.
- **R79** (§13) `POST /_test/import` restores the service and returns `204`.
- **R80** (§13) Export/import round-trips teams/deployments/tokens, every release,
  advisory, scan, change, new token, exposure, plan, the highest accepted day (verified at
  day > 0, after which a stale request is still `409 stale_time`), and the completed §12
  responses; after import the service behaves as the exporter would have.
- **R81** (§13) Importing a document the service did not produce → `422 validation_failed`,
  changing nothing (the earlier state, including earlier releases, still exists).
- **R82** (§14) Reference policy (opt-in `@pytest.mark.policy`, compared as sorted
  upgrade lists so a valid-but-better service may differ): list each open exposure on a
  deployment whose windows include the day and which some released version newer than
  the running one would close; rank by weight desc, tie-break lower `deployment_id` then
  lower `advisory_id`; add, per `(deployment, package)`, the oldest released version newer
  than the running one that lies outside every range of the advisory; stop at `slots` or
  list end. Implemented as `plan_oracle.py`. Rule 3/4 validity checks (R3/R4) stay
  unconditional. The randomized scenarios use several teams, days > 0, windows that
  include and exclude the day, and deliberate weight ties.

## Additional combined requirements

- **R83** (§9) While an exposure remains open across a scan that changes the running
  version to another version inside the same advisory's ranges, the exposure persists
  with the same `opened_day` and `fix_by` and the new `version`.
- **R84** (§4, §12) Which refusals are stored, per the §4 check order: failures occurring
  after the repeated-key check — `stale_time` refusals and state refusals (409s, and
  `POST /tokens` unknown-team 404) — are stored and replayed with their first response.
  Failures before the key check (401 authentication, 403 permission, path 404, body 422)
  precede the key check and are deliberately not asserted either way.
- **R85** (§12) Replaying `POST /plans` returns the original plan response unchanged even
  after later state changes; replaying `POST /tokens` returns its original response
  without re-applying the rotation.
- **R86** (§2) At the §2 maximum data volume (20 teams, 300 deployments, 100 packages,
  3000 releases, 600 advisories, 30 packages/deployment), every request — including
  paging `/exposures`, `GET /summary`, and `POST /plans` with `slots: 1000` — answers
  under 1 s.
