# Video Storage — Hardware Verification Plan

This file is a running checklist of things to verify on a real Pi after
each phase of the video-storage rollout lands. 

For each phase the verification is split into:
- **Setup** — what to do before testing
- **Happy path** — the golden flow that must work
- **Edge cases** — failure modes that must be observable, not silent

---

## Phase 1 — Canonical run naming + single log file

Status: code merged in commit `fde90d6`.

### Setup

- [ ] `make rpi` on the Pi to install the new server binary and bounce the systemd unit
- [ ] `journalctl -u rats-box-server -f` running in another window so you can see startup logs
- [ ] Confirm `~/rats_data/` exists; OK if it has old `<ts>_<box>` style dirs (they're ignored by index resolution)

### Happy path

- [ ] From the GUI, trigger a `/run` (e.g. `five_choice --mouse-id M042 --num-trials 5`)
- [ ] In `~/rats_data/`, confirm a new directory exists named exactly:
      `00001_<YYYYMMDD_HHMMSS>_<your-box-name>_M042`
      (or `_unknown` if mouse id missing, etc.)
- [ ] Inside that dir, confirm a single `.log` file exists named `<dirname>.log` — **no `session.log`, no `rats_system_*.log`**
- [ ] Open the log: should contain Python structured log lines (timestamp, level, module) AND any bare `print()` output, in chronological order, no duplicate lines
- [ ] In the GUI dashboard, the log tail streams in real time
- [ ] After the run ends, run a second `/run` and confirm the new dir is `00002_<...>` (index incremented)
- [ ] In the GUI history pane, both runs appear with the new long path

### Edge cases

- [ ] Trigger a `/run` with no `--mouse-id` flag → run dir ends in `_unknown`
- [ ] If the box has no human-readable name set (`/etc/rats_box_config.json` missing or `{"name":""}`), the box-name slot is filled with the OS hostname (`hostname` on the Pi). Same fallback chain the GUI/CLI use for display: `name → hostname → IP`. Only if both fail does it fall back to `unknown`.
- [ ] Run with a name containing spaces (`--mouse-id "M 42"`) → spaces become `_` in the filename
- [ ] Stop the server mid-run, restart, run another `/run` → new index is max(existing run dirs)+1, never less

---

## Phase 2 — Recording (ffmpeg, 1:1 with /run)

Status: code merged (this commit).

### Setup

- [ ] Plug the Arducam B0506 into a Pi USB port; `lsusb` should list it
- [ ] `ls /dev/video*` shows at least `/dev/video0`
- [ ] `v4l2-ctl --list-formats-ext -d /dev/video0` confirms MJPEG @ 1920x1080 @ 30fps is advertised
- [ ] `apt install ffmpeg` if not already present; `ffmpeg -version` works
- [ ] On a Pi 3B+/4 confirm `h264_v4l2m2m` is in `ffmpeg -encoders | grep h264`. If not, the recorder will fail on Start; you can override with `--encoder=libx264` later (not yet a flag — bump if needed)
- [ ] `make rpi` to install the new server with recording enabled
- [ ] `mkdir -p ~/rats_videos` (the runner creates it, but pre-creating helps verify perms)

### Happy path

- [ ] Trigger a `/run` from the GUI. Server log should print `Recording enabled: device=/dev/video0 video-dir=/home/pi/rats_videos`
- [ ] Within ~1.5 s of the GUI submit, `ls ~/rats_videos/` shows `<run-name>.mp4` and the file size is growing (`watch -n 0.5 ls -la ~/rats_videos/`)
- [ ] `curl http://<box>:8000/status | jq` shows a `recording` block with `active: true`, `failed: false`
- [ ] Let the run end naturally (e.g. `--num-trials 3`). After the subprocess exits, allow up to 10 s for ffmpeg's MP4 trailer flush
- [ ] `/status` afterward shows `recording.active: false`, `failed: false`
- [ ] Copy the MP4 off the Pi (`scp pi@box:~/rats_videos/<file>.mp4 .`); play in VLC. It should be playable end-to-end with no warnings about missing trailer
- [ ] Run a second `/run` immediately after — confirm the previous video file is intact and the new run produces a new `<00002_...>.mp4`

### Edge cases — these are the ones I worry about

- [ ] `DELETE /run` mid-run: subprocess gets SIGTERM, ffmpeg gets SIGINT, MP4 should still be playable in VLC. Stop response time should be ≤ 15 s (10 s grace + slack)
- [ ] **Camera unplugged mid-run**: `/status` should flip to `recording.failed: true` with a non-empty `reason`. The Python script should keep running (the experiment doesn't abort)
- [ ] **Camera not connected at run start**: `/status` should report `recording.failed: true reason: <ffmpeg error>`. Run still starts, no MP4 file in `~/rats_videos/`
- [ ] **Server with `--camera-device=""`**: recording disabled. `/status` omits the `recording` field entirely. `~/rats_videos/` stays empty.
- [ ] **`/script` and `/prime`**: do NOT produce an MP4 file. `/status.recording` is absent.
- [ ] **`POST /update` while a run is active**: returns 409 Conflict (already covered by hwlock, but verify it still does after recorder is wired in)
- [ ] **ffmpeg missing**: stop ffmpeg from running with `sudo chmod -x /usr/bin/ffmpeg`, then `/run`. Should return success (run started) but `/status.recording.failed=true` with reason mentioning ffmpeg. Restore with `chmod +x` after.
- [ ] **Boot-time probe (ffmpeg or encoder missing)**: with ffmpeg uninstalled (`sudo apt remove ffmpeg`) or `chmod -x`'d, restart the server. The journal should show `WARNING: recorder probe failed: ...` and `WARNING: runs will start but no MP4 will be written until this is fixed`. `GET /status` while idle should now include `recording: { active: false, failed: true, reason: "..." }` even with no run in progress. Reinstall/`chmod +x` and restart — journal should show `Recorder probe ok ...` and idle `/status` should drop the `recording` field again.
- [ ] **Encoder missing (probe path)**: with ffmpeg present but compiled without `h264_v4l2m2m` (rare; simulate by passing `--camera-device=/dev/video0` on a Pi 5 or any host where the encoder isn't built in). Boot probe should surface `ffmpeg encoder "h264_v4l2m2m" not available` in `/status.recording.reason` while idle.
- [ ] **Server restart with active recording**: kick off a `/run`, then `sudo systemctl restart rats-box-server`. The MP4 is partial. With fragmented MP4 it should still be playable up to the cut. (Phase 3 will add a finalize-on-startup pass; for now just confirm the partial file isn't catastrophic.)

### Numbers to capture for the storage budget

- [ ] After ~1 minute of recording, note the file size; calculate Mbps (`size_bytes * 8 / 60 / 1_000_000`). Should be ~4 Mbps. If wildly higher, consider tuning `BitrateBps` in `recorder/ffmpeg.go` defaults.
- [ ] Note CPU load on the Pi during recording (`htop`). HW encode should be cheap; if a core is pegged at 100% that suggests SW encode fallback.

---

## Phase 3 — Hashing, sidecar, eviction

Status: code merged (this commit).

### Setup

- [ ] Same Pi setup as Phase 2 (`make rpi`, Arducam plugged in)
- [ ] `~/rats_videos/` empty for the first round so indexes start from scratch
- [ ] Server log should print on boot: `Videos manager started: dir=/home/pi/rats_videos cap=10737418240 bytes`

### Happy path

- [ ] Trigger one `/run` and let it end naturally
- [ ] Within ~5 s of the run completing, three files exist in `~/rats_videos/`:
      `<name>.mp4`, `<name>.mp4.sidecar.json`, `index.json`
- [ ] `cat ~/rats_videos/<name>.mp4.sidecar.json` shows JSON with `hash`, `size_bytes`, `index`, `box_name`, `mouse_id`, `started_at`, `command`
- [ ] `sha256sum ~/rats_videos/<name>.mp4` matches the `hash` field in the sidecar
- [ ] `index.json` is a JSON array containing the same entry
- [ ] Trigger a second `/run`. After it ends, `index.json` has 2 entries, sorted by `index` ascending

### Eviction

- [ ] To trigger eviction without recording for hours, restart the
      server with a small cap, e.g.
      `rats_server --video-cap-bytes 50M ...` and queue a handful of
      quick runs. The flag accepts plain bytes or K/M/G/Ki/Mi/Gi/MB/GB
      suffixes (binary; 10G == 10 GiB == 10737418240). Default is
      10 GiB.
- [ ] Confirm: lowest-indexed `<name>.mp4` and its `.sidecar.json` get deleted as new runs land. The highest-index file is **never** evicted, even if it alone exceeds the cap.
- [ ] `index.json` is rewritten after every eviction so the file mirrors disk
- [ ] Confirm the boot log line: `Videos manager started: dir=... cap=<bytes>` matches what you passed

### Boot rescan / crash recovery

- [ ] Kick off a `/run`. While ffmpeg is recording, kill the server: `sudo systemctl kill -s KILL rats-box-server` (note: `kill` not `stop` — we want a hard kill so finalize never runs)
- [ ] Inspect: there is now a `<name>.mp4` in `~/rats_videos/` with no `.sidecar.json`
- [ ] Restart with `sudo systemctl start rats-box-server`
- [ ] Within ~5 s the orphan should get a sidecar and appear in `index.json`. The hash in the sidecar matches `sha256sum` of the file.
- [ ] Box/mouse metadata in the rescued sidecar is best-effort parsed from the filename; `command` will be empty (acceptable; we never persisted it)
- [ ] `index.json` survives a hand-edit corruption: delete `index.json` while the server is stopped, restart, and `index.json` should be regenerated from sidecars on the rebuild path (note: the rebuild path is in `New`, so it runs at startup before Start)

### Edge cases

- [ ] `--camera-device=""` (recording disabled): the `videos` manager is not started; `~/rats_videos/` stays empty; `/status` omits the recording field; no notification path active. Confirm via server log: `Recording disabled (...)`.
- [ ] `/script` and `/prime` runs do **not** produce sidecars or index entries (because the runner doesn't notify the videos manager for those endpoints)
- [ ] If recording fails to start (ffmpeg missing, camera unplugged): no MP4 is created; no sidecar; no index entry. The run still completes — confirm by checking `index.json` count doesn't increase
- [ ] Hard-kill the server *between* finalize and index write: highly unlikely to reproduce manually, but worth checking that on next boot, the sidecar exists, the index has the entry, no duplicates

### File-system invariants to spot-check

- [ ] No `*.tmp.*` files lingering in `~/rats_videos/` (atomic-write should always rename or remove)
- [ ] No sidecar without a matching MP4 (rebuild drops these)
- [ ] No two index entries with the same `hash`

---

## Phase 4 — HTTP `/videos` endpoints

Status: code merged (this commit).

### Setup

- [ ] Phase 3 verification has produced at least one finalized video on the Pi
- [ ] `curl` and `jq` available on the Pi or the laptop talking to it

### Happy path — list

- [ ] `curl -s http://<box>:8000/videos | jq` returns a JSON array. Each entry has `hash`, `filename`, `size_bytes`, `index`, `box_name`, `mouse_id`, `started_at`, `command`.
- [ ] Entries are sorted by `index` ascending
- [ ] On a box with recording disabled, the same call returns `[]`

### Happy path — download

- [ ] Pick a hash from the list, call `curl -sI http://<box>:8000/videos/<hash>`. Should return `200 OK` with:
      - `ETag: "<the hash>"`
      - `Content-Type: video/mp4`
      - `Content-Length: <size_bytes>`
      - `Accept-Ranges: bytes`
- [ ] `curl -s http://<box>:8000/videos/<hash> -o /tmp/dl.mp4` then `sha256sum /tmp/dl.mp4` should match the hash from `/videos`
- [ ] Open the downloaded file in VLC; plays end-to-end

### Range / resume

- [ ] `curl -s -H "Range: bytes=0-1023" -o /tmp/dl.head http://<box>:8000/videos/<hash> -i` returns `206 Partial Content` with `Content-Range: bytes 0-1023/<total>`
- [ ] `curl -s -C - -o /tmp/dl.partial http://<box>:8000/videos/<hash>` (curl resume); start it, kill it mid-stream, run again — should resume from where it left off, final SHA-256 still matches
- [ ] After download, `curl -s -H 'If-None-Match: "<hash>"' -i http://<box>:8000/videos/<hash>` returns `304 Not Modified` (lets the GUI cheaply check "still the same bytes" before pulling)

### Error paths

- [ ] `curl -s -i http://<box>:8000/videos/notarealhash` → 404 with JSON body `{"detail":"unknown video hash"}`
- [ ] Reproduce eviction-during-download:
      1. Get the hash of the OLDEST video from `/videos`
      2. Trigger enough new runs that eviction would catch it (with the production 10 GiB cap this is hard; easier to relaunch with `--video-cap-bytes 50M` for a quick exercise, or `rm` the file by hand for the test)
      3. `curl /videos/<oldhash>` should return 404 with detail "video file unavailable: ..."

### CORS / cross-host

- [ ] Confirm the Range download works from the GUI's machine, not just from the Pi itself. (No CORS headers are emitted; this is fine because the GUI is a native app, not a browser.)

### Performance smoke

- [ ] Download a real ~5-minute video (≈100 MB at 4 Mbps) and time it. On gigabit Ethernet, expect ~1 s. On 2.4 GHz WiFi, expect 5–15 s. If it's much slower, suspect the SD card read path.

---

## Phase 5a — GUI settings + local video cache (foundation)

Status: code merged (this commit). No UI yet — these are the persistence
layers Phase 5b/5c build on. Verification is mostly automated by unit
tests; manual checks below confirm file paths land where expected.

### Setup

- [ ] Run the GUI once on the dev machine: `cd gui_client_go && make run` (or whatever the user-side run command is)
- [ ] Find your user cache dir:
      - Linux: `$XDG_CACHE_HOME/rats_client/` or `~/.cache/rats_client/`
      - macOS: `~/Library/Caches/rats_client/`
      - Windows: `%LocalAppData%\rats_client\`
- [ ] You can override with `RATS_CACHE_DIR=/some/path` if you want a clean test environment

### Settings file

- [ ] No `settings.json` exists yet on a fresh install — `Get()` returns the zero value, no error
- [ ] Once Phase 5c lands and the user picks a video save folder, `cat ~/.cache/rats_client/settings.json` shows `{ "video_save_dir": "/path/the/user/picked" }`
- [ ] Edit the file by hand to a different path, restart the GUI: the new path should be loaded
- [ ] Corrupt the file (e.g. truncate to half a brace), restart the GUI: it should NOT crash; current behavior is to fail Load. (We may want to surface a banner; revisit in 5c.)

### Video cache file + sidecars

- [ ] No `video_cache.json` exists yet on a fresh install
- [ ] Once Phase 5b lands and a download completes, `<save_dir>/<name>.mp4.sha256` should exist with the SHA-256 hex on one line, AND `~/.cache/rats_client/video_cache.json` should be a JSON object mapping hash → filename
- [ ] Manually delete `video_cache.json` while the GUI is running — next Rescan call (or restart) regenerates it from sidecars
- [ ] Manually move a downloaded `.mp4` and its `.sha256` into a different folder, change the GUI's save folder to that new folder via Settings, and confirm the cache picks up the existing files (no re-download)
- [ ] Manually delete an `.mp4` but leave its `.sha256` behind: Rescan should drop the orphan sidecar, the cache should not claim to have that hash

---

## Phase 5b — GUI download manager

Status: code merged (this commit). Still no UI; all checks here are
either through unit tests (already green) or by driving RefreshBox
from a test harness. Will become user-visible once Phase 5c lands.

### Smoke (manual via a small Go test program)

If you want to drive it manually before Phase 5c, write a 10-line main
that constructs `apiclient`, `videocache`, `videodownloader.New`, and
calls `mgr.RefreshBox(ctx, baseURL)` against a real Pi. Then check:

- [ ] First call: a `<save_dir>/<name>.mp4.part` appears, grows, then is
      renamed to `<name>.mp4` and a `<name>.mp4.sha256` is written
- [ ] Second call against the same box: no new download (cache.Has
      returns true). On a Pi with multiple recordings, only new ones
      get fetched.
- [ ] Kill the program mid-download, restart and call RefreshBox
      again: the `.part` file is reused via Range, the final `.mp4`
      hash matches the server's claim.
- [ ] Two boxes refreshed in parallel: both downloads run
      concurrently (look at htop — two TCP streams).
- [ ] `mgr.ActiveCount(baseURL)` reports `(0, N)` after all downloads
      finish for box.

### Failure modes

- [ ] Server returns wrong bytes (e.g. you swap the file on disk
      between sidecar write and download): Status flips to Failed
      with reason `hash mismatch (got X want Y)`, the `.part` is
      removed, the next RefreshBox retries from scratch.
- [ ] Network drop mid-download: Status goes Failed with reason
      `stream: ...`. The `.part` is preserved; next RefreshBox
      resumes via Range.
- [ ] Save folder unset: `RefreshBox` returns `ErrNoSaveDir` without
      hitting the network.

---

## Phase 5c — UI integration (Settings dialog, badges, Videos tab)

Status: code merged (this commit). End-to-end verification needs the
GUI binary actually running, against a Pi with Phase 1–4 deployed.

### Setup

- [ ] Pi has Phase 1–4 deployed; at least one finalized video on disk
- [ ] Build GUI for the host you're testing on:
      `cd gui_client_go && make` (use `fyne-cross` for cross-compile —
      do not use `go build` for the GUI per CLAUDE.md)
- [ ] Launch and confirm the dashboard renders

### First-launch banner

- [ ] On a fresh install (or after `rm ~/.cache/rats_client/settings.json`),
      the dashboard shows: **"Pick a video save folder in Settings to
      enable downloads."** above the toolbar
- [ ] Click **Settings**, leave the folder blank, hit **Save**: banner
      stays
- [ ] Click **Settings**, browse to a folder, hit **Save**: banner
      disappears
- [ ] Restart the GUI: banner stays gone (settings persisted)

### Dashboard badges

- [ ] Trigger a `/run` on the box. The row reads e.g.
      `●  boxA          running REC` while the camera is rolling.
- [ ] Stop the run; the row drops back to `●  boxA          idle`.
      Within ~5–30 s, the auto-refresh kicks in and you see
      `●  boxA          idle  saving 1/1` while the GUI downloads.
      It then drops back to `idle` (the saving badge disappears once
      the queue is empty).
- [ ] Trigger a `/run` and unplug the camera mid-recording. Row should
      switch to `●  boxA          running REC!` (failure indicator)
      while the run continues.

### Detail pane — Status

- [ ] Select a box. The Status tab now has a **Recording:** line that
      shows `(not attempted)` for runs without a camera, `active` /
      `idle` while/after a normal recording, or `FAILED — <reason>`
      when ffmpeg couldn't keep up.

### Detail pane — Videos tab

- [ ] Switch to the **Videos** tab. It shows a list of every video the
      GUI has heard about for this box, with one row per entry:
      - `✓  <name>.mp4   on disk` for downloaded
      - `⇣  <name>.mp4   42% (4.2MB/10.0MB)` while downloading
      - `…  <name>.mp4   pending` for queued
      - `✗  <name>.mp4   failed: <reason>` for failed
- [ ] **Refresh** button at the top fires a fresh `GET /videos` and
      kicks off any new downloads
- [ ] Select a different box: the Videos tab repopulates from that
      box's state
- [ ] Confirm files actually appear in the configured save folder:
      `ls $videoSaveDir/` shows `<name>.mp4` plus `<name>.mp4.sha256`
- [ ] `sha256sum $videoSaveDir/<name>.mp4` matches the hex in the
      sidecar AND the `hash` field in `curl /videos | jq`

### Save folder switching

- [ ] In Settings, change the save folder to a different path that
      already contains some `<name>.mp4` + `<name>.mp4.sha256` files
      (copy a few over from the prior folder). Click Save.
- [ ] The Videos tab should not re-download those — they should
      immediately show `✓ on disk` after the next Refresh
- [ ] In Settings, switch to an EMPTY folder. The Videos tab should
      treat the videos as missing and re-download them on the next
      Refresh (the banner should NOT reappear; folder is set, just
      the files aren't there yet)

### Auto-refresh on run completion

- [ ] Watch the GUI without clicking anything. Trigger a `/run` from
      the Run tab. Let it finish on its own (e.g. `--num-trials 3`).
- [ ] Within ~30 s of the run finishing, the Videos tab should show
      the new entry transitioning Pending → Downloading → Done
      without you having to hit Refresh.

### Resume across GUI restarts

- [ ] Trigger a download for a real-sized video (≥ 50 MB). Mid-
      download, kill the GUI (`Ctrl-C` in the terminal).
- [ ] In `$videoSaveDir`, confirm a `<name>.mp4.part` exists.
- [ ] Restart the GUI. On the next auto-refresh or manual Refresh,
      the download should pick up from where it left off (look at
      the Videos tab — it should jump to a non-zero progress
      immediately, not start at 0%).

### Failure UX

- [ ] Stop the box server mid-download. Status flips to Failed with
      a `stream:` reason. Restart the server, hit Refresh on the
      Videos tab. The download should resume from the partial.
- [ ] Manually corrupt a `<name>.mp4` on the box (`echo bad >> ...`)
      between the sidecar write and your download attempt. The GUI's
      hash verification should fail with `hash mismatch (got X want
      Y)` and the `.part` should be removed.

---
