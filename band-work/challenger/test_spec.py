"""Challenger acceptance tests for Exposure stage 1 (black-box, spec-only).

Each test drives the service over HTTP, taking the base URL from `BASE_URL`
(default http://127.0.0.1:8080). Every test starts with `POST /_test/reset`
(the autouse fixture), builds state through the public API, and asserts on the
status, `error.code` and response fields the spec defines. Extra response fields
are allowed: assertions project onto the spec's fields. A test's docstring names
the requirement(s) (R-numbers) it exercises; see REQUIREMENTS.md.

Markers (registered in pytest.ini):
  policy — opt-in exact comparison against the §14 starting policy
  volume — opt-in performance check at the §2 maximum data volume

Run:
  BASE_URL=http://127.0.0.1:8080 .venv/bin/python -m pytest -q \\
      -m "not volume and not policy"
  BASE_URL=http://127.0.0.1:8080 .venv/bin/python -m pytest -q -m policy
  BASE_URL=http://127.0.0.1:8080 .venv/bin/python -m pytest -q -m volume
"""
from __future__ import annotations

import os
import random
import sys
import time
import uuid
from concurrent.futures import ThreadPoolExecutor

import httpx
import pytest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import plan_oracle as oracle  # noqa: E402

BASE_URL = os.environ.get("BASE_URL", "http://127.0.0.1:8080")

TEAMS = [
    {"team_id": "t1", "token": "team-token-t1"},
    {"team_id": "t2", "token": "team-token-t2"},
]
DEPLOYMENTS = [
    {"deployment_id": "d1", "team_id": "t1", "criticality": 3, "windows": [0, 3]},
    {"deployment_id": "d2", "team_id": "t2", "criticality": 5, "windows": [0, 1, 2, 3, 4, 5, 6]},
    {"deployment_id": "d3", "team_id": "t1", "criticality": 1, "windows": [0]},
]
FEED = "feed-token"
SCANNER = "scanner-token"
OPS = "ops-token"


def fleet_body(**changes):
    body = {
        "teams": [dict(t) for t in TEAMS],
        "deployments": [dict(d) for d in DEPLOYMENTS],
        "feed_token": FEED,
        "scanner_token": SCANNER,
        "ops_token": OPS,
    }
    body.update(changes)
    return body


def new_key() -> str:
    return uuid.uuid4().hex


# ---- fixtures ---------------------------------------------------------------------------


@pytest.fixture
def client():
    with httpx.Client(base_url=BASE_URL.rstrip("/"), timeout=5.0) as c:
        yield c


@pytest.fixture(autouse=True)
def _reset(client):
    assert do_reset(client, fleet_body()) == 204


def do_reset(client, body) -> int:
    return client.post("/_test/reset", json=body).status_code


# ---- request helpers --------------------------------------------------------------------


def post(client, token, path, body, key=None, key_header=True):
    headers = {}
    if token is not None:
        headers["Authorization"] = f"Bearer {token}"
    if key_header:
        headers["Idempotency-Key"] = key if key is not None else new_key()
    return client.post(path, json=body, headers=headers)


def post_raw(client, token, path, content, key=None):
    headers = {
        "Authorization": f"Bearer {token}",
        "Idempotency-Key": key if key is not None else new_key(),
        "Content-Type": "application/json",
    }
    return client.post(path, content=content, headers=headers)


def get(client, token, path, **params):
    headers = {} if token is None else {"Authorization": f"Bearer {token}"}
    return client.get(path, headers=headers, params=params or None)


def project(got, want):
    """Only the fields `want` names, at every depth; extra response fields are allowed."""
    if isinstance(want, dict) and isinstance(got, dict):
        return {name: project(got.get(name, "(missing)"), part)
                for name, part in want.items()}
    if isinstance(want, list) and isinstance(got, list) and len(got) == len(want):
        return [project(one, part) for one, part in zip(got, want)]
    return got


def assert_same_fields(got, want):
    projected = project(got, want)
    assert projected == want, f"fields differ: got {projected!r}, want {want!r}"


def check_err(resp, status, code):
    assert resp.status_code == status, f"expected {status}, got {resp.status_code}: {resp.text}"
    body = resp.json()
    assert isinstance(body, dict) and isinstance(body.get("error"), dict), body
    assert body["error"].get("code") == code, body
    assert isinstance(body["error"].get("message"), str), body
    return resp


def ok(resp, status):
    assert resp.status_code == status, f"expected {status}, got {resp.status_code}: {resp.text}"
    return resp.json()


def summary(client):
    return ok(get(client, OPS, "/summary"), 200)


def exposures(client, token=OPS, **params):
    return ok(get(client, token, "/exposures", **params), 200)


def upgrades_as_tuples(upgrades):
    return sorted((u["deployment_id"], u["package"], u["version"]) for u in upgrades)


# ---- scenario helpers -------------------------------------------------------------------


def setup_libz(client, *, day=0, severity=75, likelihood=100, deployment="d1", run="1.0.0"):
    """Release libz 1.0.0/1.2.0, publish advisory A1 [1.0.0,1.2.0), scan `deployment`."""
    for v in ("1.0.0", "1.2.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": day}), 201)
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
        "severity": severity, "likelihood": likelihood, "day": day}), 201)
    ok(post(client, SCANNER, f"/deployments/{deployment}/scans",
            {"day": day, "packages": [{"package": "libz", "version": run}]}), 200)


def assert_valid_plan(plan, deployments, running, releases, advisories, day, slots,
                      open_exposures):
    """Hold a service plan to §1 rules 3 and 4 (the hard contract, not the §14 policy)."""
    upgrades = plan["upgrades"]
    assert isinstance(upgrades, list)
    assert len(upgrades) <= slots, f"{len(upgrades)} upgrades > {slots} slots"
    done = set()
    for u in upgrades:
        dep, pkg, ver = u["deployment_id"], u["package"], u["version"]
        assert dep in deployments, f"plan names unknown deployment {dep}"
        assert day % 7 in deployments[dep]["windows"], \
            f"{dep} outside its windows on day {day}"
        assert pkg in running.get(dep, {}), f"{dep} does not run {pkg}"
        assert ver in releases.get(pkg, []), f"{pkg} {ver} not released"
        assert oracle.version_key(ver) > oracle.version_key(running[dep][pkg]), \
            f"{pkg} {ver} not newer than {running[dep][pkg]}"
        assert (dep, pkg) not in done, f"{dep} {pkg} upgraded twice"
        done.add((dep, pkg))
    if len(upgrades) < slots:  # rule 4: only stop early when nothing closable remains
        closable = set()
        for e in open_exposures:
            dep, pkg = e["deployment_id"], e["package"]
            if day % 7 not in deployments[dep]["windows"] or (dep, pkg) in done:
                continue
            adv = advisories[e["advisory_id"]]
            run_v = running[dep][pkg]
            if any(oracle.version_key(v) > oracle.version_key(run_v)
                   and not oracle.inside(v, adv["ranges"]) for v in releases.get(pkg, [])):
                closable.add((dep, pkg))
        assert not closable, f"plan under-full: {closable} would close an exposure"


# ---- §4 runtime / health ----------------------------------------------------------------


def test_health(client):
    """R21 — GET /health returns 200."""
    assert client.get("/health").status_code == 200


def test_reset_204_and_empty_state(client):
    """R27, R29 — reset returns 204; afterwards day 0 and no releases/scans/advisories/plans."""
    assert_same_fields(summary(client), {
        "day": 0, "open_exposures": 0, "overdue": 0, "exploited_open": 0, "risk": 0})
    assert_same_fields(exposures(client), {"exposures": [], "has_more": False})
    dep = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]
    assert dep["packages"] == [] and dep["last_scan_day"] is None
    # no releases: a scan naming a never-released package is refused
    check_err(post(client, SCANNER, "/deployments/d1/scans",
                   {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}),
              409, "unknown_release")


