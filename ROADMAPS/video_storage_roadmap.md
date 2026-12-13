# Plan for video storage

## Overview

Each RATS box gets an Arducam B0506 USB camera. The Go server records one
H.264 video per behavioral run, stores it on the SD card with FIFO eviction
to keep ~10 GB free, and exposes endpoints so the GUI can list videos by
SHA-256 and download what hasn't been pulled yet. The GUI persists a global
"video save folder", auto-downloads new videos, and shows recording / saving
status next to each box on the dashboard.

The work is split into five phases. Phase 1 is a stand-alone naming refactor
that must land and be verified end-to-end before any video work begins.

## Hardware reference

- Camera: Arducam B0506 (OV2710, USB 2.0 UVC, MJPEG only at 1080p30, 5 V @ ~300 mA)
- Pi: 3B+ or 4 (both have HW H.264 via `h264_v4l2m2m`). Pi 5 is **not** in scope —
  it has no HW encoder and SW H.264 at 1080p30 won't keep up.
- No audio.

## Filename / metadata convention (shared by Phase 1 and Phase 2)

Every run produces a single canonical name string:

```
<5-digit-idx>_<YYYYMMDD_HHMMSS>_<box-name>_<mouse-id>
```

- `idx`: zero-padded 5-digit monotonic counter, derived at run start as
  `max(existing) + 1` over both `~/rats_data/` and `~/rats_videos/`. Eviction
  removes lowest-indexed videos first (see Phase 3), so the max in the videos
  dir is always preserved as long as any video exists; the run-dir tree is
  never evicted, so the counter is durable across full eviction events too.
  First-ever run is `00001`. After 99,999 we widen the format — out of scope.
- `box-name`: human-readable name from `/etc/rats_box_config.json`. Falls back
  to MAC with colons stripped if name is unset.
- `mouse-id`: parsed by the Go runner from the raw `/run` command string by
  scanning shell-split tokens for `--mouse-id <value>` (or `--mouse-id=<value>`).
  Defaults to `unknown` if absent.
- All three string fields are sanitized: any character outside
  `[A-Za-z0-9_.-]` is replaced with `_`.

This same name is used for:

