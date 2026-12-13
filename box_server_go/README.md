# Why go?
go's philosophy is simple: minimal features, stdlib has everything you need for backend dev (concurrency and http built in), simple to program in, fast compile times for fast development cycles, and a fast running binary like C or C++ without being difficult to write.

go is stable. Very few plans to add features, they only tighten the spec over time.

- stdlib implements http servers, no deps.
- can compile a binary on our development machines (cross compile) and put that directly into the rpi image
- simple language, you  know it already, and AI will write the code anyways.
- The server is meant to be a thin wrapper and even with python would have to call out the the system python to run the hardware. We isolate the concerns anyways and a go server is significantly simpler than a python server, with respect to deps, storage and memory size, and long term management.


# How to install go
Use the script in this dir


# Requirements of server interface

=========== AI DOCS ===============

## box_server_go server behavior and how cli_client uses it

This server is a small HTTP control plane for each RATS box. It exposes identity and run-control endpoints, and `cli_client/rats_client.sh` is a thin wrapper around those endpoints via `curl`.

### Route registration and ownership

- Routes are registered in `box_server_go/cmd/server/main.go` (`buildMux`).
- Request handling logic is in `box_server_go/internal/handlers/handlers.go`.
- Subprocess lifecycle is in `box_server_go/internal/runner/runner.go`.
- Identity persistence and MAC lookup are in `box_server_go/internal/config/config.go`.
- Hardware mutual exclusion is enforced by `box_server_go/internal/hwlock/hwlock.go`.

### Endpoint map and CLI correlation

| Method | Endpoint | Server action | Used by cli_client |
|---|---|---|---|
| GET | `/identity` | Returns `{mac, name}` from NIC + config file | `scan` (`probe_box`) |
| POST | `/identity` | Sets box name and starts async LED flash | `name <ip> <name>` (`set_name`) |
| POST | `/run` | Starts one control subprocess and returns run metadata | `run <box> <command>` (`run_command`) |
| GET | `/status` | Returns running state + log content + metadata | `status [box]` (`check_status`) |
| DELETE | `/run` | Stops current subprocess and returns final log/exit info | `stop <box>` (`stop_run`) |
| GET | `/health` | Liveness check (`{"status":"ok"}`) | not currently used by script |

### CLI command to endpoint flow

- `scan`:
  - Iterates `RATS_NETWORK.1..255`, calls `GET /identity` on each host.
  - Valid response is detected by presence of `.mac`.
  - Stores discovery cache at `~/.cache/rats_client/boxes.json`.
- `name <ip> <name>`:
  - Calls `POST /identity` with `{"name":"..."}`.
  - On success, updates cached `boxes.json`.
  - Server also attempts to flash LEDs for 10s (placeholder implementation currently prints only).
- `run <box|ip> <command>`:
  - Resolves box name to IP from local cache, then calls `POST /run`.
  - Server launches:
    - `python3 <scriptPath> <command tokens...>` when script path exists.
    - raw command execution only when server is in scriptless/test mode.
  - Returns `pid`, `run_dir`, `log_path`.
- `status [box|ip]`:
  - Calls `GET /status`.
  - If running, CLI prints command + start time and diffs `log_content` against local cache `~/.cache/rats_client/log_cache/<ip>.log`.
  - If not running, CLI clears local cached log.
- `stop <box|ip>`:
  - Calls `DELETE /run`.
  - Server sends SIGTERM, waits up to 5s, then SIGKILL if needed.
  - CLI prints exit code and tail of final log.

### Important server semantics that explain CLI behavior

- Single active hardware operation:
  - `POST /run` and `POST /identity` both contend on one non-blocking hardware lock.
  - If busy, server returns `409` with `hardware is busy ...`.
  - This is why starting a run can block naming, and naming can block run start.
- Single active subprocess:
  - Only one run at a time; second `POST /run` returns `409`.
- Status payload:
  - When idle: `{"running": false, "log_content": null}`.
  - When active/recent: includes `run_dir`, `log_path`, `command`, `started_at`, and full `log_content`.
- Stop behavior:
  - `DELETE /run` returns `404` if nothing is running.
- Identity storage:
  - Name is persisted to `/etc/rats_box_config.json` by default; NIC defaults to `eth0`.
- Run output location:
  - Each run creates `~/rats_data/<timestamp>_<boxname-or-unnamed>/session.log` unless `--data-dir` overrides.

### Operational notes for understanding failures

- CLI `list` and `check-names` are local cache operations only; they do not call server endpoints.
- `run` command tokenization in server uses `strings.Fields`, so shell-like quoting inside a JSON command string is not preserved the way a shell would parse it.
- Script path auto-detection tries:
  - `../src/main_box_control.py`
  - `src/main_box_control.py`
  - `/home/pi/RATS/src/main_box_control.py`
  - or explicit `--script-path`.