def test_reset_invalid_body_422_changes_nothing(client):
    """R27, R28 — an invalid reset body is 422 and leaves the fleet untouched."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    bad = fleet_body(deployments=[{"deployment_id": "d1", "team_id": "t1",
                                   "criticality": 9, "windows": [0]}])
    check_err(client.post("/_test/reset", json=bad), 422, "validation_failed")
    # the earlier state survived the refused reset
    assert summary(client)["day"] == 0
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}),
              409, "already_released")


def test_reset_unknown_field_422(client):
    """R24, R28 — unknown fields at any level of the reset body are 422."""
    for body in (
        fleet_body(extra=1),
        {**fleet_body(), "teams": [
            {"team_id": "t1", "token": "team-token-t1", "junk": 1},
            {"team_id": "t2", "token": "team-token-t2"}]},
        {**fleet_body(), "deployments": [{"deployment_id": "d1", "team_id": "t1",
                                          "criticality": 3, "windows": [0], "junk": 1}]},
    ):
        check_err(client.post("/_test/reset", json=body), 422, "validation_failed")


def test_reset_field_validation(client):
    """R28, R19 — criticality 1..5; windows non-empty distinct 0..6; every deployment's
    team listed; ids/tokens unique non-empty strings; missing fields."""
    cases = [
        fleet_body(deployments=[{"deployment_id": "d1", "team_id": "t1",
                                 "criticality": 0, "windows": [0]}]),    # criticality < 1
        fleet_body(deployments=[{"deployment_id": "d1", "team_id": "t1",
                                 "criticality": 6, "windows": [0]}]),    # criticality > 5
        fleet_body(deployments=[{"deployment_id": "d1", "team_id": "t1",
                                 "criticality": 3, "windows": []}]),     # empty windows
        fleet_body(deployments=[{"deployment_id": "d1", "team_id": "t1",
                                 "criticality": 3, "windows": [0, 0]}]),  # duplicate window
        fleet_body(deployments=[{"deployment_id": "d1", "team_id": "t1",
                                 "criticality": 3, "windows": [7]}]),    # window > 6
        fleet_body(deployments=[{"deployment_id": "d1", "team_id": "tNOPE",
                                 "criticality": 3, "windows": [0]}]),    # unknown team
        fleet_body(teams=[{"team_id": "t1", "token": "dup"},
                          {"team_id": "t2", "token": "dup"}]),           # duplicate token
        {k: v for k, v in fleet_body().items() if k != "ops_token"},     # missing field
        fleet_body(teams=[{"team_id": "t1", "token": "a"},
                          {"team_id": "t1", "token": "b"},
                          {"team_id": "t2", "token": "c"}]),             # duplicate team_id
        fleet_body(deployments=[{"deployment_id": "d1", "team_id": "t1",
                                 "criticality": 3, "windows": [0]},
                                {"deployment_id": "d1", "team_id": "t2",
                                 "criticality": 4, "windows": [1]}]),    # duplicate deployment_id
        fleet_body(teams=[{"team_id": "t1", "token": FEED},
                          {"team_id": "t2", "token": "team-token-t2"}]),  # token == feed_token
        fleet_body(teams=[{"team_id": "t1", "token": ""},
                          {"team_id": "t2", "token": "team-token-t2"}]),  # empty token
        fleet_body(deployments=[{"deployment_id": "bad id", "team_id": "t1",
                                 "criticality": 3, "windows": [0]}]),    # bad deployment id
    ]
    for body in cases:
        check_err(client.post("/_test/reset", json=body), 422, "validation_failed")


def test_malformed_body_422(client):
    """R23 — a non-JSON, JSON-array or JSON-null body is 422 validation_failed."""
    for content in (b"{not json", b"[]", b"null"):
        check_err(post_raw(client, FEED, "/releases", content), 422, "validation_failed")


# ---- §5 callers / auth ------------------------------------------------------------------


def test_auth_missing_and_unknown_401(client):
    """R30, R31 — missing or unknown token is 401 unauthenticated, including on GETs."""
    for headers in ({}, {"Authorization": "Bearer nope"}):
        r = client.post("/releases", json={"package": "libz", "version": "1.0.0", "day": 0},
                        headers={**headers, "Idempotency-Key": new_key()})
        check_err(r, 401, "unauthenticated")
    for path in ("/summary", "/exposures", "/deployments/d1", "/advisories/A1"):
        check_err(get(client, None, path), 401, "unauthenticated")
        check_err(get(client, "nope", path), 401, "unauthenticated")


def test_wrong_role_403(client):
    """R32, R33 — a known token not allowed to make the call is 403 forbidden."""
    check_err(post(client, SCANNER, "/releases",
                   {"package": "libz", "version": "1.0.0", "day": 0}), 403, "forbidden")
    check_err(post(client, OPS, "/releases",
                   {"package": "libz", "version": "1.0.0", "day": 0}), 403, "forbidden")
    check_err(get(client, FEED, "/summary"), 403, "forbidden")
    check_err(get(client, SCANNER, "/deployments/d1"), 403, "forbidden")
    check_err(post(client, FEED, "/plans", {"day": 0, "slots": 1}), 403, "forbidden")
    check_err(post(client, FEED, "/deployments/d1/changes",
                   {"day": 0, "criticality": 4}), 403, "forbidden")
    # a team may only read its own deployments/exposures, never POST elsewhere
    team = "team-token-t1"
    check_err(post(client, team, "/releases",
                   {"package": "libz", "version": "1.0.0", "day": 0}), 403, "forbidden")
    check_err(post(client, team, "/plans", {"day": 0, "slots": 1}), 403, "forbidden")
    check_err(post(client, team, "/tokens",
                   {"role": "feed", "token": "x", "day": 0}), 403, "forbidden")
    check_err(post(client, team, "/deployments/d1/scans",
                   {"day": 0, "packages": []}), 403, "forbidden")
    check_err(post(client, team, "/deployments/d1/changes",
                   {"day": 0, "criticality": 4}), 403, "forbidden")
    # ops does not scan; feed/scanner do not read exposures
    check_err(post(client, OPS, "/deployments/d1/scans",
                   {"day": 0, "packages": []}), 403, "forbidden")
    check_err(get(client, FEED, "/exposures"), 403, "forbidden")
    check_err(get(client, SCANNER, "/exposures"), 403, "forbidden")


def test_team_permissions(client):
    """R33, R34 — team reads its own deployment/exposures; another team's is 404, not 403."""
    assert ok(get(client, "team-token-t1", "/deployments/d1"), 200)
    check_err(get(client, "team-token-t2", "/deployments/d1"), 404, "not_found")
    assert ok(get(client, "team-token-t1", "/exposures"), 200)["has_more"] is False
    check_err(get(client, "team-token-t1", "/advisories/A1"), 403, "forbidden")
    check_err(get(client, "team-token-t1", "/summary"), 403, "forbidden")


# ---- §4 check order ---------------------------------------------------------------------


def test_order_token_before_body(client):
    """R26 — an unknown token is 401 even when the body is also invalid."""
    r = client.post("/releases", json={"package": "libz"},
                    headers={"Authorization": "Bearer nope", "Idempotency-Key": new_key()})
    check_err(r, 401, "unauthenticated")


def test_order_role_before_body(client):
    """R26 — a caller without permission is 403 before body validation."""
    check_err(post(client, SCANNER, "/releases", {"package": "libz"}), 403, "forbidden")


def test_order_role_before_id(client):
    """R26 — a caller without permission is 403 before path-id lookup."""
    check_err(get(client, SCANNER, "/deployments/does-not-exist"), 403, "forbidden")


def test_order_id_before_body(client):
    """R26 — an unknown id in the path is 404 before body validation."""
    check_err(post(client, FEED, "/advisories/NOPE/exploited", {}), 404, "not_found")


def test_order_body_before_repeated_key(client):
    """R26 — body validation (422) precedes the repeated-key check (409)."""
    key = new_key()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
           key=key), 201)
    # same key, different and *invalid* body -> 422 (body first), not 409 reuse
    check_err(post(client, FEED, "/releases", {"package": "libz"}, key=key), 422,
              "validation_failed")


def test_order_body_before_stale(client):
    """R26 — body validation precedes stale_time."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 5}), 201)
    # invalid version AND stale day -> 422 (body first), not 409 stale_time
    check_err(post(client, FEED, "/releases",
                   {"package": "libz", "version": "1.0", "day": 3}), 422, "validation_failed")


def test_order_stale_before_state(client):
    """R26, R10 — stale_time precedes the state check (already_released)."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 5}), 201)
    # already_released AND stale day -> stale_time wins
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 3}),
              409, "stale_time")


def test_order_repeat_before_stale(client):
    """R76 — a repeated request is replayed before the stale_time check."""
    key = new_key()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
           key=key), 201)
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 5}), 201)
    r = post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
             key=key)
    assert r.status_code == 201 and r.json()["release"]["version"] == "1.0.0"
    assert summary(client)["day"] == 5  # the replay changed nothing


def test_order_key_reuse_before_stale(client):
    """R26, R75, R76 — same key with a different body at a stale day is key reuse,
    not stale_time."""
    key = new_key()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
           key=key), 201)
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 10}), 201)
    check_err(post(client, FEED, "/releases",
                   {"package": "libz", "version": "1.2.0", "day": 5}, key=key),
              409, "idempotency_key_reuse")
    assert summary(client)["day"] == 10


# ---- §3 days and versions ---------------------------------------------------------------


def test_day_validation(client):
    """R9 — day must be a non-negative integer; wrong type / negative / missing is 422."""
    for body in (
        {"package": "libz", "version": "1.0.0", "day": -1},
        {"package": "libz", "version": "1.0.0", "day": "0"},
        {"package": "libz", "version": "1.0.0", "day": 1.5},
        {"package": "libz", "version": "1.0.0"},
    ):
        check_err(post(client, FEED, "/releases", body), 422, "validation_failed")


