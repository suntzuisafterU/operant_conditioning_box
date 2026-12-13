
# Overview

## Problem Solving Strategies
If you are really struggling, try looking up the documentation.


# Directory Structure



# Working with the real hardware
When the hardware is running and available (you will be told this do not ask) you will be able to run the cli client
to communicate with it.
There are two endpoints you can use to run code on the hardware easily:
/update  will update the software on the rpi by pulling the repo and if necessary restarting the server.
/script  can be used to run any python script in the src directory. You can then check the output with /status endpoint.

The box server (`rats-box-server` systemd unit, `~/rats_data/`, `~/rats_videos/`, `/dev/video0`,
`journalctl -u rats-box-server`, ffmpeg, hostnamectl, etc.) only exists on a remote Raspberry Pi.
You are running on the developer's laptop, NOT on the Pi. You have no SSH access, no ability to
inspect running processes, no ability to read `journalctl`, no ability to `ls ~/rats_videos/`,
no ability to run `hostname` against the live box. When the user reports symptoms from the Pi,
ask them to run the diagnostic commands and paste output — do not attempt to run them yourself
or pretend you can. The /update and /script endpoints (above) are the only channel to the Pi,
and they are user-driven via the cli client, not directly callable by you.




# GUI Client Cross-Compilation
Use `fyne-cross` (via `make fyne-cross-windows`) when cross-compiling the GUI client (`gui_client_go`) for Windows.
Never use `make build-windows` or direct `GOOS=windows` go build commands for the GUI — Fyne requires CGO and the fyne-cross Docker toolchain produces correct results.
macOS GUI builds must be done natively on a Mac (`make build-macos`). fyne-cross macOS was tried and failed — binaries could not be signed or launched.



# Build and related commands
Always use the project Makefile targets for builds and related verification when a Makefile exists for that component.
Do not use ad hoc `go build`, `go test`, or similar direct build commands as the default path when the Makefile already defines the supported workflow.
If build artifacts are expected to live in a `build/` directory, use the Makefile so outputs land in the intended location.
Exception: do not replace specialized deployment, provisioning, cross-compilation, or install flows with generic Makefile targets just because a Makefile exists.
If a script is clearly building or installing in a specific way for a target environment, preserve that workflow unless the user explicitly asks to redesign it.
When changing service paths or install locations, verify the full deployment chain first: build script, install step, systemd unit, runtime permissions, and update behavior must stay consistent.



# Testing Commands and expectations
Prefer Makefile test targets when they exist.



# Guard Rails
NEVER remove comments unless you are making relevant changes to exactly that part of the code at the same time.
Comments are added by humans to indicate things that are not obvious to them from the code.

NEVER run `git commit` (or `git add`+commit, or `git push`) on this project. The human does all git commits and pushes themselves. This applies even if a previous instruction in the same session said "commit X" — that authorization is single-use and does NOT carry forward to subsequent patches. Stage nothing unless explicitly asked. When you finish a patch, just stop and let the human review and commit. If you think a commit would be helpful, suggest a commit message in chat and wait.



# Task Implementation Status
Only the `five_choice` task is implemented. The `pd` and `tunl` subcommands in `src/main_box_control.py` are placeholders — the tasks themselves do not exist yet. Do not flag missing wiring (logging, naming, runner integration, etc.) for `pd` or `tunl` as a gap; treat them as not-yet-real until the underlying tasks are built.
