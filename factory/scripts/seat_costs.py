#!/usr/bin/env python3
"""Per-seat tokens, wall time and spend for FACTORY.md's "Cost and time" table.

The OpenCode seats do not appear in `usage.json`. This script reads their local
OpenCode SQLite store (always opened read-only, `?mode=ro`), counts the assistant
messages of sessions whose working directory matches `--dir`, and prices them from a
JSON `--prices` table. Claude Code or Codex usage is read from `--usage usage.json` when
present; an empty model mapping is omitted because it contains no counted sessions.

Only session ids, model ids/providers, token counts and timestamps are read or printed;
message text, prompts and tool output are never selected or emitted.

Examples (run with `python3 -I`, standard library only):

    # If each seat has its own OpenCode home:
    python3 -I factory/scripts/seat_costs.py \\
        --dir <result-repo> --prices prices.json \\
        --seat architect=~/homes/architect \\
        --seat builder=~/homes/builder --seat innovator=~/homes/innovator \\
        --usage <result-repo>/usage.json --room <result-repo>/room.json

    # In the box the seats share ~/factory-home, so list the sessions in the result
    # repo, then assign each seat its session ids (repeatable --seat):
    python3 -I factory/scripts/seat_costs.py --home ~/factory-home \\
        --dir /home/factory/dark-factory/band-work/result \\
        --prices prices.json --list-sessions
    python3 -I factory/scripts/seat_costs.py --home ~/factory-home \\
        --dir /home/factory/dark-factory/band-work/result \\
        --prices prices.json \\
        --usage ~/factory-home/dark-factory/band-work/result/usage.json \\
        --room ~/factory-home/dark-factory/band-work/result/room.json \\
        --seat architect=ses_...,ses_... \\
        --seat builder=ses_... \\
        --seat innovator=ses_...

Prices JSON format (US dollars per million tokens; the same field names as
harness/usage.py's PRICES table):

    {
      "deepseek-v4.1-flash": {"input": 0.27, "output": 1.10,
                              "cache_read": 0.07, "cache_write": 0.27},
      "claude-opus-5-5": {"input": 4.0, "output": 20.0,
                          "cache_read": 0.20, "cache_write": 5.0}
    }

A lookup tries `provider/model`, then `model`, then the displayed model name.
Reasoning tokens are billed at the output price (shown separately in the table).
An unknown model is reported as `unpriced`, never guessed.

Exact `harness usage` commands for the box, pointing at the seats' home ONLY so our
own dev Claude sessions under ~/.claude are excluded (`harness/usage.py`'s `--home`
replaces its default `~/.claude*` / `~/.codex*` scan with just the folder(s) given):

    # From the host, after the run (the seats' /home/factory is ~/factory-home, and
    # the workspace argument must be the path as the logs wrote it, inside the box):
    cd starfield-buildathon-2026
    .venv/bin/python -m harness usage /home/factory/dark-factory \\
        --out ~/factory-home/dark-factory/band-work/result/usage.json \\
        --home ~/factory-home/.claude

    # Equivalently, inside the box as the seats' user:
    cd ~/dark-factory/starfield-buildathon-2026
    .venv/bin/python -m harness usage /home/factory/dark-factory \\
        --out /home/factory/dark-factory/band-work/result/usage.json \\
        --home /home/factory/.claude

If the challenger also used Codex, add `--home ~/factory-home/.codex` (or
`--home /home/factory/.codex` inside the box). Never omit `--home`: the default scan
would include the operator's own dev Claude Code sessions.
"""
from __future__ import annotations

import argparse
import json
import os
import sqlite3
import sys
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import quote

DEFAULT_DB = Path.home() / ".local/share/opencode/opencode.db"
FACTORY_DB = Path.home() / "factory-home/.local/share/opencode/opencode.db"
TABLE_HEAD = (
    "| Seat | Harness | Model | Provider | Tokens in | Tokens out | Wall time | Spend (USD) |\n"
    "|---|---|---|---|---|---|---|---|\n"
)