def test_stale_time_refused_and_day_unchanged(client):
    """R10, R11 — a lower day is 409 stale_time and does not raise the highest accepted day."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 4}), 201)
    assert summary(client)["day"] == 4
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 2}),
              409, "stale_time")
    assert summary(client)["day"] == 4


def test_refused_higher_day_does_not_raise_day(client):
    """R11 — a refusal at a higher day does not raise the highest accepted day."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    check_err(post(client, FEED, "/releases",
                   {"package": "libz", "version": "1.0.0", "day": 10}),
              409, "already_released")
    assert summary(client)["day"] == 0
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 5}), 201)
    assert summary(client)["day"] == 5


def test_version_valid(client):
    """R13 — three components, 0..9 digits each, no leading zero (0 allowed)."""
    for v in ("0.0.0", "1.0.0", "0.1.2", "999999999.999999999.999999999"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)


def test_version_invalid(client):
    """R13, R15 — anything else where a version is expected is 422."""
    for v in ("1.2", "1.2.3.4", "01.2.3", "1.02.3", "1.2.03", "1.2.3 ", " 1.2.3",
              "1.2.3\n", "-1.2.3", "1.-2.3", "1.2.-3", "1234567890.0.0", "0.0.1234567890",
              "a.b.c", "", "1..2", ".1.2", "1.2."):
        check_err(post(client, FEED, "/releases",
                       {"package": "libz", "version": v, "day": 0}), 422, "validation_failed")


def test_version_numeric_compare(client):
    """R14 — versions compare numerically: 1.10.0 is newer than 1.9.0."""
    for v in ("1.9.0", "1.10.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.9.0", "fixed": "1.10.0"}],
        "severity": 50, "likelihood": 100, "day": 0}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 0, "packages": [{"package": "libz", "version": "1.9.0"}]}), 200)
    plan = ok(post(client, OPS, "/plans", {"day": 0, "slots": 1}), 201)["plan"]
    assert plan["upgrades"][0]["version"] == "1.10.0"


def test_package_name_validation(client):
    """R18 — package name ^[a-z0-9][a-z0-9-]{0,63}$."""
    for name in ("a", "libz", "lib-z", "a0", "a-", "a" * 64):
        ok(post(client, FEED, "/releases", {"package": name, "version": "1.0.0", "day": 0}), 201)
    for name in ("Libz", "-libz", "lib_z", "a" * 65, "", "a.b", "a b"):
        check_err(post(client, FEED, "/releases",
                       {"package": name, "version": "1.0.0", "day": 0}), 422, "validation_failed")


def test_id_validation(client):
    """R19 — ids match ^[A-Za-z0-9_.:-]{1,64}$."""
    # valid id forms publish fine
    for aid in ("A1", "ADV-0001", "a.b:c_d-1"):
        ok(post(client, FEED, "/advisories", {
            "advisory_id": aid, "package": "libz",
            "ranges": [{"introduced": None, "fixed": None}],
            "severity": 0, "likelihood": 0, "day": 0}), 201)
    for aid in ("", "a" * 65, "A B"):
        check_err(post(client, FEED, "/advisories", {
            "advisory_id": aid, "package": "libz",
            "ranges": [{"introduced": None, "fixed": None}],
            "severity": 50, "likelihood": 100, "day": 0}), 422, "validation_failed")


# ---- §6 releases ------------------------------------------------------------------------


def test_release_201_and_unknown_field(client):
    """R37, R24 — release shape, and an unknown field is 422."""
    body = ok(post(client, FEED, "/releases",
                   {"package": "libz", "version": "1.2.0", "day": 0}), 201)
    assert_same_fields(body, {"release": {"package": "libz", "version": "1.2.0", "day": 0}})
    check_err(post(client, FEED, "/releases",
                   {"package": "libz", "version": "1.3.0", "day": 0, "extra": 1}),
              422, "validation_failed")
    check_err(post(client, FEED, "/releases", {"package": "libz", "day": 0}),
              422, "validation_failed")


def test_release_already_released(client):
    """R39 — duplicate package+version is 409 already_released."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}),
              409, "already_released")


# ---- §7 advisories ----------------------------------------------------------------------


def test_advisory_201_shape(client):
    """R40 — advisory response shape (published_day, exploited_day null)."""
    body = ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
        "severity": 75, "likelihood": 120, "day": 3}), 201)
    assert_same_fields(body, {"advisory": {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
        "severity": 75, "likelihood": 120,
        "published_day": 3, "exploited_day": None}})


def test_advisory_ranges_count(client):
    """R41 — ranges holds 1..10."""
    def body(aid, n):
        return {"advisory_id": aid, "package": "libz",
                "ranges": [{"introduced": None, "fixed": None}] * n,
                "severity": 50, "likelihood": 100, "day": 0}
    check_err(post(client, FEED, "/advisories", body("A1", 0)), 422, "validation_failed")
    check_err(post(client, FEED, "/advisories", body("A1", 11)), 422, "validation_failed")
    ok(post(client, FEED, "/advisories", body("A1", 1)), 201)
    ok(post(client, FEED, "/advisories", body("A2", 10)), 201)


def test_advisory_range_bounds(client):
    """R16, R17 — null bounds allowed; introduced must be older than fixed; invalid version 422."""
    # null / null is a valid range
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A0", "package": "libz",
        "ranges": [{"introduced": None, "fixed": None}],
        "severity": 0, "likelihood": 0, "day": 0}), 201)
    for ranges in (
        [{"introduced": "1.2.0", "fixed": "1.0.0"}],   # introduced >= fixed
        [{"introduced": "1.0.0", "fixed": "1.0.0"}],   # equal
        [{"introduced": "not-a-version", "fixed": None}],
        [{"introduced": "1.0.0", "fixed": "1.0"}],
        [{"introduced": "1.0.0", "fixed": "1.2.0", "extra": 1}],
        [{"introduced": "1.0.0"}],                     # missing `fixed` key
        [{"fixed": "1.0.0"}],                          # missing `introduced` key
    ):
        check_err(post(client, FEED, "/advisories", {
            "advisory_id": "A1", "package": "libz", "ranges": ranges,
            "severity": 50, "likelihood": 100, "day": 0}), 422, "validation_failed")


def test_advisory_severity_likelihood(client):
    """R42 — severity 0..100, likelihood 0..1000."""
    def body(aid, sev, lik):
        return {"advisory_id": aid, "package": "libz",
                "ranges": [{"introduced": None, "fixed": None}],
                "severity": sev, "likelihood": lik, "day": 0}
    ok(post(client, FEED, "/advisories", body("A1", 0, 0)), 201)
    ok(post(client, FEED, "/advisories", body("A2", 100, 1000)), 201)
    for sev, lik in ((-1, 50), (101, 50), (50, -1), (50, 1001)):
        check_err(post(client, FEED, "/advisories", body("A1", sev, lik)),
                  422, "validation_failed")


def test_advisory_already_exists_and_no_release_needed(client):
    """R44, R43 — duplicate advisory_id 409; the package need not have a release."""
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "noreleases",
        "ranges": [{"introduced": None, "fixed": None}],
        "severity": 50, "likelihood": 100, "day": 0}), 201)
    check_err(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "noreleases",
        "ranges": [{"introduced": None, "fixed": None}],
        "severity": 50, "likelihood": 100, "day": 0}), 409, "already_exists")


def test_flag_exploited(client):
    """R45, R46 — flag exploited 200; already flagged 409; unknown id 404 (R25)."""
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": None, "fixed": None}],
        "severity": 50, "likelihood": 100, "day": 0}), 201)
    body = ok(post(client, FEED, "/advisories/A1/exploited", {"day": 9}), 200)
    assert body["advisory"]["exploited_day"] == 9
    check_err(post(client, FEED, "/advisories/A1/exploited", {"day": 10}),
              409, "already_exploited")
    check_err(post(client, FEED, "/advisories/NOPE/exploited", {"day": 9}), 404, "not_found")


def test_get_advisory_ops(client):
    """R47 — GET /advisories/{id} returns {"advisory": {...}} to ops."""
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
        "severity": 75, "likelihood": 100, "day": 0}), 201)
    adv = ok(get(client, OPS, "/advisories/A1"), 200)["advisory"]
    assert adv["advisory_id"] == "A1" and adv["published_day"] == 0
    assert adv["exploited_day"] is None
    check_err(get(client, OPS, "/advisories/NOPE"), 404, "not_found")


# ---- §8 deployments and scans -----------------------------------------------------------


def test_scan_200_and_replaces(client):
    """R48, R49, R50, R51 — scan replaces the whole list; empty list clears; duplicate 422;
    unreleased 409."""
    for v in ("1.0.0", "1.1.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 4, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    dep = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]
    assert_same_fields(dep["packages"], [{"package": "libz", "version": "1.0.0"}])
    assert dep["last_scan_day"] == 4
    # replace
    ok(post(client, SCANNER, "/deployments/d1/scans", {"day": 5, "packages": []}), 200)
    assert ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]["packages"] == []
    # duplicate package
    check_err(post(client, SCANNER, "/deployments/d1/scans",
                   {"day": 5, "packages": [{"package": "libz", "version": "1.0.0"},
                                           {"package": "libz", "version": "1.1.0"}]}),
              422, "validation_failed")
    # unreleased
    check_err(post(client, SCANNER, "/deployments/d1/scans",
                   {"day": 5, "packages": [{"package": "libz", "version": "9.9.9"}]}),
              409, "unknown_release")
    # unknown deployment id in path
    check_err(post(client, SCANNER, "/deployments/NOPE/scans", {"day": 5, "packages": []}),
              404, "not_found")


def test_scan_body_validation(client):
    """R15, R23, R24 — invalid versions and unknown package fields in a scan are 422,
    before the 409 unknown_release state check."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    check_err(post(client, SCANNER, "/deployments/d1/scans",
                   {"day": 0, "packages": [{"package": "libz", "version": "1.0"}]}),
              422, "validation_failed")
    check_err(post(client, SCANNER, "/deployments/d1/scans",
                   {"day": 0, "packages": [{"package": "libz", "version": "1.0.0",
                                            "extra": 1}]}),
              422, "validation_failed")
    dep = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]
    assert dep["packages"] == [] and dep["last_scan_day"] is None


