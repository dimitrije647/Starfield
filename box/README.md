# The seats' computer, as a container

Replaces steps 1–2 of `../HANDOVER.md` (pacman packages and a second Linux user). No sudo:
the operator only needs to be in the `docker` group.

Inside the container, the seats run as `factory` (uid 1000). They see:

- `/home/factory`, a bind mount of `~/factory-home` on the host (`FACTORY_HOME` overrides it).
  The workspace is `/home/factory/dark-factory`; sign-ins for Band, Claude Code and OpenCode
  live here too.
- A Docker daemon of their own, with its data in the volume `dark-factory-docker`. They
  cannot list or remove the host's containers.
- The XWayland socket, so Band Desktop can open a window on the host.

They do not see the operator's home, SSH keys, Git sign-in, this repository or its
`AGENTS.md`. `setup` copies in only `setup-workspace.sh`, `create-seats.sh`, `mandates/` and
`dispatch/`, never `harness-probe/`.

**Remaining risk:** the container is `--privileged` so its Docker daemon works. That stops
accidents and keeps the seats from reaching host files, but a seat that deliberately tried
to escape could. This is the same exposure as the handover's `docker` group. X11 clients can
also read each other's input, so the Band window could see keystrokes typed into other
XWayland windows. Native Wayland windows are not visible to it.

The operator files that `setup` writes (`~/dark-factory-operator`: filled-in mandates and
dispatch texts) are readable by the seats, as they would be under a shared user. They hold
nothing the seats should not see; keep anything that does on the host.

## Use

```bash
box/box.sh build              # image: Band, OpenCode, Claude Code, Go, Python, dockerd
box/box.sh up                 # start it
box/box.sh setup <band-handle> [prefix]   # workspace + harness venv + Chromium, as factory
box/box.sh gui                # Band Desktop window; sign in to Band here (the CLI is refused)
box/box.sh urls               # sign-in links the box wanted to open; open them on the host
box/box.sh shell              # shell as factory
#   claude, then /login       # Claude subscription
#   opencode auth login       # only for OpenCode Go
box/box.sh seats --dry-run && box/box.sh seats
box/box.sh down               # stop; home and Docker data are kept
```

Harness probe inside the box, from `box/box.sh shell` after `setup` (copy the probe in
first, then delete it before any seat starts):

```bash
cd ~/dark-factory/starfield-buildathon-2026
.venv/bin/python -m harness run --track toy --repo /tmp/probe --stage 4 --mode isolated --out /tmp/probe-out
```

The room is downloaded from the Band console in the host browser, as the participant guide
describes; nothing in the box is needed for that.

## Tested on 2026-12-20 (Arch, Hyprland, Docker 29.10)

- Image builds; Band 0.6.3, OpenCode 2.6.5, Claude Code 2.1.353, Go 1.27.5, Python 3.12.
- The seats' user sees an empty home, not the host's; its Docker lists no host containers.
- `setup` builds the workspace, harness venv and Chromium.
- Harness probe (solved toy service, `--stage 4`): `claimed stage: 4` in host and isolated
  mode inside the box.
- Band Desktop opens on the host display and starts `jamd`.

Not tested yet: Band and Claude sign-in through the box, creating seats, messages in a room.