- Run directory: `~/rats_data/<name>/`
- Log file: `~/rats_data/<name>/<name>.log` (replaces today's `session.log`)
- Video file: `~/rats_videos/<name>.mp4` (Phase 2+)
- Hash sidecar: `~/rats_videos/<name>.mp4.sha256` (Phase 3+)

## Phase 1 — Run-dir and log naming refactor (prerequisite, ship and verify alone)

Goal: change everything that today writes `~/rats_data/<timestamp>_<box>/session.log`
to use the new convention above. No video machinery in this phase.

Touch points:

- `box_server_go/internal/runner/runner.go`
  - Replace `runDirName := fmt.Sprintf("%s_%s", timestamp, label)` with a new
    builder that takes `(timestamp, boxName, mouseID, index)` and returns the
    canonical name.
  - Add an index-resolver that scans `~/rats_data/` (and later `~/rats_videos/`)
    once per `Start`/`StartScript` and returns `max+1`. Cached only for the
    lifetime of one Start call — re-read each run.
  - Add a mouse-id extractor over the shell-split command tokens.
  - Add a sanitizer (`[^A-Za-z0-9_.-] -> _`).
  - Change log filename from `session.log` to `<name>.log` and update
    `RATS_LOG_PATH` accordingly.
- `box_server_go/internal/runner/runner_test.go` and `mock_runner.go`
  - Update fixtures and assertions to use the new naming.
- `box_server_go/internal/handlers/handlers.go`
  - No code change; `RunResponse.RunDir` / `LogPath` already pass through.
  - Verify response shape stays the same so the GUI keeps working.
- GUI side (`gui_client_go/internal/...`)
  - No structural change. Verify dashboard, detail pane log tail, history
    entries, and `recordHistory` all still work with longer paths.
- `src/main_box_control.py`
  - The script today builds its own log filename from `config.ini`'s
    `log_file_path` and a timestamp. With `RATS_LOG_PATH` now pointing at the
    new canonical name, prefer that env var when set instead of re-deriving
    the name. (Avoids two different log files per run.)

Done definition for Phase 1:

- New run names appear under `~/rats_data/` on a real box.
- The log file inside is named `<run-name>.log`.
- GUI dashboard shows the run, the log tail streams, history records the run,
  and stop/restart cycle works.
- All Go tests pass.

## Phase 2 — Recording (Go server owns the camera)

Lifecycle: 1:1 with `/run` only. `/script` and `/prime` do **not** record.

On `POST /run`:

1. Acquire hwlock (existing behavior; the camera now lives under this lock).
2. Resolve the canonical run name (Phase 1 logic).
3. Create the run dir.
4. Start ffmpeg as a child process **before** the Python subprocess. Wait for
   ffmpeg to report the first encoded frame on stderr (or 1.5 s timeout)
   before continuing. This guarantees frame 0 captures the experiment start.
5. Spawn the Python subprocess as today.
6. Return `RunResponse` to the client.

On subprocess exit (natural or via `DELETE /run`):

1. Send `SIGINT` to ffmpeg so it writes the MP4 trailer cleanly.
2. Wait up to 10 s for ffmpeg to exit; `SIGKILL` if it doesn't.
3. Release the hwlock immediately so the next run can start.
4. Hand the finalized MP4 off to the finalize/hash worker (Phase 3) in the
   background. The worker is single-threaded so files don't fight for I/O.

ffmpeg invocation (one process, no shell):

```
ffmpeg -hide_banner -loglevel warning -nostats \
  -f v4l2 -input_format mjpeg -video_size 1920x1080 -framerate 30 \
  -i /dev/video0 \
  -c:v h264_v4l2m2m -b:v 4M -pix_fmt yuv420p \
  -movflags +frag_keyframe+empty_moov+default_base_moof \
  -f mp4 ~/rats_videos/<name>.mp4
```

Notes:

- Fragmented MP4 means a hard kill mid-stream still leaves a playable file.
- Camera device path is configurable via a new `--camera-device` flag,
  default `/dev/video0`. Empty string disables recording (dev/test).
- If the camera is missing or ffmpeg fails to produce a first frame within
  the 1.5 s window, the run continues without recording. The server stamps
  `recording_failed: true` (with reason) on `GET /status` for the duration
  of that run, and the GUI surfaces it (Phase 5).

Concurrency note: video finalization runs without the hwlock, so a new run
can start while the previous video is still being hashed. The finalize
worker is serialized internally — at most one hash job at a time.

`POST /update` is already gated by the same hwlock as `/run`, so updates
are automatically blocked while a run is recording. No new code needed.

## Phase 3 — Storage layout, hashing, eviction

Layout under `~/rats_videos/`:

- `<name>.mp4` — the recorded file.
- `<name>.mp4.sha256` — sidecar with the hex digest, written **only** after
  the hash completes successfully. The sidecar's existence is the
  authoritative "this video is finalized and listable" signal.
- `index.json` — server-maintained index for fast `GET /videos` responses.
  Rebuilt from sidecars on server boot, so a corrupt index never bricks
  the system.

Finalize worker (one goroutine, started at server boot, fed by a channel):

1. Receive a path to a freshly closed `.mp4`.
2. SHA-256 the file streamed from disk.
3. Atomically write `<name>.mp4.sha256` (write to `.tmp`, rename).
4. Update `index.json` (load, append, atomic rename).
5. Run eviction (below).

Eviction policy:

- Trigger: after every successful finalize, and once at server boot.
- Target: keep total size of `~/rats_videos/*.mp4` ≤ 10 GB. (Sidecars and
  index are negligible; not counted.)
- Order: ascending index. Delete `.mp4` and its `.sha256` together.
- We delete even if the GUI hasn't downloaded the file. This is by design —
  short runs, FIFO retention, user pulls when they care.
- Eviction never removes the highest-indexed video, so the index counter
  is always recoverable from `~/rats_videos/` alone (or from `~/rats_data/`
  as a backup).

If finalization fails (hash error, disk full mid-write), leave the `.mp4` in
place but **do not** create the sidecar. The next server boot will rescan,
attempt finalize again. Files without a sidecar are never listed and never
served. They count toward eviction's 10 GB budget so a stuck file can't
fill the disk indefinitely.

## Phase 4 — HTTP API (Go server)

New endpoints, all unauthenticated (LAN only, matching existing endpoints):

- `GET /videos` — JSON array, ordered by index ascending. Each entry:
  ```json
  {
    "hash":        "sha256-hex",
    "filename":    "00042_20260503_120000_boxA_M042.mp4",
    "size_bytes":  1234567,
    "index":       42,
    "started_at":  "2026-05-03T12:00:00Z",
    "box_name":    "boxA",
    "mouse_id":    "M042",
    "command":     "five_choice --script-type level1_training --mouse-id M042 ..."
  }
  ```
  Source: `index.json`. `started_at` comes from the timestamp embedded in
  the filename. `command` is the verbatim string from `/run` (recorded in
  the index at finalize time).
- `GET /videos/{hash}` — streams the file body. Implemented via
  `http.ServeContent`, which gives `Range: bytes=N-` resume support, ETag
  (= the hash), and `If-Match`/`If-None-Match` for free. Returns 404 if
  the hash is unknown or the file has been evicted.

No `DELETE /videos/{hash}`. Eviction is the box's decision.

`GET /status` gains a `recording` block while a run is active:
```json
{ "recording": { "active": true, "failed": false, "reason": "" } }
```
Absent when no run is active.

## Phase 5 — GUI

New global setting: **Video save folder.** Stored in
`<RATS_CACHE_DIR>/settings.json`. Configured via a new "Settings" dialog
(menu item or button on the dashboard). On first launch with no folder set,
the dashboard shows a banner: *"Pick a video save folder to enable downloads."*

Local layout under the user-chosen folder:

- One file per video: `<name>.mp4`.
- Sidecar: `<name>.mp4.sha256` written once download finishes and the hash
  matches the server's claim.
- Cache index: `<RATS_CACHE_DIR>/video_cache.json` — fast lookup for "do I
  already have this hash?" Rebuilt from sidecars on GUI startup if missing
  or stale.

Download manager (background goroutine):

- Triggers a `GET /videos` poll on each box on:
  (a) status transition `running → idle` (poller already detects this), and
  (b) manual "Refresh videos" button on the detail pane.
- For each entry whose hash is not in the local cache, queue a download.
- Download writes to `<name>.mp4.part`, verifies SHA-256 against the
  expected hash, atomically renames to `<name>.mp4`, writes the sidecar,
  updates the cache index. If the download is interrupted, the next attempt
  uses an HTTP `Range` request starting at the partial file's size.
- Per-box concurrency: at most one download in flight per box; multiple
  boxes can download in parallel.

Dashboard / detail UX:

- Each box row gets two badges: a red dot when **recording** (from
  `/status.recording.active`) and a small spinner with `N/M` when the GUI
  is **saving** videos for that box. Both show even when the box is not
  currently selected.
- Detail pane gets a "Videos" tab listing entries from `/videos` with
  per-row state: `On disk`, `Downloading 42%`, `Pending`, `Failed (retry)`.
  A manual "Refresh" button forces re-poll.

Failure mode: if the user moves or deletes files outside the GUI, the
startup rescan re-derives the cache from sidecars. A video that lost its
sidecar is treated as not-yet-downloaded and will be re-fetched.

## Decisions locked in (don't relitigate without good reason)

- Pi 3B+/Pi 4 only. Pi 5 punted.
- Recording tied 1:1 to `/run`. Not `/script`, not `/prime`.
- One MP4 per run, fragmented. No chunking.
- H.264 via `h264_v4l2m2m`, 4 Mbps target, 1080p30.
- 10 GB cap on `~/rats_videos/`, FIFO by index, deletes undownloaded files.
- SHA-256 over finalized file bytes. Sidecar + central index file.
- Auth: none. LAN only.
- Range support: yes, via `http.ServeContent`.
- Index source-of-truth: filenames in `~/rats_videos/` and `~/rats_data/`.
  No separate counter file.
- Filename: `<idx>_<ts>_<box>_<mouseid>`. Logs and videos share it.
- One GUI instance assumed. No multi-client reconciliation.
- Recording failure is best-effort; the run continues. Surfaced via
  `/status.recording.failed`.
- Hwlock covers the camera (because recording is gated on `/run`).
- `/update` blocked during recording (already covered by hwlock).

## Risks and non-functional notes

- **SD card wear.** 4 Mbps during runs only is gentle. A consumer 64 GB card
  should survive >1 year. If usage shifts to long or always-on recording,
  switch to an industrial A2 card or USB SSD before the SD wears out.
- **Pi 3B+ USB 2.0 sharing.** The Arducam, the Ethernet (3B+ uses USB
  internally for Ethernet), and any other USB device share the same
  bus. MJPEG at 1080p30 needs ~100 Mbps; that's fine on USB 2.0 but be
  alert to weird stalls if extra USB devices are added later.
- **First-frame latency.** ffmpeg + V4L2 takes ~300–800 ms to produce
  frame 1. We wait up to 1.5 s. Runs that need sub-second start latency
  would need a different design.
- **Camera 5 V power.** B0506 draws 300 mA. Pi USB ports are limited; if
  the box has many USB devices, plan for a powered hub.
- **No clock requirement.** Filenames sort by index, not timestamp, so NTP
  drift on boot is not load-bearing. The timestamp inside the name is
  best-effort metadata, not used for ordering.