def test_get_deployment_order_and_last_scan_null(client):
    """R52 — packages in package order; last_scan_day null before first scan."""
    dep = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]
    assert_same_fields(dep, {
        "deployment_id": "d1", "team_id": "t1", "criticality": 3,
        "windows": [0, 3], "packages": [], "last_scan_day": None})
    for p, v in (("zebra", "1.0.0"), ("apple", "1.0.0"), ("mango", "1.0.0")):
        ok(post(client, FEED, "/releases", {"package": p, "version": v, "day": 0}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 0, "packages": [{"package": "zebra", "version": "1.0.0"},
                                    {"package": "apple", "version": "1.0.0"},
                                    {"package": "mango", "version": "1.0.0"}]}), 200)
    packages = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]["packages"]
    assert [p["package"] for p in packages] == ["apple", "mango", "zebra"]


def test_change(client):
    """R53 — changes carry day and at least one of criticality/windows, each as §4."""
    body = ok(post(client, OPS, "/deployments/d1/changes",
                   {"day": 20, "criticality": 5, "windows": [1, 4]}), 200)["deployment"]
    assert body["criticality"] == 5 and body["windows"] == [1, 4]
    check_err(post(client, OPS, "/deployments/d1/changes", {"day": 20}), 422, "validation_failed")
    check_err(post(client, OPS, "/deployments/d1/changes", {"day": 20, "criticality": 9}),
              422, "validation_failed")
    check_err(post(client, OPS, "/deployments/d1/changes", {"day": 20, "windows": []}),
              422, "validation_failed")
    check_err(post(client, OPS, "/deployments/NOPE/changes", {"day": 20, "criticality": 5}),
              404, "not_found")


def test_change_takes_effect_and_preserves_fix_by(client):
    """R54, R55 — a change moves criticality (weights) but not an open exposure's fix-by."""
    setup_libz(client, severity=90)  # d1 crit 3, exposure fix_by = 7
    ok(post(client, OPS, "/deployments/d1/changes", {"day": 1, "criticality": 5}), 200)
    # summary on day 1 uses the new criticality 5
    assert summary(client)["risk"] == 5 * 90
    assert exposures(client)["exposures"][0]["fix_by"] == 7  # unchanged


def test_windows_change_enables_later_plan_upgrade(client):
    """R54 — a windows change makes a later plan include a day that was outside the old
    windows."""
    setup_libz(client, deployment="d1")  # d1 old windows [0, 3]; day 2 was outside
    ok(post(client, OPS, "/deployments/d1/changes", {"day": 1, "windows": [2]}), 200)
    plan = ok(post(client, OPS, "/plans", {"day": 2, "slots": 1}), 201)["plan"]
    assert_same_fields(plan["upgrades"], [
        {"deployment_id": "d1", "package": "libz", "version": "1.2.0"}])


def test_windows_change_removes_later_plan_upgrade(client):
    """R54 — a windows change excludes a later plan day that was inside the old windows."""
    setup_libz(client, deployment="d1")  # d1 old windows [0, 3]; day 3 was inside
    ok(post(client, OPS, "/deployments/d1/changes", {"day": 1, "windows": [1, 2]}), 200)
    plan = ok(post(client, OPS, "/plans", {"day": 3, "slots": 1}), 201)["plan"]
    assert plan["upgrades"] == []


# ---- §9 exposures -----------------------------------------------------------------------


def test_exposure_opens_on_scan(client):
    """R57, R56 — a scan running a vulnerable version opens an exposure with the right fields."""
    setup_libz(client)
    listed = exposures(client)
    assert listed["has_more"] is False and len(listed["exposures"]) == 1
    assert_same_fields(listed["exposures"][0], {
        "deployment_id": "d1", "advisory_id": "A1", "package": "libz", "version": "1.0.0",
        "opened_day": 0, "fix_by": 30, "exploited": False, "overdue": False})


def test_exposure_version_updates_without_new_exposure(client):
    """R83, R5 — rescanning another vulnerable version keeps the same exposure,
    updating version only."""
    for v in ("1.0.0", "1.1.0", "2.0.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "2.0.0"}],
        "severity": 75, "likelihood": 100, "day": 0}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    first = exposures(client)["exposures"]
    assert len(first) == 1
    assert first[0]["opened_day"] == 0 and first[0]["fix_by"] == 30
    assert first[0]["version"] == "1.0.0"
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 5, "packages": [{"package": "libz", "version": "1.1.0"}]}), 200)
    second = exposures(client)["exposures"]
    assert len(second) == 1
    assert_same_fields(second[0], {
        "deployment_id": "d1", "advisory_id": "A1", "package": "libz", "version": "1.1.0",
        "opened_day": 0, "fix_by": 30, "exploited": False, "overdue": False})


def test_exposure_opens_on_publication(client):
    """R57 — an advisory published after the scan opens the exposure on publication day."""
    for v in ("1.0.0", "1.2.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    assert exposures(client)["exposures"] == []
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
        "severity": 50, "likelihood": 100, "day": 3}), 201)
    e = exposures(client)["exposures"]
    assert len(e) == 1 and e[0]["opened_day"] == 3 and e[0]["advisory_id"] == "A1"


def test_exposure_closes_and_reopens_new(client):
    """R57 — closes on the day it stops holding; a later re-open is a new exposure."""
    setup_libz(client)
    ok(post(client, OPS, "/plans", {"day": 0, "slots": 1}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 1, "packages": [{"package": "libz", "version": "1.2.0"}]}), 200)
    assert exposures(client)["exposures"] == []
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 2, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    e = exposures(client)["exposures"]
    assert len(e) == 1 and e[0]["opened_day"] == 2


@pytest.mark.parametrize("severity,fix_by", [
    (100, 7), (90, 7), (89, 30), (70, 30), (69, 90), (40, 90), (39, 180), (0, 180),
])
def test_fix_by_bands(client, severity, fix_by):
    """R58 — fix_by = opened_day + 7/30/90/180 by severity band boundaries."""
    setup_libz(client, severity=severity)
    assert exposures(client)["exposures"][0]["fix_by"] == fix_by


def test_exploited_flag(client):
    """R59 — exploited true once the advisory has an exploited_day."""
    setup_libz(client)
    assert exposures(client)["exposures"][0]["exploited"] is False
    ok(post(client, FEED, "/advisories/A1/exploited", {"day": 1}), 200)
    assert exposures(client)["exposures"][0]["exploited"] is True


def test_overdue(client):
    """R60 — overdue when the highest accepted day > fix_by."""
    setup_libz(client, severity=90)  # fix_by = 7
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.3.0", "day": 7}), 201)
    assert summary(client)["day"] == 7
    assert exposures(client)["exposures"][0]["overdue"] is False  # 7 > 7 is False
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.4.0", "day": 8}), 201)
    assert exposures(client)["exposures"][0]["overdue"] is True


