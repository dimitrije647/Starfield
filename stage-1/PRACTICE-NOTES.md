# Practice notes — stage-1 hardening and planner experiment (#62)

This branch (`dzigibauk/62-practice-hardening`, based on `practice-result`) is a
post-deadline practice experiment only. It is not submitted code and must not be copied
into a submitted stage folder.

## Edge-case decisions

- **Day bound and exact arithmetic.** The previous `2^53` `maxSafeInteger` cap is gone.
  All JSON integers are parsed as digits-only int64 values; a day is accepted up to
  `maxDay = MaxInt64 - 180`, the largest day for which the longest §9 fix-by band
  (`opened_day + 180`) still fits exactly in int64. Larger days (or values beyond int64)
  are `422 validation_failed`. Risk sums fit int64 comfortably at §2 maximum volume
  (54,000 open exposures × 25,000 max weight = 1.35e9; even 180,000 × 25,000 = 4.5e9).
  Tests cover severity-band boundaries, `maxDay`, `maxDay+1`, `MaxInt64` and `2^53`-scale
  values.
- **Reset uniqueness namespaces.** Ids and tokens are unique non-empty strings within
  their own namespaces: team ids among teams, deployment ids among deployments, advisory
  ids among advisories, and bearer tokens across all callers (team + feed/scanner/ops).
  Cross-namespace collisions (a `team_id` equal to a `deployment_id`, or a token equal to
  an id) are allowed: the spec defines separate lookups/errors for ids and for held tokens
  (`already_exists` vs `token_taken`) and never requires or defines an error for an id
  colliding with another kind of id or a token. Duplicate-within-namespace bodies are
  rejected; cross-namespace acceptance and within-namespace rejection are both tested.
- **Query integer syntax and order.** `limit` uses canonical decimal digits only:
  no leading zero (except `0`), sign, whitespace, decimal point or exponent, and must fit
  int64 before the `1..500` range check. A `deployment_id`/`after` combined with an invalid
  `limit` or malformed `after` returns `422 validation_failed`, not `404 not_found`: query
  validation is request validation and precedes the state check, consistent with §4's
  order (validation before "state the request needs"). Combined cases are covered by
  `TestQueryCombinedValidationOrder`.
- **Import validation of JSON null elements.** `validateSnapshot` now checks every pointer
  array element (deployments, advisories, exposures, plans, idempotency records) for
  `null` before dereferencing; non-pointer arrays reject zero-value entries through normal
  field validation. Snapshot records replayed from the log are also validated, and replay
  converts an apply panic on a corrupt record into an error so a bad last line is
  truncated and a bad middle line is fatal instead of crashing. Covered by
  `TestImportNullArrayElementsRejected` with checksums recomputed to bypass integrity and
  direct nil-pointer cases.
- **Torn final log line.** `TestReplayTornFinalLineAtEveryOffset` truncates the last
  committed log line at every byte offset (including a complete JSON object without its
  newline) and verifies replay keeps the earlier committed state, idempotency and truncates
  the tail cleanly. `TestReplaySemanticallyInvalidLastLineTruncated` covers a complete
  JSON line whose application would previously panic. External `restart_test.py` (SIGKILL
  + restart) also passes.

## Max-volume performance test

`TestMaxVolumePerformance` in `service_test.go` builds the §2 maximum data volume through
HTTP (20 teams, 300 deployments, 100 packages, 3,000 releases, 600 advisories, 30
packages per deployment, 54,000 open exposures, advanced to day 179) and times every
request with a 1 s limit: setup posts, `/summary`, all 108 `/exposures?limit=500` pages,
`POST /plans` with `slots: 1000` at day 0 and day 179, `GET /_test/export`,
`POST /_test/import` into a fresh server, idempotent replay after import, a restart from
the same data directory, and the first summary/exposures/replay after restart. It also
checks exposure ordering, plan validity/size, summary risk at day 0, overdue/risk growth
at day 179, and byte-identical export/import/restart results.

Observed locally on this machine (not a held score):

- `go test ./...`: PASS; `TestMaxVolumePerformance` total 1.33 s, restart replay ~55 ms.
- `taskset -c 0,1 env GOMAXPROCS=2 go test -count=1 -run TestMaxVolumePerformance`:
  PASS in 1.48 s, restart replay ~56 ms (2-vCPU approximation; not a full container).
- Challenger `-m volume` against the built binary: 1 passed in 1.79 s.
- Docker image built from `stage-1/Dockerfile`; container run with `--cpus=2 --memory=3g`:
  challenger `-m volume` 1 passed in 1.89–1.92 s, non-volume/non-policy 94 passed in
  0.93 s. Killing the max-volume container with SIGKILL and starting a new container on
  the same data dir preserved the day-0 summary byte-for-byte
  (`open_exposures: 54000`, `risk: 8112420`).
