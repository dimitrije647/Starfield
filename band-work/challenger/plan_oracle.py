"""Independent reference implementation of spec §14 (the starting policy).

Pure functions: state in, plan out. No I/O, no service calls, no dependency on
anything but the spec. `test_spec.py` uses `policy(...)` to compare a service's
POST /plans against this reference on randomized small scenarios.

Spec §14 is *a starting point, not a requirement*: a service that plans better
ends the quarter with a lower loss. The hard requirements are §1 rules 3 and 4,
which `test_spec.py` checks independently of this oracle. The oracle is the
reference behaviour a service following the default policy should match exactly.
"""
from __future__ import annotations


def version_key(v: str) -> tuple[int, int, int]:
    """A version as comparable numbers (spec §3). Valid inputs are assumed."""
    return tuple(int(p) for p in v.split("."))


def inside(v: str, ranges: list) -> bool:
    """Whether `v` lies inside any of `ranges` (spec §3)."""
    at = version_key(v)
    for r in ranges:
        introduced, fixed = r["introduced"], r["fixed"]
        low = introduced is None or at >= version_key(introduced)
        high = fixed is None or at < version_key(fixed)
        if low and high:
            return True
    return False


# spec §9: severity floor, days to fix.
_BANDS = ((90, 7), (70, 30), (40, 90), (0, 180))


def fix_by(opened_day: int, severity: int) -> int:
    """The fix-by day of an exposure opened on `opened_day` (spec §9)."""
    for floor, days in _BANDS:
        if severity >= floor:
            return opened_day + days
    return opened_day + 180  # unreachable for severity >= 0


def weight(criticality: int, severity: int, exploited_day, day: int, due: int) -> int:
    """An open exposure's weight on `day` (spec §11)."""
    exploited = exploited_day is not None and exploited_day <= day
    overdue = day > due
    return criticality * severity * (10 if exploited else 1) * (5 if overdue else 1)


def policy(deployments: dict, advisories: dict, exposures: list, releases: dict,
           day: int, slots: int) -> list:
    """Spec §14 starting policy, as a pure function.

    Parameters
    ----------
    deployments:
        {deployment_id: {"criticality": int, "windows": [int],
                         "packages": {package: version}}}
    advisories:
        {advisory_id: {"package": str, "ranges": [{"introduced": v|None,
                                                   "fixed": v|None}],
                       "severity": int, "exploited_day": int|None}}
    exposures:
        open exposures, each {"deployment_id", "advisory_id", "package",
                              "version", "opened_day"}.
    releases:
        {package: [versions]} (any order; versions compared numerically).
    day, slots:
        the plan's day and slot budget.

    Returns
    -------
    The list of upgrades `{"deployment_id", "package", "version"}` in §14 order.
    """
    def closers(pkg: str, running: str, adv) -> list:
        """Released versions newer than `running` outside every range of `adv`."""
        out = [v for v in releases.get(pkg, ())
               if version_key(v) > version_key(running) and not inside(v, adv["ranges"])]
        return out

    ranked = []
    for e in exposures:
        deployment = deployments[e["deployment_id"]]
        if day % 7 not in deployment["windows"]:
            continue
        advisory = advisories[e["advisory_id"]]
        running = e["version"]
        if not closers(e["package"], running, advisory):
            continue
        due = fix_by(e["opened_day"], advisory["severity"])
        w = weight(deployment["criticality"], advisory["severity"],
                   advisory["exploited_day"], day, due)
        ranked.append((w, e["deployment_id"], e["advisory_id"], e["package"], running, advisory))

    ranked.sort(key=lambda item: (-item[0], item[1], item[2]))

    plan, done = [], set()
    for _w, dep, _adv_id, pkg, running, advisory in ranked:
        if len(plan) >= slots:
            break
        if (dep, pkg) in done:
            continue
        target = min(closers(pkg, running, advisory), key=version_key)
        plan.append({"deployment_id": dep, "package": pkg, "version": target})
        done.add((dep, pkg))
    return plan