def test_exposures_sorted_and_scoped(client):
    """R61, R62 — sorted by deployment_id then advisory_id; team sees only its own."""
    for v in ("1.0.0", "1.1.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    for aid in ("A1", "A2"):
        ok(post(client, FEED, "/advisories", {
            "advisory_id": aid, "package": "libz",
            "ranges": [{"introduced": "1.0.0", "fixed": "1.1.0"}],
            "severity": 50, "likelihood": 100, "day": 0}), 201)
    for d in ("d1", "d2", "d3"):
        ok(post(client, SCANNER, f"/deployments/{d}/scans",
                {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    keys = [f"{e['deployment_id']}/{e['advisory_id']}" for e in exposures(client)["exposures"]]
    assert keys == ["d1/A1", "d1/A2", "d2/A1", "d2/A2", "d3/A1", "d3/A2"]
    team_keys = [f"{e['deployment_id']}/{e['advisory_id']}"
                 for e in exposures(client, token="team-token-t1")["exposures"]]
    assert team_keys == ["d1/A1", "d1/A2", "d3/A1", "d3/A2"]


def test_exposures_deployment_filter(client):
    """R62 — ?deployment_id filters; unknown / other team's is 404."""
    setup_libz(client, deployment="d2")
    got = exposures(client, deployment_id="d2")["exposures"]
    assert [e["deployment_id"] for e in got] == ["d2"]
    check_err(get(client, OPS, "/exposures", deployment_id="NOPE"), 404, "not_found")
    check_err(get(client, "team-token-t2", "/exposures", deployment_id="d1"), 404, "not_found")


def test_exposures_limit_and_after_validation(client):
    """R63, R64 — limit 1..500; after must be two ids joined by '/'; out-of-range 422."""
    for params in ({"limit": 0}, {"limit": 501}, {"after": "d1"}, {"after": "d1/A1/x"},
                   {"after": ""}):
        check_err(get(client, OPS, "/exposures", **params), 422, "validation_failed")
    assert ok(get(client, OPS, "/exposures", limit=500), 200)["has_more"] is False
    assert ok(get(client, OPS, "/exposures", limit=1), 200)["has_more"] is False


def test_exposures_pagination(client):
    """R64 — pagination with limit + after walks all pages, has_more marks the last."""
    for v in ("1.0.0", "1.1.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    for aid in ("A1", "A2", "A3", "A4"):
        ok(post(client, FEED, "/advisories", {
            "advisory_id": aid, "package": "libz",
            "ranges": [{"introduced": "1.0.0", "fixed": "1.1.0"}],
            "severity": 50, "likelihood": 100, "day": 0}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    rows, after, has_more = [], None, True
    while has_more:
        page = exposures(client, limit=2, **({"after": after} if after else {}))
        rows += [f"{e['deployment_id']}/{e['advisory_id']}" for e in page["exposures"]]
        has_more = page["has_more"]
        if has_more:
            after = rows[-1]
    assert rows == ["d1/A1", "d1/A2", "d1/A3", "d1/A4"]


def test_exposures_pagination_defaults_and_after_position(client):
    """R63, R64 — default limit 100; paging via after; after may name a non-existent pair
    and continues from its sort position."""
    teams = [{"team_id": "t1", "token": "team-token-t1"}]
    deployments = [{"deployment_id": f"d{i:02d}", "team_id": "t1",
                    "criticality": 1, "windows": [0]} for i in range(1, 12)]
    assert do_reset(client, {"teams": teams, "deployments": deployments,
                             "feed_token": FEED, "scanner_token": SCANNER,
                             "ops_token": OPS}) == 204
    for v in ("1.0.0", "1.2.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    for a in range(1, 11):
        ok(post(client, FEED, "/advisories", {
            "advisory_id": f"A{a:02d}", "package": "libz",
            "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
            "severity": 50, "likelihood": 100, "day": 0}), 201)
    for d in deployments:
        ok(post(client, SCANNER, f"/deployments/{d['deployment_id']}/scans",
                {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    expected = [f"d{i:02d}/A{a:02d}" for i in range(1, 12) for a in range(1, 11)]
    first = exposures(client)
    first_keys = [f"{e['deployment_id']}/{e['advisory_id']}" for e in first["exposures"]]
    assert len(first_keys) == 100 and first["has_more"] is True
    assert first_keys == expected[:100]
    second = exposures(client, after=first_keys[-1])
    second_keys = [f"{e['deployment_id']}/{e['advisory_id']}" for e in second["exposures"]]
    assert second_keys == expected[100:] and second["has_more"] is False
    tail = exposures(client, after="d05/A055")
    tail_keys = [f"{e['deployment_id']}/{e['advisory_id']}" for e in tail["exposures"]]
    assert tail_keys == [k for k in expected if k > "d05/A055"]
    assert tail["has_more"] is False


# ---- §10 plans --------------------------------------------------------------------------


def test_plan_201_and_slots_bounds(client):
    """R65, R66 — plan shape; slots 0..1000."""
    plan = ok(post(client, OPS, "/plans", {"day": 7, "slots": 12}), 201)["plan"]
    assert_same_fields(plan, {"day": 7, "slots": 12, "upgrades": []})
    for slots in (-1, 1001):
        check_err(post(client, OPS, "/plans", {"day": 8, "slots": slots}),
                  422, "validation_failed")
    assert ok(post(client, OPS, "/plans", {"day": 8, "slots": 0}), 201)["plan"]["upgrades"] == []
    assert ok(post(client, OPS, "/plans", {"day": 9, "slots": 1000}), 201)["plan"]["upgrades"] == []


def test_plan_already_planned(client):
    """R67 — one plan per day; a repeat day is 409 already_planned."""
    ok(post(client, OPS, "/plans", {"day": 5, "slots": 1}), 201)
    check_err(post(client, OPS, "/plans", {"day": 5, "slots": 1}), 409, "already_planned")


def test_plan_rules(client):
    """R3, R12 — only in-window deployments, only run packages, released newer, ≤ slots,
    ≤ one per deployment+package."""
    for v in ("1.0.0", "1.1.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.1.0"}],
        "severity": 50, "likelihood": 100, "day": 0}), 201)
    # d1 windows [0,3] (day 1 out), d2 all days (day 1 in)
    for d in ("d1", "d2"):
        ok(post(client, SCANNER, f"/deployments/{d}/scans",
                {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    plan = ok(post(client, OPS, "/plans", {"day": 1, "slots": 5}), 201)["plan"]
    upgrades = plan["upgrades"]
    assert [u["deployment_id"] for u in upgrades] == ["d2"]  # d1 outside its windows
    assert all(u["package"] == "libz" and u["version"] == "1.1.0" for u in upgrades)


def test_plan_rule4_fills_slots(client):
    """R4 — uses slots while closable exposures remain; stops when none remain."""
    for v in ("1.0.0", "1.1.0"):
        ok(post(client, FEED, "/releases", {"package": "libz", "version": v, "day": 0}), 201)
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.1.0"}],
        "severity": 50, "likelihood": 100, "day": 0}), 201)
    for d in ("d1", "d2", "d3"):
        ok(post(client, SCANNER, f"/deployments/{d}/scans",
                {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    # three closable exposures, but only two slots
    plan = ok(post(client, OPS, "/plans", {"day": 0, "slots": 2}), 201)["plan"]
    assert len(plan["upgrades"]) == 2
    # three closable exposures, three slots (day 7: 7 % 7 == 0, all three windowed)
    plan = ok(post(client, OPS, "/plans", {"day": 7, "slots": 3}), 201)["plan"]
    assert len(plan["upgrades"]) == 3


def test_plan_does_not_change_runs(client):
    """R1 — a plan changes nothing a deployment runs."""
    setup_libz(client)
    plan = ok(post(client, OPS, "/plans", {"day": 0, "slots": 1}), 201)["plan"]
    assert_same_fields(plan["upgrades"], [
        {"deployment_id": "d1", "package": "libz", "version": "1.2.0"}])
    packages = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]["packages"]
    assert_same_fields(packages, [{"package": "libz", "version": "1.0.0"}])


def test_plan_stale(client):
    """R10 — a plan with a stale day is 409 stale_time."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 5}), 201)
    check_err(post(client, OPS, "/plans", {"day": 3, "slots": 1}), 409, "stale_time")


# ---- §11 summary / weight ---------------------------------------------------------------


def test_summary_weight_formula(client):
    """R69, R70, R59 — weight = criticality × severity × (10 if exploited) × (5 if overdue)."""
    setup_libz(client, severity=75)  # d1 crit 3, opened 0, fix_by 30
    assert summary(client)["risk"] == 3 * 75
    ok(post(client, FEED, "/advisories/A1/exploited", {"day": 1}), 200)
    assert summary(client)["risk"] == 3 * 75 * 10
    # push highest accepted day past fix_by (30)
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.3.0", "day": 31}), 201)
    s = summary(client)
    assert s["day"] == 31 and s["risk"] == 3 * 75 * 10 * 5
    assert s["open_exposures"] == 1 and s["overdue"] == 1 and s["exploited_open"] == 1


def test_summary_counts(client):
    """R70 — open_exposures, overdue, exploited_open counts."""
    setup_libz(client, severity=90)  # d1 crit 3
    assert_same_fields(summary(client), {
        "day": 0, "open_exposures": 1, "overdue": 0, "exploited_open": 0,
        "risk": 3 * 90})


# ---- §12 retries / idempotency ----------------------------------------------------------


def test_idempotency_key_required(client):
    """R71 — the listed POSTs require an Idempotency-Key header of 1..200 chars."""
    body = {"package": "libz", "version": "1.0.0", "day": 0}
    check_err(post(client, FEED, "/releases", body, key_header=False),
              422, "validation_failed")
    for key in ("", "a" * 201):
        check_err(post(client, FEED, "/releases", body, key=key), 422, "validation_failed")
    for key, ver in (("a", "1.0.0"), ("a" * 200, "1.0.1")):
        assert ok(post(client, FEED, "/releases",
                       {"package": "libz", "version": ver, "day": 0}, key=key), 201)["release"]


def test_idempotency_repeat_returns_first(client):
    """R73 — same key + same body returns the first response and changes nothing."""
    key = new_key()
    first = post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
                 key=key)
    assert first.status_code == 201
    again = post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
                 key=key)
    assert again.status_code == 201 and again.json() == first.json()
    # exactly one release exists
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}),
              409, "already_released")


def test_idempotency_repeat_refusal(client):
    """R74 — a refused first response is replayed too."""
    key = new_key()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    first = post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
                 key=key)
    assert first.status_code == 409
    again = post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
                 key=key)
    assert again.status_code == 409 and again.json() == first.json()


def test_idempotency_stores_state_and_stale_refusals(client):
    """R74, R84 — stale_time, state 409 and /tokens unknown-team 404 refusals are stored
    and replayed without changing anything."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 5}), 201)
    stale_key = new_key()
    stale_body = {"package": "libz", "version": "1.2.0", "day": 2}
    first = post(client, FEED, "/releases", stale_body, key=stale_key)
    check_err(first, 409, "stale_time")
    again = post(client, FEED, "/releases", stale_body, key=stale_key)
    assert again.status_code == 409 and again.json() == first.json()
    # an unknown_release refusal is replayed even after the release is published
    scan_key = new_key()
    scan_body = {"day": 5, "packages": [{"package": "libz", "version": "1.2.0"}]}
    first = post(client, SCANNER, "/deployments/d1/scans", scan_body, key=scan_key)
    check_err(first, 409, "unknown_release")
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.2.0", "day": 5}), 201)
    again = post(client, SCANNER, "/deployments/d1/scans", scan_body, key=scan_key)
    assert again.status_code == 409 and again.json() == first.json()
    dep = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]
    assert dep["packages"] == [] and dep["last_scan_day"] is None
    # POST /tokens unknown team 404 is stored too
    token_key = new_key()
    token_body = {"team_id": "tNOPE", "token": "ghost-token", "day": 5}
    first = post(client, OPS, "/tokens", token_body, key=token_key)
    check_err(first, 404, "not_found")
    again = post(client, OPS, "/tokens", token_body, key=token_key)
    assert again.status_code == 404 and again.json() == first.json()
    check_err(get(client, "ghost-token", "/summary"), 401, "unauthenticated")


def test_idempotency_same_key_different_body_or_path(client):
    """R75 — same key with a different body or path is 409 idempotency_key_reuse."""
    key = new_key()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
           key=key), 201)
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 0},
                   key=key), 409, "idempotency_key_reuse")
    check_err(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": None, "fixed": None}],
        "severity": 0, "likelihood": 0, "day": 0}, key=key), 409, "idempotency_key_reuse")


def test_idempotency_replay_plan_unchanged(client):
    """R73, R85 — replaying POST /plans returns the original plan after later state changes."""
    setup_libz(client)
    key = new_key()
    body = {"day": 0, "slots": 1}
    first = post(client, OPS, "/plans", body, key=key)
    assert first.status_code == 201
    first_json = first.json()
    assert_same_fields(first_json["plan"]["upgrades"], [
        {"deployment_id": "d1", "package": "libz", "version": "1.2.0"}])
    # later state changes: a newer release and the deployment scans to 1.2.0
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.3.0", "day": 1}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 1, "packages": [{"package": "libz", "version": "1.2.0"}]}), 200)
    again = post(client, OPS, "/plans", body, key=key)
    assert again.status_code == 201 and again.json() == first_json
    assert summary(client)["day"] == 1


def test_idempotency_replay_tokens_unchanged(client):
    """R73, R85, R35 — replaying POST /tokens returns its original response after later
    rotations."""
    key = new_key()
    body = {"team_id": "t1", "token": "t1-a", "day": 0}
    first = post(client, OPS, "/tokens", body, key=key)
    assert first.status_code == 200
    first_json = first.json()
    assert "t1-a" not in first.text
    ok(post(client, OPS, "/tokens", {"team_id": "t1", "token": "t1-b", "day": 1}), 200)
    again = post(client, OPS, "/tokens", body, key=key)
    assert again.status_code == 200 and again.json() == first_json
    check_err(get(client, "t1-a", "/deployments/d1"), 401, "unauthenticated")
    assert ok(get(client, "t1-b", "/deployments/d1"), 200)["deployment"]["deployment_id"] == "d1"
    assert summary(client)["day"] == 1


def test_idempotency_scoped_to_caller_across_rotation(client):
    """R72, R36 — keys survive a token rotation; the old token is then unknown."""
    key = new_key()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
           key=key), 201)
    ok(post(client, OPS, "/tokens", {"role": "feed", "token": "feed-2", "day": 0}), 200)
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.1.0", "day": 0}),
              401, "unauthenticated")
    # the new token replays the old key
    again = post(client, "feed-2", "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
                 key=key)
    assert again.status_code == 201 and again.json()["release"]["version"] == "1.0.0"
    # and the new token acts as the feed for new work
    assert ok(post(client, "feed-2", "/releases",
                   {"package": "libz", "version": "1.1.0", "day": 0}), 201)["release"]


