# Challenger acceptance evidence — Exposure Stage 1

Independent black-box acceptance evidence built from `spec/stage-1.md` alone (with
the harness's HTTP conventions for headers / idempotency keys / reset body). It does
not touch service code; it exercises whatever service is listening on `BASE_URL`.

## Files

- `REQUIREMENTS.md` — numbered checklist (R1…R86) of every testable requirement, each
  with its spec section.
- `test_spec.py` — pytest suite against a live service.
- `restart_test.py` — kill -9 durability + idempotency-across-restart script.
- `plan_oracle.py` — pure reference implementation of the §14 starting policy.
- `pytest.ini` — registers the `policy` and `volume` markers.
- `README.md` — this file.

## 1. Run the acceptance suite

There is a venv with `httpx` and `pytest` at
`starfield-buildathon-2026/.venv/bin/python`.

```bash
cd band-work/challenger

# collect only (validates syntax / collection without a service):
BASE_URL=http://127.0.0.1:8080 \
  ../../starfield-buildathon-2026/.venv/bin/python -m pytest --collect-only -q test_spec.py

# default fast suite (excludes the opt-in policy and volume checks):
BASE_URL=http://127.0.0.1:8080 \
  ../../starfield-buildathon-2026/.venv/bin/python -m pytest -q -m "not volume and not policy"

# opt-in §14 exact-policy comparison:
BASE_URL=http://127.0.0.1:8080 \
  ../../starfield-buildathon-2026/.venv/bin/python -m pytest -q -m policy

# opt-in data-volume performance check:
BASE_URL=http://127.0.0.1:8080 \
  ../../starfield-buildathon-2026/.venv/bin/python -m pytest -q -m volume
```

`BASE_URL` defaults to `http://127.0.0.1:8080`. Every test starts with
`POST /_test/reset`, so the suite needs an isolated service (it wipes state).

Markers live in `pytest.ini`:

- `policy` — the exact §14 starting-policy comparison is opt-in, because §14 is a
  starting point and a valid-but-better planner may differ. The §1 rule 3/4 validity
  checks run unconditionally on every randomized scenario.
- `volume` — the §2 maximum-data-volume performance check is opt-in because building
  3,000 releases, 600 advisories and 300 scans takes time.

Response assertions project onto the fields the spec names, so extra response fields
are allowed; only the idempotent replay checks require the first response body to be
identical.

## 2. Run the restart / durability check

```bash
SERVICE_CMD="./service --port \$PORT --data \$DATA_DIR" \
PORT=18080 DATA_DIR=/tmp/opencode/exp-data \
  ../../starfield-buildathon-2026/.venv/bin/python restart_test.py
```

`SERVICE_CMD` is a shell command that starts the service listening on `$PORT` and
storing state under `$DATA_DIR` (default: a fresh directory from `tempfile.mkdtemp()`).
The script starts it, writes state through day 5, `kill -9`s its process group, waits
for the port to be free, restarts it on the same `DATA_DIR`, and verifies the state, the
highest accepted day and idempotent replays survived. Exit 0 on success. Service output
goes to `$SERVICE_LOG` (default: a fresh temporary file).

## 3. The §14 oracle

```python
import plan_oracle as oracle
upgrades = oracle.policy(deployments, advisories, exposures, releases, day=0, slots=5)
```

`policy(...)` is a pure function (state in, plan out) implementing §14 exactly: it
ranks open, closable, in-window exposures by weight (desc), tie-breaks on
`deployment_id` then `advisory_id`, dedups per `(deployment, package)`, and picks the
oldest released version newer than the running one that lies outside every range of
the advisory. `slots=0` returns `[]`.

## Notes

- §14 is explicitly *"a starting point, not a requirement"* — a service that plans
  better is allowed to differ. The hard acceptance criteria are §1 rules 3 and 4, which
  `test_spec.py` checks in `assert_valid_plan` on every plan, including the randomized
  scenarios. The exact oracle match is behind `-m policy` and compares upgrades as
  sorted lists.
- State-transfer compatibility: `POST /_test/import` must also accept documents exported
  by the previous stage's service (the harness upgrades a running service by moving
  its export into the next stage's service). Do not assume the import format is only
  your own stage's export.
- §12 stored refusals: by the §4 check order, `stale_time` and state refusals (409s and
  `POST /tokens` unknown-team 404) are stored and replayed; 401/403/path-404/body-422
  occur before the repeated-key check and are deliberately not tested either way.