def parse_args(argv: list[str]) -> argparse.Namespace:
    p = argparse.ArgumentParser(
        description="Report per-seat OpenCode and Claude Code tokens, wall time and spend "
                    "in the shape of FACTORY.md's Cost and time table. Reads OpenCode's "
                    "SQLite store strictly read-only and never prints transcript text.",
        epilog=("Exact `harness usage` commands" +
                __doc__.split("Exact `harness usage` commands", 1)[1])
        if "Exact `harness usage` commands" in __doc__ else None,
        formatter_class=argparse.RawDescriptionHelpFormatter,
    )
    p.add_argument("--home", "--opencode-home", dest="home", metavar="PATH",
                   help="OpenCode home directory, its opencode/ directory, or the .db file "
                        "(default: ~/.local/share/opencode/opencode.db, else "
                        "~/factory-home/.local/share/opencode/opencode.db)")
    p.add_argument("--dir", "--repo", dest="dirs", action="append", metavar="DIR",
                   help="count only sessions whose cwd is DIR (repeatable)")
    p.add_argument("--seat", action="append", metavar="NAME=HOME_OR_DB_OR_IDS",
                   help="a seat row. TARGET is an OpenCode home/dir/db, or a comma-"
                        "separated list of session ids in --home's database. Without "
                        "`=`, all filtered sessions in --home. If no --seat is given, one "
                        "row named `opencode` aggregates all filtered sessions.")
    p.add_argument("--usage", metavar="usage.json",
                   help="harness usage JSON for the Claude Code seat")
    p.add_argument("--claude-seat", default="challenger", metavar="NAME",
                   help="seat name for the --usage row (default: challenger)")
    p.add_argument("--claude-provider", default="Anthropic", metavar="NAME",
                   help="provider shown for the --usage row (default: Anthropic)")
    p.add_argument("--prices", metavar="prices.json",
                   help="JSON table of USD per million tokens, keyed by model id")
    p.add_argument("--room", metavar="room.json",
                   help="Band room download; adds delivery time (first to last message "
                        "timestamp) without reading or printing message text")
    p.add_argument("--list-sessions", action="store_true",
                   help="also list counted OpenCode sessions (id, start, model, tokens, "
                        "wall time) so sessions can be assigned to seats by id")
    return p.parse_args(argv)


def norm_dir(value: str) -> str:
    return os.path.normpath(os.path.abspath(os.path.expanduser(str(value))))


def resolve_db(target: str | Path) -> Path:
    """Accept an OpenCode home, its `.local/share/opencode` tree, or a .db file."""
    p = Path(target).expanduser()
    if p.is_file():
        return p
    if p.is_dir():
        for candidate in (
            p / "opencode.db",
            p / ".local/share/opencode/opencode.db",
            p / "local/share/opencode/opencode.db",
        ):
            if candidate.is_file():
                return candidate
        raise FileNotFoundError(f"no opencode.db under {p}")
    raise FileNotFoundError(f"OpenCode store not found: {p}")


def default_home() -> Path:
    if DEFAULT_DB.is_file():
        return DEFAULT_DB
    if FACTORY_DB.is_file():
        return FACTORY_DB
    return DEFAULT_DB


def connect_ro(db_path: Path) -> sqlite3.Connection:
    """Open SQLite strictly read-only. Never writes, never creates."""
    uri = "file:" + quote(str(db_path), safe="/") + "?mode=ro"
    con = sqlite3.connect(uri, uri=True)
    con.row_factory = sqlite3.Row
    return con


def extract_model(model) -> tuple[str, str]:
    if isinstance(model, dict):
        return str(model.get("id") or "unknown"), str(model.get("providerID") or "")
    if isinstance(model, str) and model:
        return model, ""
    return "unknown", ""