def test_idempotency_distinct_callers_independent(client):
    """R72 — keys are scoped to the caller: the same key string is independent per caller."""
    key = new_key()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0},
           key=key), 201)
    # the scanner reuses the same key string on a different path: not a reuse error
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}, key=key), 200)


# ---- §5 tokens --------------------------------------------------------------------------


def test_tokens_team(client):
    """R35 — give a team a new token; old token unknown; answer does not repeat the token."""
    r = post(client, OPS, "/tokens", {"team_id": "t1", "token": "t1-new", "day": 12})
    body = ok(r, 200)
    assert_same_fields(body, {"token": {"team_id": "t1", "day": 12}})
    assert "t1-new" not in r.text  # the answer does not repeat the token
    check_err(get(client, "team-token-t1", "/deployments/d1"), 401, "unauthenticated")
    assert ok(get(client, "t1-new", "/deployments/d1"), 200)["deployment"]["deployment_id"] == "d1"


def test_tokens_role(client):
    """R35 — give the feed/scanner a new token via `role`; answer omits the token."""
    raw = post(client, OPS, "/tokens", {"role": "feed", "token": "feed-2", "day": 0})
    body = ok(raw, 200)
    assert "feed-2" not in raw.text  # the answer does not repeat the token
    assert body.get("token") is not None
    assert ok(post(client, "feed-2", "/releases",
                   {"package": "libz", "version": "1.0.0", "day": 0}), 201)["release"]


def test_tokens_validation(client):
    """R35 — exactly one designator; unknown team 404; taken token 409."""
    check_err(post(client, OPS, "/tokens", {"role": "feed", "team_id": "t1", "token": "x",
                                            "day": 0}), 422, "validation_failed")
    check_err(post(client, OPS, "/tokens", {"token": "x", "day": 0}), 422, "validation_failed")
    check_err(post(client, OPS, "/tokens", {"team_id": "tNOPE", "token": "x", "day": 0}),
              404, "not_found")
    check_err(post(client, OPS, "/tokens", {"team_id": "t1", "token": FEED, "day": 0}),
              409, "token_taken")
    ok(post(client, OPS, "/tokens", {"role": "feed", "token": "feed-2", "day": 0}), 200)
    check_err(post(client, OPS, "/tokens", {"role": "feed", "token": "feed-2", "day": 0}),
              409, "token_taken")  # feed-2 is now held by the feed


def test_tokens_retired_and_bad_role(client):
    """R35 — a token caller has held (retired) is 409 token_taken; bad role is 422."""
    ok(post(client, OPS, "/tokens", {"team_id": "t1", "token": "t1-new", "day": 0}), 200)
    check_err(post(client, OPS, "/tokens",
                   {"role": "feed", "token": "team-token-t1", "day": 0}),
              409, "token_taken")
    check_err(post(client, OPS, "/tokens",
                   {"team_id": "t2", "token": "team-token-t1", "day": 0}),
              409, "token_taken")
    for role in ("ops", "team", "builder"):
        check_err(post(client, OPS, "/tokens",
                       {"role": role, "token": f"tok-{role}", "day": 0}),
                  422, "validation_failed")


