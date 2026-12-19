#!/usr/bin/env python
r"""Kill -9 durability + idempotency-across-restart check (spec §2 R7, §12 R77).

Given env `SERVICE_CMD` (a shell command that starts the service on `$PORT` with
`$DATA_DIR`), this script:

  1. starts the service and waits for /health,
  2. writes state through the public API (reset, releases, advisory, scan, plan at day 5),
  3. SIGKILLs the process group (no chance to shut down),
  4. waits for the port to be free and restarts the service on the same DATA_DIR,
  5. verifies the state, the highest accepted day and idempotent replays persisted.

Output of the service goes to `$SERVICE_LOG` (default: a fresh temporary file).

Usage:

    SERVICE_CMD="./service --port \$PORT --data \$DATA_DIR" \
    PORT=18080 DATA_DIR=/tmp/opencode/exp-data \
    .venv/bin/python restart_test.py

Exit code 0 on success, non-zero on failure.
"""
from __future__ import annotations

import os
import signal
import socket
import subprocess
import sys
import tempfile
import time

import httpx

SERVICE_CMD = os.environ.get("SERVICE_CMD")
PORT = int(os.environ.get("PORT", "18080"))
DATA_DIR = os.environ.get("DATA_DIR") or tempfile.mkdtemp(prefix="exposure-data-")
_fd, _default_log = tempfile.mkstemp(prefix="exposure-restart-", suffix=".log")
os.close(_fd)
SERVICE_LOG = os.environ.get("SERVICE_LOG") or _default_log
BASE = f"http://127.0.0.1:{PORT}"

FEED, SCANNER, OPS = "feed-token", "scanner-token", "ops-token"
FLEET = {
    "teams": [{"team_id": "t1", "token": "team-token-t1"}],
    "deployments": [{"deployment_id": "d1", "team_id": "t1",
                     "criticality": 3, "windows": [0, 5]}],
    "feed_token": FEED, "scanner_token": SCANNER, "ops_token": OPS,
}


def wait_health(proc: subprocess.Popen, timeout: int = 60) -> None:
    deadline = time.monotonic() + timeout
    while True:
        if proc.poll() is not None:
            raise RuntimeError(f"service exited early with code {proc.returncode} "
                               f"(log: {SERVICE_LOG})")
        try:
            if httpx.get(f"{BASE}/health", timeout=2).status_code == 200:
                return
        except httpx.HTTPError:
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError(f"no /health within 60s of start (log: {SERVICE_LOG})")
        time.sleep(0.25)


def port_is_free() -> bool:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.settimeout(0.2)
        return sock.connect_ex(("127.0.0.1", PORT)) != 0


def wait_port_free(timeout: float = 10.0) -> None:
    deadline = time.monotonic() + timeout
    while True:
        if port_is_free():
            return
        if time.monotonic() >= deadline:
            raise RuntimeError(f"port {PORT} still in use after {timeout:g}s")
        time.sleep(0.05)


def start() -> subprocess.Popen:
    env = dict(os.environ, PORT=str(PORT), DATA_DIR=DATA_DIR)
    with open(SERVICE_LOG, "ab") as log:
        proc = subprocess.Popen(SERVICE_CMD, shell=True, env=env,
                                stdout=log, stderr=subprocess.STDOUT,
                                start_new_session=True)
    wait_health(proc)
    return proc


def kill(proc: subprocess.Popen) -> None:
    try:
        os.killpg(proc.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    try:
        proc.wait(timeout=10)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait()


def post(client, token, path, body, key):
    return client.post(path, json=body, headers={
        "Authorization": f"Bearer {token}", "Idempotency-Key": key})


def main() -> int:
    if not SERVICE_CMD:
        print("FAIL: SERVICE_CMD is not set", file=sys.stderr)
        return 2

    wait_port_free()
    proc = start()
    try:
        with httpx.Client(base_url=BASE, timeout=5) as c:
            assert c.post("/_test/reset", json=FLEET).status_code == 204
            release_key = "durable-key-1"
            first_release = post(c, FEED, "/releases",
                                 {"package": "libz", "version": "1.0.0", "day": 0},
                                 release_key)
            assert first_release.status_code == 201, first_release.text
            first_release_json = first_release.json()
            assert post(c, FEED, "/releases",
                        {"package": "libz", "version": "1.2.0", "day": 0}, "k2").status_code \
                == 201
            assert post(c, FEED, "/advisories", {
                "advisory_id": "A1", "package": "libz",
                "ranges": [{"introduced": "1.0.0", "fixed": "1.2.0"}],
                "severity": 50, "likelihood": 100, "day": 0}, "k3").status_code == 201
            assert post(c, SCANNER, "/deployments/d1/scans",
                        {"day": 0, "packages": [{"package": "libz", "version": "1.0.0"}]},
                        "k4").status_code == 200
            # Plan at day 5 (d1's windows include day 5), raising the highest accepted day.
            plan_resp = post(c, OPS, "/plans", {"day": 5, "slots": 1}, "k5")
            assert plan_resp.status_code == 201, plan_resp.text
            upgrades = plan_resp.json()["plan"]["upgrades"]
            assert len(upgrades) == 1, plan_resp.text
            assert (upgrades[0]["deployment_id"], upgrades[0]["package"],
                    upgrades[0]["version"]) == ("d1", "libz", "1.2.0"), plan_resp.text
    finally:
        kill(proc)

    wait_port_free()
    proc = start()
    try:
        with httpx.Client(base_url=BASE, timeout=5) as c:
            auth = {"Authorization": f"Bearer {OPS}"}
            s = c.get("/summary", headers=auth).json()
            assert s["day"] == 5, s
            assert s["open_exposures"] == 1, s
            dep = c.get("/deployments/d1", headers=auth).json()["deployment"]
            packages = dep["packages"]
            assert len(packages) == 1 and \
                (packages[0]["package"], packages[0]["version"]) == ("libz", "1.0.0"), dep
            exp = c.get("/exposures", headers=auth).json()["exposures"]
            assert len(exp) == 1 and exp[0]["advisory_id"] == "A1", exp
            # the plan survived: day 5 is still taken
            r = post(c, OPS, "/plans", {"day": 5, "slots": 1}, "k6")
            assert r.status_code == 409 and r.json()["error"]["code"] == "already_planned", \
                r.text
            # the highest accepted day survived: day 4 is stale
            r = post(c, FEED, "/releases",
                     {"package": "libz", "version": "1.4.0", "day": 4}, "k8")
            assert r.status_code == 409 and r.json()["error"]["code"] == "stale_time", r.text
            # the idempotent replay survived the restart (and beats stale_time)
            r = post(c, FEED, "/releases",
                     {"package": "libz", "version": "1.0.0", "day": 0}, release_key)
            assert r.status_code == 201 and r.json() == first_release_json, r.text
            # and the release was not duplicated
            r = post(c, FEED, "/releases",
                     {"package": "libz", "version": "1.0.0", "day": 5}, "k7")
            assert r.status_code == 409 and r.json()["error"]["code"] == "already_released", \
                r.text
        print("PASS: state, highest day and idempotent replays survived kill -9 + restart")
        return 0
    finally:
        kill(proc)


if __name__ == "__main__":
    sys.exit(main())