# Only model ids and token counts are selected from session_message; content, prompts
# and tool output are never read into this process.
MESSAGE_SQL = """
SELECT
    CASE WHEN json_type(data, '$.model') = 'text'
         THEN json_extract(data, '$.model')
         ELSE json_extract(data, '$.model.id') END AS model_id,
    json_extract(data, '$.model.providerID') AS provider_id,
    COALESCE(json_extract(data, '$.tokens.input'), 0) AS input,
    COALESCE(json_extract(data, '$.tokens.output'), 0) AS output,
    COALESCE(json_extract(data, '$.tokens.reasoning'), 0) AS reasoning,
    COALESCE(json_extract(data, '$.tokens.cache.read'), 0) AS cache_read,
    COALESCE(json_extract(data, '$.tokens.cache.write'), 0) AS cache_write
FROM session_message
WHERE session_id = ? AND type = 'assistant' AND json_type(data, '$.tokens') = 'object'
ORDER BY seq
"""


def display_model(model_id: str, provider: str) -> str:
    return f"{provider}/{model_id}" if provider and not model_id.startswith(f"{provider}/") \
        else model_id


def load_sessions(db_path: Path, dirs: set[str], session_ids: list[str] | None):
    """Sessions with assistant token usage, optionally by id and/or exact cwd."""
    con = connect_ro(db_path)
    records = []
    try:
        if session_ids:
            marks = ",".join("?" for _ in session_ids)
            rows = con.execute(
                f"SELECT id, directory, time_created, time_updated FROM session_v2 "
                f"WHERE id IN ({marks})", session_ids).fetchall()
        else:
            rows = con.execute(
                "SELECT id, directory, time_created, time_updated FROM session_v2"
            ).fetchall()
        for row in rows:
            if dirs and norm_dir(row["directory"] or "") not in dirs:
                continue
            by_model = {}
            for msg in con.execute(MESSAGE_SQL, (row["id"],)):
                model_id, provider = extract_model({
                    "id": msg["model_id"], "providerID": msg["provider_id"]})
                if model_id.startswith("<"):
                    continue
                key = (model_id, provider)
                entry = by_model.setdefault(key, {
                    "input": 0, "output": 0, "reasoning": 0,
                    "cache_read": 0, "cache_write": 0})
                entry["input"] += int(msg["input"] or 0)
                entry["output"] += int(msg["output"] or 0)
                entry["reasoning"] += int(msg["reasoning"] or 0)
                entry["cache_read"] += int(msg["cache_read"] or 0)
                entry["cache_write"] += int(msg["cache_write"] or 0)
            if not by_model:
                continue
            created = int(row["time_created"] or 0)
            updated = int(row["time_updated"] or created)
            records.append({
                "id": row["id"],
                "directory": row["directory"],
                "start_ms": created,
                "end_ms": max(created, updated),
                "by_model": by_model,
            })
    finally:
        con.close()
    return records


def interval_union_ms(intervals: list[tuple[int, int]]) -> int:
    cleaned = sorted((a, b) for a, b in intervals if b > a)
    if not cleaned:
        return 0
    total = 0
    cur_a, cur_b = cleaned[0]
    for a, b in cleaned[1:]:
        if a <= cur_b:
            cur_b = max(cur_b, b)
        else:
            total += cur_b - cur_a
            cur_a, cur_b = a, b
    return total + cur_b - cur_a


def load_prices(path: str | None) -> dict:
    if not path:
        return {}
    with open(Path(path).expanduser(), encoding="utf-8") as fh:
        raw = json.load(fh)
    if isinstance(raw, dict) and isinstance(raw.get("prices"), dict):
        raw = raw["prices"]
    elif isinstance(raw, dict) and isinstance(raw.get("models"), dict):
        raw = raw["models"]
    if not isinstance(raw, dict):
        raise ValueError("--prices must be a JSON object keyed by model id")
    prices = {}
    for model, value in raw.items():
        if not isinstance(value, dict):
            raise ValueError(f"price for {model!r} must be an object")
        prices[str(model)] = {
            "input": float(value.get("input") or 0),
            "output": float(value.get("output") or 0),
            "cache_read": float(value.get("cache_read", value.get("cacheRead", 0)) or 0),
            "cache_write": float(value.get("cache_write", value.get("cacheWrite", 0)) or 0),
        }
    return prices


