# RATS Go CLI (Scaffold)

## Commands

- `scan`
- `name <ip> <name>`
- `list`
- `status [box_name|ip]`
- `run <box_name|ip> <command>`
- `stop <box_name|ip>`
- `check-names`

## Build

```bash
make
```

## Run

```bash
./rats_client_go scan
./rats_client_go name 192.168.0.10 box1
./rats_client_go run box1 "five_choice --mouse-id M123 --num-trials 30"
./rats_client_go status box1
./rats_client_go stop box1
```

## Environment

- `RATS_PORT` (default: `8000`)
- `RATS_NETWORK` (default: `192.168.0`)
- `RATS_CACHE_DIR` (default: `${XDG_CACHE_HOME:-$HOME/.cache}/rats_client` or platform cache dir via `os.UserCacheDir()`)

## Notes

- Uses only Go stdlib (no external dependencies).
