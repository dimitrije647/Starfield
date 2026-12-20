# Handover: Dark Factory, continuing on Arch Linux

State on 2026-12-20. Our entry for **Starfield × BAND: Dark Factory**, track `exposure`.
Deadline: **2026-12-21 17:00 UTC (18:00 CET)**, confirmed on the event page (the guide itself
does not state the date).

Design and rules are in `AGENTS.md`. The official rules are in `docs/participant-guide.md` inside the
kickoff package, and they win if anything here disagrees.

## Where things stand

| Part | State |
|---|---|
| Factory: four mandates, `FACTORY.md`, dispatch text | Written. `factory/README.md` still has TODOs for the team name and members; `FACTORY.md` keeps TODO cells for the submitted run's measured costs/time, filled in after the submitted run |
| Band messages between the four seats | Confirmed in both directions in a test room on Windows, and on Arch in the box with real `@[[id]]` mentions (#3); the toy practice stage 1 also used real mentions in both directions (#4) |
| Toy practice run in Band | **Stage 1 done, then stopped** (#4): all four seats on the free OpenCode model, Challenger accepted after about 7 minutes, `claimed stage: 1`; the free model's HTTP 429 stopped it before the freeze tag. An Exposure dress rehearsal followed in Band (#33): it reached `claimed stage: 3`, then stalled with no freeze tags and no stage 4; its findings changed the mandates (#43) and `RUNBOOK.md` (#44). The changed mandates have not run in Band yet |
| Exposure stage 1 | Practice version on branch `practice-result`, commit `dfa4c89`. The harness gave `claimed stage: 1` in host and isolated mode; evidence in `band-work/checks/` |
| Exposure stages 2 to 4 | Do not exist |
| Planner | Still the starting policy from the spec, so it scores no improvement |
| Submitted run | **Not started.** It needs a new Band room and a new public result repository (see `RUNBOOK.md`) |

The practice service was built outside a Band room, so it cannot be submitted. It is not copied to
`main`; the branch is enough.

## What is where

| Path | Contents |
|---|---|
| `AGENTS.md` | Goals, design and rules for us. The seats must never load it |
| `factory/` | The real factory: mandates, `FACTORY.md`, `DISPATCH.md`, practice log, mandate check |
| `practice/` | Toy practice kit: setup scripts, mandate and dispatch templates, harness probe |
| `band-work/challenger/` | Requirement list and tests for Exposure stage 1 |
| `band-work/checks/` | Harness results for the practice version of stage 1 |
| `starfield-buildathon-2026-main.zip` | Official kickoff package, identical to upstream commit `eaa253c` |
| Branch `practice-result` | Practice stage 1 service in Go |

## The factory

| Seat | Harness | Model in `factory/` | Model in `practice/` |
|---|---|---|---|
| Architect, Builder, Innovator, Challenger | OpenCode 2.6.5 | `opencode-go/deepseek-v4.1-flash` (needs OpenCode Go) | `opencode/deepseek-v4.1-flash-free` (no sign-in) |

Band version used: 0.6.3. The submitted run uses `opencode-go/deepseek-v4.1-flash` for all four seats
(#32); the mandates and `FACTORY.md` match it.

## Set up the Arch laptop

> **Container option (no sudo):** `box/` runs the seats in a container instead of steps 1–2
> and the separate user. See `box/README.md`. Steps 3–6 then run through `box/box.sh`.

### 1. Packages

```bash
sudo pacman -Syu --needed git python nodejs npm docker docker-buildx unzip curl \
  webkit2gtk-4.1 gtk3 libayatana-appindicator fuse2 nss alsa-lib
sudo npm install -g --allow-scripts=@opencode/cli \
  @opencode/cli@2.6.5
```

Keep `--allow-scripts`: npm 12 otherwise skips the install step of OpenCode and it does not run.
Restart the laptop if the kernel was updated; Docker networking fails until then.

### 2. A separate user for the seats

The seats run without approval prompts and can read everything their user can read. Give them a user
with no SSH keys, no GitHub sign-in, no password store and no `sudo`.

```bash
sudo systemctl enable --now docker
sudo useradd -m factory && sudo passwd factory
sudo usermod -aG docker factory
sudo chmod 700 "$HOME"
```

**Remaining risk:** membership in the `docker` group equals root on the laptop, so this separates
accounts but does not contain a hostile command. Use a laptop or VM without other valuable data or
containers. The seats can also read the Band and OpenCode sign-ins of the `factory` user.

Sign in to the desktop as `factory` for everything below.

### 3. Clone and prepare the workspace

```bash
cd ~
git clone https://github.com/dimitrije647/Starfield.git starfield
cd starfield
practice/setup-workspace.sh <your-band-handle>
```

This creates `~/dark-factory` for the seats and `~/dark-factory-operator` for you. Both are outside the
clone on purpose: a seat started inside it would load `AGENTS.md`. New seats get the prefix `arch-`, so
they do not clash with the seats that already exist on the same Band account.

Playwright does not officially support Arch and installs its Ubuntu 24.04 build of Chromium.

### 4. Check the harness before any agent runs

```bash
cd ~/dark-factory/starfield-buildathon-2026
P=~/starfield/practice/harness-probe/solved
.venv/bin/python -m harness run --track toy --repo $P --stage 4 --out ../band-work/checks/probe-host
.venv/bin/python -m harness run --track toy --repo $P --stage 4 --mode isolated --out ../band-work/checks/probe-isolated
```

Both must print `claimed stage: 4`. The first isolated run builds a 1.9 GB image. `--out` must be a new
folder each time.

### 5. Band

```bash
mkdir -p ~/Apps
curl -fL -o ~/Apps/Band.AppImage https://downloads.band.ai/desktop/latest/linux/jam-amd64.AppImage
chmod +x ~/Apps/Band.AppImage
~/Apps/Band.AppImage
```

Band has no Arch package; its AppImage is the option for other distributions and includes the `band`
command and its background service. The link always gives the newest version, so check it with
`band --version` in a new terminal. If `band` is not found, add its folder:

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc && . ~/.bashrc
```

If the AppImage does not start, unpack it with `~/Apps/Band.AppImage --appimage-extract` and run
`squashfs-root/AppRun`.

Sign in by hand, as `factory`:

1. **Band:** in the app. This can end the Band session on the Windows computer; use **Reconnect** there.
2. **OpenCode:** no sign-in for the free model. OpenCode Go needs its own sign-in (`opencode auth login`).

### 6. Create the practice seats

```bash
cd ~/starfield
practice/create-seats.sh --dry-run
practice/create-seats.sh
```

This only creates the seats. It sends no message and starts no stage.

## Before the Toy practice starts

The project owner approves the start. First check, in this order:

1. The harness probe passes in both modes.
2. `docker ps -a` as `factory` shows no unrelated containers.
3. All four seats answer each other by `@handle` in a separate test room.
4. `~/dark-factory/band-work/toy-result` has no commits.
5. Move the clone `~/starfield` out of the `factory` account. It holds `AGENTS.md` and a solved toy
   service, and the seats must not be able to read either.

Then make a new room, add the four seats and send `~/dark-factory-operator/dispatch/toy-stage-1.txt` to
the Architect. Pick the opening handle from Band's `@` list so that it is a real mention. After that,
only observe. Report after 30 minutes if stage 1 is still running, and do not send stage 2 until its
results have been reviewed.

## Work on the practice service

Do this in a clone under your own user, not `factory`:

```bash
cd ~/starfield
git worktree add ../starfield-practice practice-result
```

## Open items

1. Complete the remaining human/post-run fields: team name and members in
   `factory/README.md`, then the measured submitted-run cost/observations in
   `factory/FACTORY.md`.
2. Do the submitted run: new room, new public result repository, one all-stages-at-once
   dispatch (see `RUNBOOK.md`).
3. Export `room.json` and `usage.json`, then run `harness check` on a fresh clone.

## Tested and not tested on Arch

Tested on 2026-12-20 in a clean Arch container (Python 3.14.10, Node 26.15.1, npm 12.2.3),
using the native separate-user steps above:

- Package names and the npm command above; OpenCode starts.
- `setup-workspace.sh`, including its refusals, and the harness command line.
- Chromium through Playwright.
- The unpacked Band 0.6.3 AppImage: its desktop app, command and background service start.
- `create-seats.sh --dry-run`: Band starts both runtimes for all four seats.

Tested in the `box/` container on Arch (Hyprland, Docker 29.10) on 2026-12-20
(`box/README.md`, `#3`, `#9`, `#33`):

- Image builds; `setup` builds the workspace, harness venv and Chromium; the seats' home
  and Docker daemon are isolated from the host.
- Harness probe: `claimed stage: 4` in host and isolated mode inside the box.
- Band Desktop opens on the host display; Band sign-in through the box worked in `#3`
  with a host-side callback relay and a `/usr/bin/xdg-open` workaround.
- Seat creation, `box/box.sh factory-seats` (`#9`), and real reciprocal `@[[id]]` mentions
  in a test room (`#3`) were verified in the box.
- The Exposure dress rehearsal (`#33`) ran four OpenCode Go seats in the box through the
  all-stages dispatch, commits, official checks and the post-stage-3 stall.

Not tested on Arch: direct FUSE startup of the Band AppImage, the native separate-user
setup's Docker harness runs and real desktop session, interactive OpenCode Go sign-in
through the box's URL relay, and Claude sign-in through the box (no Claude seat is used;
all seats run OpenCode).

## Left out of this repository

Sign-ins and keys, Band agent and room IDs, raw Band logs, the Windows Hyper-V files, and the Windows
Docker wrapper for the harness. None of them is needed on Linux.