def lookup_price(prices: dict, model_id: str, provider: str = "",
                 label: str = "") -> dict | None:
    for key in (f"{provider}/{model_id}" if provider else "", model_id, label):
        if key and key in prices:
            return prices[key]
    return None


def cost_usd(counts: dict, price: dict) -> float:
    return (
        counts.get("input", 0) * price["input"]
        + (counts.get("output", 0) + counts.get("reasoning", 0)) * price["output"]
        + counts.get("cache_read", 0) * price["cache_read"]
        + counts.get("cache_write", 0) * price["cache_write"]
    ) / 1_000_000


def add_counts(target: dict, source: dict) -> None:
    for field in ("input", "output", "reasoning", "cache_read", "cache_write"):
        target[field] = target.get(field, 0) + int(source.get(field, 0))


def opencode_row(seat_name: str, sessions: list[dict], prices: dict) -> dict:
    tokens = {}
    models = set()
    providers = set()
    spend = 0.0
    unpriced = False
    for session in sessions:
        for (model_id, provider), counts in session["by_model"].items():
            label = display_model(model_id, provider)
            models.add(label)
            if provider:
                providers.add(provider)
            add_counts(tokens, counts)
            price = lookup_price(prices, model_id, provider, label)
            if price:
                spend += cost_usd(counts, price)
            else:
                unpriced = True
    return {
        "seat": seat_name,
        "harness": "OpenCode",
        "model": ", ".join(sorted(models)) or "—",
        "provider": ", ".join(sorted(providers)) or "—",
        "tokens": tokens,
        "wall_ms": interval_union_ms(
            [(s["start_ms"], s["end_ms"]) for s in sessions]),
        "spend": spend,
        "unpriced": unpriced,
        "has_activity": bool(sessions),
        "intervals": [(s["start_ms"], s["end_ms"]) for s in sessions],
        "sessions": sessions,
    }


def parse_iso_ms(value) -> int | None:
    if not isinstance(value, str) or not value:
        return None
    try:
        dt = datetime.fromisoformat(value.replace("Z", "+00:00"))
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        return int(dt.timestamp() * 1000)
    except ValueError:
        return None


def claude_row(seat_name: str, provider: str, usage_path: Path, prices: dict) -> dict | None:
    with open(usage_path, encoding="utf-8") as fh:
        doc = json.load(fh)
    models_doc = doc.get("models") if isinstance(doc, dict) else None
    if not isinstance(models_doc, dict):
        raise ValueError(f"{usage_path}: expected an object with a `models` mapping")
    if not models_doc:
        return None
    tokens = {}
    models = []
    spend = 0.0
    unpriced = False
    starts, ends = [], []
    for model_name, entry in models_doc.items():
        if not isinstance(entry, dict):
            raise ValueError(
                f"{usage_path}: model entry {model_name!r} must be an object")
        models.append(str(model_name))
        counts = {
            "input": int(entry.get("input") or 0),
            "output": int(entry.get("output") or 0),
            "reasoning": 0,
            "cache_read": int(entry.get("cache_read") or 0),
            "cache_write": int(entry.get("cache_write") or 0),
        }
        add_counts(tokens, counts)
        price = lookup_price(prices, str(model_name), "", str(model_name))
        if price:
            spend += cost_usd(counts, price)
        else:
            unpriced = True
        first, last = parse_iso_ms(entry.get("first")), parse_iso_ms(entry.get("last"))
        if first is not None:
            starts.append(first)
        if last is not None:
            ends.append(last)
    if not models:
        return None
    start_ms = min(starts) if starts else 0
    end_ms = max(ends) if ends else start_ms
    intervals = [(start_ms, end_ms)] if ends and starts and end_ms > start_ms else []
    return {
        "seat": seat_name,
        "harness": "Claude Code",
        "model": ", ".join(sorted(models)) or "—",
        "provider": provider,
        "tokens": tokens,
        "wall_ms": interval_union_ms(intervals),
        "spend": spend,
        "unpriced": unpriced,
        "intervals": intervals,
        "sessions": [],
        "has_activity": True,
    }


