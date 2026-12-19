# Toy practice kit

**This is practice material, not a submission.** The submitted run starts fresh, in a new room and
a new result repository. The generic mandates in `../factory/mandates/` are the real ones; the
copies here add only exact Band handles, the free OpenCode model and a short "Seat setup" block.

Keep this folder away from the seats: `harness-probe/` holds a solved toy service.

| Path | What it is |
|---|---|
| `setup-workspace.sh` | Prepares the workspace on Linux and fills in the templates |
| `create-seats.sh` | Creates the four seats in Band; has `--dry-run` |
| `mandates/`, `dispatch/` | Templates; `{{OWNER}}`, `{{PREFIX}}` and `{{WORKSPACE}}` are filled in by the setup script |
| `harness-probe/solved/` | Small correct toy service, for checking the harness itself |
| `PREFLIGHT-01.md` | Why the first practice run was stopped on Windows |

Harness results on Windows (Docker Desktop, 2026-12-19): the probe claims stage 4 in host mode
(38 s) and in isolated mode (6 min the first time, with image builds). The unchanged kickoff
`scaffold/` claims nothing, as it should.

The `arch-` prefix makes the seat names `arch-Architect` and so on. `harness check` matches seat
names against `mandates/<name>.md`, so a toy `harness check` needs the mandates committed as
`mandates/arch-architect.md` and so on. The submitted run must use unprefixed names; see
`../factory/FACTORY.md`, Setup step 2.

Steps and current status are in `../HANDOVER.md`.
