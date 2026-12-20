#!/usr/bin/env python3
"""Summarise a Band room download without printing any message bodies.

Reads `room.json` (or the per-stage `room-N.json` files in a result repository) using the
harness's own parser in `starfield-buildathon-2026/harness/check.py`, so the seat, mention,
reciprocity and message-type rules match `harness check` exactly.

Outputs only counts, handles, seat names and times:
  - seats seen and messages per seat
  - reciprocal @handle pairs (gate 2)
  - first/last seat message time and delivery time
  - every non-seat message after the first dispatch (autonomy: there should be none)

Usage: python3 -I room_summary.py <room.json | result-repository>
"""
from __future__ import annotations

import json
import sys
from datetime import datetime, timezone
from pathlib import Path

KICKOFF = Path(__file__).resolve().parent.parent.parent / "starfield-buildathon-2026"
if str(KICKOFF) not in sys.path:
    sys.path.insert(0, str(KICKOFF))

try:
    from harness import check as harness_check
except ImportError as exc:
    print(f"error: cannot import harness.check from {KICKOFF}: {exc}", file=sys.stderr)
    raise SystemExit(2) from exc


def parse_time(value) -> datetime | None:
    if not isinstance(value, str) or not value:
        return None
    try:
        parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None
    if parsed.tzinfo is None:
        parsed = parsed.replace(tzinfo=timezone.utc)
    return parsed


def format_time(value: datetime) -> str:
    return value.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")


def format_duration(seconds: float) -> str:
    whole = max(0, int(round(seconds)))
    hours, remainder = divmod(whole, 3600)
    minutes, secs = divmod(remainder, 60)
    return f"{hours:02d}:{minutes:02d}:{secs:02d}"


def resolve_files(target: Path) -> list[Path]:
    if target.is_dir():
        files = harness_check.room_files(target)
        if not files:
            raise FileNotFoundError(
                "room.json is missing (and no room-1.json..room-4.json was found) under "
                f"{target}")
        return files
    if target.is_file():
        return [target]
    raise FileNotFoundError(f"{target} is not a file or directory")


def read_room_file(path: Path) -> tuple[dict, list]:
    try:
        raw = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeDecodeError, json.JSONDecodeError) as exc:
        raise ValueError(
            f"{path.name} could not be read as JSON ({type(exc).__name__})") from exc
    try:
        return harness_check.parse_room(raw)
    except (ValueError, KeyError, TypeError) as exc:
        raise ValueError(f"{path.name} is not a Band room download: {exc}") from exc


def main(argv: list[str]) -> int:
    if len(argv) != 2:
        print("usage: room_summary.py <room.json | result-repository>", file=sys.stderr)
        return 2

    target = Path(argv[1])
    try:
        files = resolve_files(target)
        rooms = [(path, *read_room_file(path)) for path in files]
    except (OSError, ValueError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1

    seats: dict[str, str] = {}
    messages: list = []
    for _path, room_seats, room_messages in rooms:
        seats.update(room_seats)
        messages += room_messages

    print(f"Seats seen: {len(seats)}")
    for seat_id in sorted(seats, key=lambda sid: (str(seats[sid]).lower(), sid)):
        seat_messages = [m for m in messages if m.get("senderId") == seat_id]
        text_messages = [
            m for m in seat_messages
            if str(m.get("senderType", "")).lower() == "agent"
            and m.get("messageType") == "text"
        ]
        print(f"  {seats[seat_id]}  @[[{seat_id}]]  "
              f"messages={len(seat_messages)} text={len(text_messages)}")

    said = harness_check.said(messages)
    edge_counts: dict[tuple[str, str], int] = {}
    for message in said:
        sender = message.get("senderId")
        if not sender:
            continue
        for target_id in seats:
            if target_id != sender and harness_check.mentions(
                    message.get("content"), target_id):
                edge = (sender, target_id)
                edge_counts[edge] = edge_counts.get(edge, 0) + 1

    pairs: list[tuple[str, str, int, int]] = []
    seen: set[tuple[str, str]] = set()
    for a, b in sorted(edge_counts):
        if (b, a) in edge_counts and a in seats and b in seats:
            key = (a, b) if a < b else (b, a)
            if key in seen:
                continue
            seen.add(key)
            pairs.append((key[0], key[1], edge_counts[(key[0], key[1])],
                          edge_counts[(key[1], key[0])]))

    print(f"Reciprocal @handle pairs (gate 2): {len(pairs)}")
    for a, b, forward, back in pairs:
        print(f"  {seats[a]} @[[{a}]] <-> {seats[b]} @[[{b}]]  "
              f"({forward} one way, {back} the other, seat text messages)")
    if not pairs:
        print("  FAIL: no two seats exchanged @handle text messages in both directions")

    print("Delivery window (first to last seat message):")
    total_seconds = 0.0
    for path, _room_seats, room_messages in rooms:
        stamps = []
        for message in room_messages:
            if str(message.get("senderType", "")).lower() == "agent":
                stamp = parse_time(message.get("insertedAt"))
                if stamp is not None:
                    stamps.append(stamp)
        if not stamps:
            print(f"  {path.name}: no seat messages with timestamps")
            continue
        first, last = min(stamps), max(stamps)
        seconds = (last - first).total_seconds()
        total_seconds += seconds
        label = f"{path.name}: " if len(rooms) > 1 else ""
        print(f"  {label}first {format_time(first)}  last {format_time(last)}  "
              f"duration {format_duration(seconds)}")
    print(f"  delivery time: {format_duration(total_seconds)}"
          + (" (sum across rooms)" if len(rooms) > 1 else ""))

    later_non_seat: list[tuple[str, dict]] = []
    for path, _room_seats, room_messages in rooms:
        first_dispatch = None
        for index, message in enumerate(room_messages):
            if str(message.get("senderType", "")).lower() != "agent":
                first_dispatch = index
                break
        if first_dispatch is None:
            continue
        for message in room_messages[first_dispatch + 1:]:
            if str(message.get("senderType", "")).lower() != "agent":
                later_non_seat.append((path.name, message))

    print("Non-seat messages after first dispatch (autonomy): "
          f"{len(later_non_seat)}")
    for filename, message in later_non_seat:
        prefix = f"{filename}: " if len(rooms) > 1 else ""
        print(f"  {prefix}{message.get('insertedAt', '?')} "
              f"handle=@[[{message.get('senderId', '?')}]] "
              f"senderType={message.get('senderType', '?')} "
              f"messageType={message.get('messageType', '?')}")
    if not later_non_seat:
        print("  none")

    if not pairs or later_non_seat:
        print("room summary: FAILED")
        return 1
    print("room summary: ok")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