def fmt_int(n: int) -> str:
    return f"{n:,}"


def fmt_ms(ms: int) -> str:
    seconds = int(round(ms / 1000))
    hours, rem = divmod(seconds, 3600)
    minutes, secs = divmod(rem, 60)
    if hours:
        return f"{hours}h {minutes:02d}m {secs:02d}s"
    if minutes:
        return f"{minutes}m {secs:02d}s"
    return f"{secs}s"


def fmt_money(row: dict) -> str:
    if row.get("has_activity") is False:
        return "not recorded"
    text = f"${row['spend']:,.4f}"
    return f"{text} + unpriced" if row["unpriced"] else text


def tokens_in_cell(tokens: dict) -> str:
    cache_read = int(tokens.get("cache_read", 0))
    cache_write = int(tokens.get("cache_write", 0))
    return (f"{fmt_int(int(tokens.get('input', 0)))} "
            f"(cache {fmt_int(cache_read)}r / {fmt_int(cache_write)}w)")


def tokens_out_cell(tokens: dict) -> str:
    out = fmt_int(int(tokens.get("output", 0)))
    reasoning = int(tokens.get("reasoning", 0))
    return f"{out} (+{fmt_int(reasoning)} reasoning)" if reasoning else out


def render_row(row: dict) -> str:
    if row.get("has_activity") is False:
        tokens_in = tokens_out = wall_time = "not recorded"
    else:
        tokens_in = tokens_in_cell(row["tokens"])
        tokens_out = tokens_out_cell(row["tokens"])
        wall_time = fmt_ms(row["wall_ms"])
    return (f"| {row['seat']} | {row['harness']} | {row['model']} | {row['provider']} "
            f"| {tokens_in} | {tokens_out} | {wall_time} | {fmt_money(row)} |")


def render_table(rows: list[dict]) -> str:
    lines = [TABLE_HEAD.rstrip("\n")]
    for row in rows:
        lines.append(render_row(row))
    total_tokens = {}
    total_spend = 0.0
    total_unpriced = False
    all_intervals = []
    for row in rows:
        add_counts(total_tokens, row["tokens"])
        total_spend += row["spend"]
        total_unpriced = total_unpriced or row["unpriced"]
        all_intervals.extend(row["intervals"])
    total = {
        "seat": "**Total**",
        "harness": "",
        "model": "",
        "provider": "",
        "tokens": total_tokens,
        "wall_ms": interval_union_ms(all_intervals),
        "spend": total_spend,
        "unpriced": total_unpriced,
        "has_activity": any(row.get("has_activity", True) for row in rows),
    }
    lines.append(render_row(total))
    return "\n".join(lines)


def render_sessions(sessions: list[dict], prices: dict) -> str:
    lines = [
        "| Session | Start (UTC) | Directory | Model | Tokens in | Tokens out | Wall time | Spend (USD) |",
        "|---|---|---|---|---|---|---|---|",
    ]
    for session in sorted(sessions, key=lambda s: (s["start_ms"], s["id"])):
        row = opencode_row(session["id"], [session], prices)
        start = session["start_ms"] / 1000
        at = datetime.fromtimestamp(start, timezone.utc).strftime("%Y-%m-%d %H:%M:%S")
        lines.append(
            f"| {session['id']} | {at} | {session['directory']} "
            f"| {row['model']} | {tokens_in_cell(row['tokens'])} "
            f"| {tokens_out_cell(row['tokens'])} | {fmt_ms(row['wall_ms'])} "
            f"| {fmt_money(row)} |")
    return "\n".join(lines)


def room_timestamp_ms(message: dict) -> int | None:
    for key in ("createdAt", "created_at", "timestamp", "time", "sentAt", "sent_at",
                "createdTime", "date"):
        value = message.get(key)
        if value is None:
            continue
        if isinstance(value, (int, float)):
            return int(value * 1000 if value < 10_000_000_000 else value)
        if isinstance(value, str):
            parsed = parse_iso_ms(value)
            if parsed is not None:
                return parsed
            if value.strip().isdigit():
                number = int(value.strip())
                return number * 1000 if number < 10_000_000_000 else number
    return None


