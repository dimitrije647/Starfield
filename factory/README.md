# <TEAM NAME> — Starfield × BAND: Dark Factory

- **Team:** TODO (team name and members)
- **Track:** TODO (e.g. `exposure`)
- **Entry:** a factory of coding-agent seats that built the service in `stage-1/`
  through `stage-N/`.

## How to read this repository

- `FACTORY.md` — the factory: seats, setup, the stage loop, working modes, design
  choices, what it cost, and how it catches and recovers from bad work.
- `mandates/` — one generic mandate per seat, each naming its harness and model.
- `stage-1/`, `stage-2/`, … — one complete, buildable service per stage, each carried
  forward and extended from the previous one. Each has its own `Dockerfile`, `RUN.md`
  and source.
- `room.json` (or `room-1.json` … `room-4.json`) — the room log, downloaded from Band
  unchanged. It is the evidence that the seats did the work; the dispatches are in
  `room.json`.
- `usage.json` — the model tokens and times reported for the seats that appear in it.
- `checks/` — the verifier's independent requirement tests and verdict notes, outside
  the stage folders.

The result repository contains only what is listed above.

## Quick start

Follow `stage-1/RUN.md` to build and run the service in a clean container. Each later
stage folder builds the same way.

## TODO

- TODO: fill in the team and track above.
- TODO: replace every remaining placeholder after the final run.