# ---- §13 state transfer ----------------------------------------------------------------


def test_export_import_roundtrip(client):
    """R78, R79, R80 — export/import restores state, highest day, plans, tokens and
    completed §12 responses; stale requests are still refused."""
    release_key = new_key()
    plan_key = new_key()
    token_key = new_key()
    first_release = post(client, FEED, "/releases",
                         {"package": "libz", "version": "1.0.0", "day": 0}, key=release_key)
    assert first_release.status_code == 201
    release_json = first_release.json()
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.2.0", "day": 0}), 201)
    ok(post(client, FEED, "/advisories", {
        "advisory_id": "A1", "package": "libz",
        "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
        "severity": 75, "likelihood": 100, "day": 0}), 201)
    ok(post(client, SCANNER, "/deployments/d1/scans",
            {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]}), 200)
    first_plan = post(client, OPS, "/plans", {"day": 0, "slots": 1}, key=plan_key)
    assert first_plan.status_code == 201
    plan_json = first_plan.json()
    # advance the highest accepted day to 10
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.3.0", "day": 10}), 201)
    first_token = post(client, OPS, "/tokens",
                       {"role": "feed", "token": "feed-2", "day": 10}, key=token_key)
    assert first_token.status_code == 200
    token_json = first_token.json()
    ok(post(client, OPS, "/plans", {"day": 10, "slots": 0}), 201)

    document = ok(client.get("/_test/export"), 200)
    # wipe and import
    assert do_reset(client, fleet_body()) == 204
    assert client.post("/_test/import", json=document).status_code == 204

    # state restored at day 10
    assert summary(client)["day"] == 10
    assert summary(client)["open_exposures"] == 1
    dep = ok(get(client, OPS, "/deployments/d1"), 200)["deployment"]
    assert_same_fields(dep["packages"], [{"package": "libz", "version": "1.0.0"}])
    exp = exposures(client)["exposures"]
    assert len(exp) == 1 and exp[0]["advisory_id"] == "A1" and exp[0]["opened_day"] == 0
    # plan persisted: day 10 is still already planned (and day 10 is not stale)
    check_err(post(client, OPS, "/plans", {"day": 10, "slots": 1}), 409, "already_planned")
    # token rotation persisted: old feed token unknown, feed-2 active
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.4.0", "day": 10}),
              401, "unauthenticated")
    # highest accepted day persisted: a stale day is refused
    check_err(post(client, "feed-2", "/releases",
                   {"package": "libz", "version": "1.4.0", "day": 9}), 409, "stale_time")
    assert summary(client)["day"] == 10
    # idempotent replays survived the import (recognised before stale_time)
    replay = post(client, "feed-2", "/releases",
                  {"package": "libz", "version": "1.0.0", "day": 0}, key=release_key)
    assert replay.status_code == 201 and replay.json() == release_json
    replay = post(client, OPS, "/plans", {"day": 0, "slots": 1}, key=plan_key)
    assert replay.status_code == 201 and replay.json() == plan_json
    replay = post(client, OPS, "/tokens", {"role": "feed", "token": "feed-2", "day": 10},
                  key=token_key)
    assert replay.status_code == 200 and replay.json() == token_json
    # a rejected import leaves the imported state intact
    check_err(client.post("/_test/import", json={"hello": "world"}), 422, "validation_failed")
    check_err(post(client, "feed-2", "/releases",
                   {"package": "libz", "version": "1.0.0", "day": 10}), 409, "already_released")
    assert summary(client)["day"] == 10


def test_import_foreign_or_edited_422(client):
    """R81 — importing a document the service did not produce is 422 and changes nothing."""
    ok(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}), 201)
    check_err(client.post("/_test/import", json={"hello": "world"}), 422, "validation_failed")
    check_err(client.post("/_test/import", json=[]), 422, "validation_failed")
    document = ok(client.get("/_test/export"), 200)
    # an edited (still JSON) document is no longer one the service produced
    if isinstance(document, dict):
        edited = {**document, "__challenger_tamper__": True}
    elif isinstance(document, list):
        edited = list(document) + [True]
    else:
        edited = {"wrapped": document}
    check_err(client.post("/_test/import", json=edited), 422, "validation_failed")
    # the pre-import state is untouched: the earlier release still exists
    assert summary(client)["day"] == 0
    check_err(post(client, FEED, "/releases",
                   {"package": "libz", "version": "1.0.0", "day": 0}),
              409, "already_released")


# ---- concurrency / data volume ----------------------------------------------------------


def test_concurrency_50_distinct_releases(client):
    """R8 — 50 concurrent requests lose no updates."""
    def worker(i):
        with httpx.Client(base_url=BASE_URL.rstrip("/"), timeout=10.0) as c:
            return c.post("/releases",
                          json={"package": f"pkg{i:03d}", "version": "1.0.0", "day": 0},
                          headers={"Authorization": f"Bearer {FEED}",
                                   "Idempotency-Key": f"key-{i}"}).status_code

    with ThreadPoolExecutor(max_workers=50) as ex:
        codes = list(ex.map(worker, range(50)))
    assert codes == [201] * 50
    # every one of the 50 was durably recorded (re-releasing is refused)
    for i in range(50):
        check_err(post(client, FEED, "/releases",
                       {"package": f"pkg{i:03d}", "version": "1.0.0", "day": 0}),
                  409, "already_released")


def test_concurrency_50_same_key(client):
    """R73 — 50 concurrent identical idempotent requests create exactly one effect."""
    def worker():
        with httpx.Client(base_url=BASE_URL.rstrip("/"), timeout=10.0) as c:
            return c.post("/releases",
                          json={"package": "libz", "version": "1.0.0", "day": 0},
                          headers={"Authorization": f"Bearer {FEED}",
                                   "Idempotency-Key": "shared-key"}).status_code

    with ThreadPoolExecutor(max_workers=50) as ex:
        codes = list(ex.map(lambda _: worker(), range(50)))
    assert codes == [201] * 50
    check_err(post(client, FEED, "/releases", {"package": "libz", "version": "1.0.0", "day": 0}),
              409, "already_released")