def delivery_time_ms(room_path: Path) -> tuple[int, int, int] | None:
    with open(room_path, encoding="utf-8") as fh:
        room = json.load(fh)
    messages = room.get("messages") if isinstance(room, dict) else None
    if not isinstance(messages, list):
        return None
    times = [t for m in messages if isinstance(m, dict)
             for t in [room_timestamp_ms(m)] if t is not None]
    if not times:
        return None
    return max(times) - min(times), min(times), len(messages)


def seat_targets(args, default_db: Path):
    """Yield (seat_name, db_path, session_ids_or_None)."""
    if not args.seat:
        yield "opencode", default_db, None
        return
    for spec in args.seat:
        if "=" in spec:
            name, target = spec.split("=", 1)
        else:
            name, target = spec, ""
        name = name.strip()
        target = target.strip()
        if not name:
            raise ValueError(f"bad --seat {spec!r}: missing name")
        if not target:
            yield name, default_db, None
            continue
        expanded = Path(target).expanduser()
        if expanded.exists() or "/" in target or target.startswith("~"):
            yield name, resolve_db(expanded), None
            continue
        ids = [part.strip() for part in target.split(",") if part.strip()]
        if ids and all(part.startswith("ses_") for part in ids):
            yield name, default_db, ids
            continue
        raise ValueError(f"bad --seat {spec!r}: target is neither a path nor session ids")


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv if argv is not None else sys.argv[1:])
    prices = load_prices(args.prices)
    dirs = {norm_dir(d) for d in (args.dirs or [])}
    try:
        base_home = resolve_db(args.home) if args.home else default_home()
    except FileNotFoundError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2
    if not base_home.is_file():
        print(f"error: OpenCode database not found: {base_home}", file=sys.stderr)
        return 2

    rows = []
    all_sessions = []
    seen = set()
    for name, db_path, session_ids in seat_targets(args, base_home):
        if not Path(db_path).is_file():
            raise FileNotFoundError(f"OpenCode database not found: {db_path}")
        sessions = load_sessions(db_path, dirs, session_ids)
        if session_ids:
            found = {s["id"] for s in sessions}
            missing = [sid for sid in session_ids if sid not in found]
            if missing:
                print("warning: sessions not found or outside --dir: " + ", ".join(missing),
                      file=sys.stderr)
        rows.append(opencode_row(name, sessions, prices))
        for session in sessions:
            key = (str(db_path), session["id"])
            if key not in seen:
                seen.add(key)
                all_sessions.append(session)

    if args.usage:
        try:
            usage_row = claude_row(args.claude_seat, args.claude_provider,
                                   Path(args.usage).expanduser(), prices)
        except (OSError, ValueError) as exc:
            print(f"error: {exc}", file=sys.stderr)
            return 2
        if usage_row is None:
            print("warning: usage.json contains no Claude Code or Codex models; "
                  "OpenCode seat usage is reported separately", file=sys.stderr)
        else:
            rows.append(usage_row)

    if args.list_sessions:
        print(render_sessions(all_sessions, prices))
        print()
    print(render_table(rows))
    print()
    print("Tokens in: uncached input tokens; cache read/write shown in parentheses. "
          "Reasoning tokens are shown separately and priced as output.")
    if not args.prices:
        print("Note: no --prices table given; spend for recorded usage is unpriced.")
    if args.room:
        delivery = delivery_time_ms(Path(args.room).expanduser())
        if delivery is None:
            print(f"Delivery time: could not find message timestamps in {args.room}")
        else:
            duration, start_ms, count = delivery
            started = datetime.fromtimestamp(start_ms / 1000, timezone.utc).strftime(
                "%Y-%m-%d %H:%M:%S UTC")
            print(f"Delivery time: {fmt_ms(duration)} (first to last of {count} room "
                  f"messages, starting {started})")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