- Every timed request in the Go test (and the challenger volume test) answered < 1 s;
  `/plans slots=1000` and `/exposures` paging needed no hot-path rewrites beyond the
  planner's per-pair target computation.

## Planner experiment (SAMPLE results, not held scores)

The improved default `computePlan`:

1. Groups open exposures by `(deployment_id, package)` for deployments whose windows
   include the plan day.
2. For each pair, evaluates every released version newer than the running version and
   picks the target that closes the greatest total **priority weight** across all
   advisories on that pair (ties: more exposures closed, then oldest version), avoiding
   the starting policy's top-advisory-only partial closures. The per-pair interval-diff
   scan is O((releases + advisories × ranges × log releases)).
3. Ranks pairs by total priority weight closed, with a completeness bonus (`(open +
   closed)/open`, up to 2x) so a slot that clears the whole pair is preferred over one
   leaving another advisory open; tie-break is `deployment_id`, then package.
4. Priority weight is the §11 base `criticality × severity`, multiplied by:
   - exploitation risk: certain 10x when already exploited (`exploited_day ≤ day`);
     otherwise `1 + 4 × likelihood/1000` (likelihood per-mille, tempered because later
     days can still close it);
   - fix-by risk: 5x once overdue; otherwise a linear ramp toward 5x over the 7 days
     before `fix_by` (one maintenance week).
5. Rule 3/4 validity is unchanged: windowed deployments only, packages they run, released
   versions strictly newer, at most one upgrade per `(deployment, package)`, at most
   `slots`, and never under-fill while any windowed open exposure has a closing release.
   `TestPlannerRules3And4Randomized` checks 120 randomized multi-advisory states against
   §1 rules 3/4 and determinism; the unconditional challenger rule tests pass too.

Sample `world_1` quarters (`make_quarter(seed)` defaults, 90 days, played against the
built service, audited clean). Baseline losses were re-measured from the parent
`practice-result` binary at `dfa4c89`; `quarter_score` is
`held.quarter_score(improved_loss, baseline_loss)`:

| seed | baseline loss | improved loss | sample score |
|---:|---:|---:|---:|
| 1  | 71,929,400 | 44,659,011 | 37.9 |
| 2  | 71,666,129 | 34,979,136 | 51.2 |
| 3  | 79,355,806 | 37,523,985 | 52.7 |
| 4  | 65,829,032 | 36,028,641 | 45.3 |
| 5  | 69,922,675 | 32,010,817 | 54.2 |
| 7  | 80,301,721 | 45,447,143 | 43.4 |
| 11 | 73,894,441 | 44,422,906 | 39.9 |
| 13 | 64,628,261 | 36,044,939 | 44.2 |

Mean sample score over these 8 seeds: **46.1**. On the two seeds highlighted in the
practice log (7 and 11) the sample scores are 43.4 / 39.9; the dress-rehearsal note
reported ~48.1 / 39.1 sample scores, so this experiment is comparable on seed 11 and
somewhat behind on seed 7. These are fixed sample seeds, not held quarters; do not read
them as held Exposure scores.

Parameter exploration (sample seeds 7 and 11, then the 8-seed set for finalists) tried
likelihood coefficients 0–18, fix-by ramps 0/3/5/7/14/30 days, window-wait weighting
(reverted: much worse), raw-weight ranking (reverted: worse, ~40.9/36.0), and pair
completeness bonuses 0–200% (kept a principled up-to-2x full-clear bonus). The kept
settings (likelihood coefficient 4, 7-day ramp, completeness bonus) are generic heuristic
parameters from spec fields, with no ids, fixtures, endpoints or seed detection.

## Tests run

- `go vet ./...`, `gofmt -l .`, `git diff --check`: clean.
- `go test ./...`: PASS (all unit/integration/durability/perf tests).
- `taskset -c 0,1 env GOMAXPROCS=2 go test -count=1 -run TestMaxVolumePerformance`: PASS.
- Challenger suite against the worktree binary:
  - `-m "not volume and not policy"`: 94 passed (includes unconditional randomized rule
    3/4 tests `test_random_plan_obeys_rules`).
  - `-m volume`: 1 passed.
  - `restart_test.py` (SIGKILL + restart): PASS.
  - `-m policy` (opt-in exact §14 starting-policy comparison): 6 pass, 2 differ on seeds
    6 and 8 because the improved planner deliberately chooses better valid plans. The
    unconditional rule tests pass; exact starting-policy equality is kept as opt-in only
    and is expected not to hold for the improved planner.