@pytest.mark.volume
def test_data_volume_performance():
    """R8, R86 — at the §2 maximum data volume every request answers under 1 s."""
    teams = [{"team_id": f"t{i:02d}", "token": f"team-token-{i:02d}"} for i in range(20)]
    deployments = [{"deployment_id": f"d{i:03d}", "team_id": f"t{i % 20:02d}",
                    "criticality": 1 + (i % 5), "windows": [0]} for i in range(300)]
    reset_body = {"teams": teams, "deployments": deployments,
                  "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS}
    with httpx.Client(base_url=BASE_URL.rstrip("/"), timeout=15.0) as c:
        started = time.monotonic()
        resp = c.post("/_test/reset", json=reset_body)
        assert resp.status_code == 204, resp.text
        assert time.monotonic() - started < 10.0  # spec §2: 10 s for reset
        counter = 0

        def next_key():
            nonlocal counter
            counter += 1
            return f"vol-{counter}"

        def timed_post(token, path, body):
            headers = {"Authorization": f"Bearer {token}",
                       "Idempotency-Key": next_key()}
            t0 = time.monotonic()
            r = c.post(path, json=body, headers=headers)
            r.json()  # include JSON decoding in the measured time
            elapsed = time.monotonic() - t0
            assert elapsed < 1.0, f"POST {path} took {elapsed:.3f}s"
            return r

        def timed_get(token, path, **params):
            headers = {"Authorization": f"Bearer {token}"}
            t0 = time.monotonic()
            r = c.get(path, headers=headers, params=params or None)
            data = r.json()
            elapsed = time.monotonic() - t0
            assert elapsed < 1.0, f"GET {path} took {elapsed:.3f}s"
            return r, data

        packages = [f"pkg{i:03d}" for i in range(100)]
        versions = [f"1.{v}.0" for v in range(30)]
        package_set = set(packages)
        version_set = set(versions)
        for pkg in packages:
            for ver in versions:
                r = timed_post(FEED, "/releases",
                               {"package": pkg, "version": ver, "day": 0})
                assert r.status_code == 201, r.text
        severities = {p: [] for p in packages}
        adv_num = 0
        for pi, pkg in enumerate(packages):
            for j in range(6):
                adv_num += 1
                sev = (pi * 7 + j * 13) % 101
                lik = (pi * 17 + j * 29) % 1001
                r = timed_post(FEED, "/advisories", {
                    "advisory_id": f"ADV-{adv_num:04d}", "package": pkg,
                    "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
                    "severity": sev, "likelihood": lik, "day": 0})
                assert r.status_code == 201, r.text
                severities[pkg].append(sev)
        expected_risk = 0
        runs = {}
        for i, dep in enumerate(deployments):
            did = dep["deployment_id"]
            running = sorted(packages[(i + j) % 100] for j in range(30))
            assert len(running) == 30 and len(set(running)) == 30
            runs[did] = set(running)
            r = timed_post(SCANNER, f"/deployments/{did}/scans", {
                "day": 0,
                "packages": [{"package": p, "version": "1.0.0"} for p in running]})
            assert r.status_code == 200, r.text
            expected_risk += dep["criticality"] * sum(
                sum(severities[p]) for p in running)

        r, s = timed_get(OPS, "/summary")
        assert r.status_code == 200, r.text
        assert s["day"] == 0
        assert s["open_exposures"] == 54000
        assert s["overdue"] == 0 and s["exploited_open"] == 0
        assert s["risk"] == expected_risk

        # page through all exposures, timing every page
        total = page_count = 0
        after = None
        previous_key = None
        while True:
            params = {"limit": 500}
            if after is not None:
                params["after"] = after
            r, page = timed_get(OPS, "/exposures", **params)
            assert r.status_code == 200, r.text
            rows = page["exposures"]
            assert isinstance(rows, list) and len(rows) <= 500
            assert isinstance(page["has_more"], bool)
            page_count += 1
            total += len(rows)
            for row in rows:
                pair = f"{row['deployment_id']}/{row['advisory_id']}"
                if previous_key is not None:
                    assert pair > previous_key, f"out of order: {previous_key} -> {pair}"
                previous_key = pair
            if not page["has_more"]:
                break
            assert rows, "has_more true with an empty page"
            after = f"{rows[-1]['deployment_id']}/{rows[-1]['advisory_id']}"
        assert total == 54000 and page_count > 1

        r = timed_post(OPS, "/plans", {"day": 0, "slots": 1000})
        assert r.status_code == 201, r.text
        plan = r.json()["plan"]
        assert plan["day"] == 0 and plan["slots"] == 1000
        upgrades = plan["upgrades"]
        assert isinstance(upgrades, list) and len(upgrades) == 1000
        deployment_ids = {d["deployment_id"] for d in deployments}
        seen_pairs = set()
        for u in upgrades:
            dep_id, pkg, ver = u["deployment_id"], u["package"], u["version"]
            assert dep_id in deployment_ids and pkg in package_set and ver in version_set
            assert pkg in runs[dep_id]
            assert oracle.version_key(ver) > oracle.version_key("1.0.0")
            assert (dep_id, pkg) not in seen_pairs
            seen_pairs.add((dep_id, pkg))


# ---- §14 starting policy (reference oracle) ---------------------------------------------

SEEDS = [1, 2, 3, 4, 5, 6, 7, 8]
POLICY_DAYS = [1, 2, 3, 4, 5, 8, 10, 13]
POLICY_SLOTS = [0, 1, 2, 3, 5, 6, 0, 1]


def _scenario_for(seed):
    return (POLICY_DAYS[(seed - 1) % len(POLICY_DAYS)],
            POLICY_SLOTS[(seed - 1) % len(POLICY_SLOTS)])


def _oracle_scenario(client, seed, day):
    """Build a multi-team scenario with days > 0, include/exclude windows and weight ties."""
    rng = random.Random(seed)
    team_ids = [f"t{i}" for i in range(1, 4)]
    teams = [{"team_id": t, "token": f"team-token-{t}"} for t in team_ids]
    day_mod = day % 7
    deployments = []
    for i in range(rng.randint(4, 6)):
        did = f"d{i + 1}"
        if i < 2:
            crit = 3  # d1 and d2 share criticality and windows include day -> tied weights
            rest = [d for d in range(7) if d != day_mod]
            windows = sorted({day_mod, *rng.sample(rest, rng.randint(0, 2))})
        elif i == 2:
            crit = rng.randint(1, 5)
            rest = [d for d in range(7) if d != day_mod]
            windows = sorted(rng.sample(rest, rng.randint(1, len(rest))))
        else:
            crit = rng.randint(1, 5)
            windows = sorted(rng.sample(range(7), rng.randint(1, 6)))
        deployments.append({"deployment_id": did, "team_id": rng.choice(team_ids),
                            "criticality": crit, "windows": windows})
    assert do_reset(client, {"teams": teams, "deployments": deployments,
                             "feed_token": FEED, "scanner_token": SCANNER,
                             "ops_token": OPS}) == 204

    packages = ["libz", "libq"]
    releases = {p: [] for p in packages}
    for p in packages:
        for v in ("1.0.0", "1.1.0", "1.2.0", "1.3.0"):
            ok(post(client, FEED, "/releases", {"package": p, "version": v, "day": 0}), 201)
            releases[p].append(v)

    advisories = {}
    tie_severity = rng.choice([40, 50, 75, 80, 95])
    for aid, p in (("A1", "libz"), ("A2", "libq")):
        ranges = [{"introduced": "1.0.0", "fixed": "1.2.0"}]
        ok(post(client, FEED, "/advisories", {
            "advisory_id": aid, "package": p, "ranges": ranges,
            "severity": tie_severity, "likelihood": rng.randint(0, 1000), "day": 0}), 201)
        advisories[aid] = {"package": p, "ranges": ranges, "severity": tie_severity,
                           "exploited_day": None}
    next_a = 3
    for _ in range(rng.randint(0, 2)):
        aid = f"A{next_a}"
        next_a += 1
        p = rng.choice(packages)
        vs = releases[p]
        introduced = rng.choice([None, *vs])
        fixed = rng.choice([None, *vs])
        while introduced is not None and fixed == introduced:
            fixed = rng.choice([None, *vs])
        if introduced is not None and fixed is not None and \
                oracle.version_key(introduced) > oracle.version_key(fixed):
            introduced, fixed = fixed, introduced
        ranges = [{"introduced": introduced, "fixed": fixed}]
        sev = rng.randint(0, 100)
        ok(post(client, FEED, "/advisories", {
            "advisory_id": aid, "package": p, "ranges": ranges,
            "severity": sev, "likelihood": rng.randint(0, 1000), "day": 0}), 201)
        advisories[aid] = {"package": p, "ranges": ranges, "severity": sev,
                           "exploited_day": None}
        if rng.random() < 0.4:
            ok(post(client, FEED, f"/advisories/{aid}/exploited", {"day": 0}), 200)
            advisories[aid]["exploited_day"] = 0

    running = {}
    for d in deployments:
        did = d["deployment_id"]
        if did in ("d1", "d2", "d3"):
            chosen = {p: "1.0.0" for p in packages}
        else:
            chosen = {p: rng.choice(releases[p]) for p in packages if rng.random() < 0.7}
        ok(post(client, SCANNER, f"/deployments/{did}/scans", {
            "day": 0,
            "packages": [{"package": p, "version": v} for p, v in sorted(chosen.items())],
        }), 200)
        running[did] = chosen

    open_exposures = []
    for did, pkgs in running.items():
        for p, v in pkgs.items():
            for aid, adv in advisories.items():
                if adv["package"] == p and oracle.inside(v, adv["ranges"]):
                    open_exposures.append({
                        "deployment_id": did, "advisory_id": aid, "package": p,
                        "version": v, "opened_day": 0})
    return deployments, running, releases, advisories, open_exposures


@pytest.mark.parametrize("seed", SEEDS)
def test_random_plan_obeys_rules(client, seed):
    """R3, R4 — a random multi-team fleet's plan obeys §1 rules 3 and 4 (unconditional)."""
    day, slots = _scenario_for(seed)
    deployments, running, releases, advisories, open_exposures = \
        _oracle_scenario(client, seed, day)
    dep_index = {d["deployment_id"]: d for d in deployments}
    plan = ok(post(client, OPS, "/plans", {"day": day, "slots": slots}), 201)["plan"]
    assert plan["day"] == day and plan["slots"] == slots
    assert_valid_plan(plan, dep_index, running, releases, advisories, day, slots,
                      open_exposures)


@pytest.mark.policy
@pytest.mark.parametrize("seed", SEEDS)
def test_random_plan_matches_oracle(client, seed):
    """R82, R3, R4 — opt-in: plan matches the §14 starting policy (sorted comparison)."""
    day, slots = _scenario_for(seed)
    deployments, running, releases, advisories, open_exposures = \
        _oracle_scenario(client, seed, day)
    dep_index = {d["deployment_id"]: d for d in deployments}
    plan = ok(post(client, OPS, "/plans", {"day": day, "slots": slots}), 201)["plan"]
    expected = oracle.policy(dep_index, advisories, open_exposures, releases,
                             day=day, slots=slots)
    assert upgrades_as_tuples(plan["upgrades"]) == upgrades_as_tuples(expected)
