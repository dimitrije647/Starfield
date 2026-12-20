# Video shot list — 3–5 minutes

Goal: show the factory working — the room, a handoff between seats, and the result
it produced. Record the **submitted run only**, in the Band Desktop room or the Band
console, after the run has finished. The video is not a slideshow: show the room log,
the seats' messages, the repository, the harness verdict, and the service.

What the rubric looks for on camera:

- the human dispatch is the **only** human input — no steering, approvals, hints or reruns
- work is **distributed** across seats, not carried by one
- handoffs address the other seat by literal `@handle` and carry the complete task and requirements
- review **changed** the work: a rejection names the failure and the fix comes back through the room
- each stage folder is **frozen** and never changes after the next spec opens
- the code traces to the room, and the final harness check prints its `claimed stage` line
- the result it built, including the UI where the stage has one

## Fill from the submitted run before recording

| Run fact | Value |
|---|---|
| Stage reached | <<FILL>> |
| Final isolated verdict line | <<FILL>> |
| Dispatch message(s) | <<FILL>> |
| Handoff by `@handle` | <<FILL>> |
| A rejection and its fix (or, if everything was accepted first time, the strongest real review exchange) | <<FILL>> |
| Frozen stage announcement and tag/hash | <<FILL>> |
| Final isolated check log/report path | <<FILL>> |
| Service URL and start command from `RUN.md` | <<FILL>> |

If the submitted run had no rejection, say so in the video and show the closest real
review exchange or acceptance with evidence. Never reuse a practice room, and never
invent a message. A correct item accepted first time loses nothing; a staged rejection
would be a fake.

## Shots

### 0:00–0:20 — Opening

- Screen: `README.md` and the `FACTORY.md` seat table.
- Caption or voiceover: what the factory is, the exposure track, and the stage reached in
  the submitted run (from the table above).

### 0:20–0:50 — The dispatch is the only human input

- Band console room, scrolled to the beginning.
- Show the human dispatch (row **Dispatch message(s)**) and point out it gives only the
  task, spec path and workspace paths — no design and no verdict.
- Scroll the room and show there is no human message between the dispatch and the
  architect's final report: no approvals, hints or reruns. (If there is one, the run is
  not a valid submitted run; fix the run rather than hiding it.)

### 0:50–1:30 — A handoff by `@handle`

- Show the architect's first handoff of the stage to `@challenger` carrying the complete
  task and full requirements.
- Show the challenger's reply by `@handle` with the numbered requirement list, sent
  before any code existed.
- Show a work-item handoff to `@builder` or `@innovator` with the requirements and task,
  and the implementer's reply by `@handle` with the full committed revision hash.
- Point out literal `@handle` mentions and numbered split messages (`1/n`, `2/n`, …).

### 1:30–2:15 — A rejection and its fix

- Show the challenger rejecting a change: failing command, its output, and the
  requirement item broken.
- Show the implementer's fix reply with the new full committed revision hash; in a
  terminal, show the commit if useful (`git show --stat <full-hash>`).
- Show the challenger accepting with the passing command and evidence.
- Use the real exchange from the table. If none was rejected, show the strongest real
  review exchange instead and say so.

### 2:15–2:40 — A frozen stage

- Show the architect's "stage-N frozen at <hash>" message by `@handle` to all seats
  (row **Frozen stage announcement and tag/hash**).
- Terminal: `git tag --list 'stage-*'` and `git log --oneline --decorate -5` in the
  result repository to show the tag and commit; optionally show the next stage folder
  was copied forward and has no nested `.git`.

### 2:40–3:15 — The harness verdict line

- Show the final isolated check output or report from the submitted run (row **Final
  isolated check log/report path**), highlighting the `claimed stage` line.
- Say who ran it: only `@challenger` runs the official checks, one at a time, and the
  final check of each stage runs in isolated mode (no outbound network, 2 vCPU, 3 GiB).
- Mention that a later stage's overshoot line is expected to fail and is not a failure.

### 3:15–3:50 — The result and the UI

- Start the service in a clean container as its `stage-N/RUN.md` says (row **Service URL
  and start command**).
- Browser: show the dashboard and its main states (fleet, exposures, the daily plan,
  and the states the stage-2 spec asks for). Point out it is served by the service
  itself with no external hosts.
- If the run stopped before the dashboard stage, show the stage-1 service answering a
  real request and say the dashboard arrives at stage 2. Do not show a later-stage UI
  or a mock-up.
- Optionally show `git log --oneline` with the seats' commits so the code is visibly
  traceable to the room.

### 3:50–4:20 — Cost, caught bad result, close

- Show the `FACTORY.md` cost/time table and the bad result the factory caught (from the
  submitted run, or from the practice log labelled as practice).
- One line on what we'd change.
- End card: repository URL, presentation, stage reached.

Total target: about 4:20, inside the 3–5 minute limit. Trim pauses, not evidence.

## Recording on Arch / Wayland

Install what you need:

```sh
sudo pacman -S --needed wf-recorder slurp obs-studio ffmpeg
```

**wf-recorder** (wlroots compositors such as Hyprland, Sway, Wayfire):

```sh
mkdir -p ~/Videos
# Whole focused output:
wf-recorder -f ~/Videos/factory-room.mp4
# Or select one region/window with the mouse:
wf-recorder -g "$(slurp)" -f ~/Videos/factory-room.mp4
# Stop with Ctrl+C.
```

Check the duration and file:

```sh
ffprobe -v error -show_entries format=duration -of default=nw=1:nk=1 ~/Videos/factory-room.mp4
```

**OBS** (GNOME, KDE, or when you want a microphone or scene switching):

```sh
obs
```

- Settings → Video: 1920×1080, 30 fps.
- Sources → `+` → **Screen Capture (PipeWire)**, pick the monitor or the Band window.
- On Wayland, OBS uses PipeWire and `xdg-desktop-portal`; accept the screen-share prompt.
- Add an Audio Input Capture source if you narrate, then Start Recording.

Capture at 1080p/30 fps so `@handles`, commit hashes and the `claimed stage` line are
readable. If the recording runs past 5 minutes, trim only pauses or dead air; do not
edit or reorder room messages.

## Privacy and honesty before you publish

- Close notifications and sign-in windows; never show API keys, tokens, Band or Claude
  sign-ins, `~/factory-home`, unrelated repositories, or raw Band downloads that may
  hold credentials.
- Show the real room and real logs from the submitted run. Do not paste in or reenact
  messages that were not in the room.
- Do not rerun or "fix" the submitted run for the camera. Post-run checks on a fresh
  clone are fine as extra evidence, but label them as post-run.
- Keep the original recording and submit the trimmed 3–5 minute cut with the repository
  URL and presentation.
