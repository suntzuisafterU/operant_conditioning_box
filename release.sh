#!/usr/bin/env bash
# release.sh – build all clients and publish a GitHub Release.
#
# Usage:
#   ./release.sh v1.2.3   # non-interactive
#   ./release.sh          # prompts for version
#
# Builds:
#   CLI – Linux (amd64/arm64/arm), Windows (amd64), macOS (amd64/arm64)
#   GUI – Linux amd64 (native)
#   GUI – Windows amd64 (fyne-cross/Docker)
#
# NOTE: macOS GUI builds must be done natively on a Mac (see gui_client_go/Makefile).
# Cross-compiling via fyne-cross produced binaries that could not be signed or launched.
#
# Prerequisites:
#   git, gh, make, docker, fyne-cross (go install github.com/fyne-io/fyne-cross@latest)

set -euo pipefail

REMOTE="origin"
REPO="suntzuisafterU/operant_conditioning_box"

# ── arg parsing ───────────────────────────────────────────────────────────────
TAG=""
while [[ $# -gt 0 ]]; do
    case "$1" in
        v*)  TAG="$1"; shift ;;
        *)   echo "Unknown arg: $1"; exit 1 ;;
    esac
done

# ── helpers ───────────────────────────────────────────────────────────────────
red()   { printf '\033[31m%s\033[0m\n' "$*"; }
green() { printf '\033[32m%s\033[0m\n' "$*"; }
bold()  { printf '\033[1m%s\033[0m\n'  "$*"; }
step()  { echo ""; bold "── $* ──"; }
die()   { red "error: $*"; exit 1; }

# ── preflight ─────────────────────────────────────────────────────────────────
step "Preflight checks"

command -v git        >/dev/null || die "git not found"
command -v gh         >/dev/null || die "gh not found (install: https://cli.github.com)"
command -v make       >/dev/null || die "make not found"
command -v docker     >/dev/null || die "docker not found (required for fyne-cross)"
command -v fyne-cross >/dev/null || die "fyne-cross not found (go install github.com/fyne-io/fyne-cross@latest)"

gh auth status >/dev/null 2>&1 || die "gh is not authenticated – run: gh auth login"
docker info >/dev/null 2>&1    || die "Docker daemon is not running"

git rev-parse --git-dir >/dev/null 2>&1 || die "not inside a git repo"

if [ -n "$(git status --porcelain)" ]; then
    git status --short
    die "working tree is dirty – commit or stash changes first"
fi

CURRENT_BRANCH=$(git rev-parse --abbrev-ref HEAD)
[ "$CURRENT_BRANCH" = "main" ] || die "not on main (currently on '$CURRENT_BRANCH')"

git fetch "$REMOTE" --quiet
LOCAL=$(git rev-parse HEAD)
REMOTE_SHA=$(git rev-parse "$REMOTE/main")
[ "$LOCAL" = "$REMOTE_SHA" ] || die "local main is not in sync with $REMOTE/main"

REPO_ROOT="$(git rev-parse --show-toplevel)"

green "OK"

# ── version ───────────────────────────────────────────────────────────────────
if [ -z "$TAG" ]; then
    LAST_TAG=$(git tag --sort=-version:refname | grep -E '^v[0-9]' | head -1 || true)
    [ -n "$LAST_TAG" ] && echo "Last release: $LAST_TAG"
    read -rp "Version tag (e.g. v1.0.0): " TAG
fi

[[ "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] \
    || die "tag must be vMAJOR.MINOR.PATCH format (got '$TAG')"

git tag | grep -qx "$TAG" && die "tag '$TAG' already exists"

# ── confirm ───────────────────────────────────────────────────────────────────
echo ""
bold "Commits since last release:"
LAST_TAG=$(git tag --sort=-version:refname | grep -E '^v[0-9]' | head -1 || true)
if [ -n "$LAST_TAG" ]; then
    git log --oneline "$LAST_TAG"..HEAD
else
    git log --oneline -10
fi

echo ""
bold "Will build and release $TAG:"
echo "  CLI  – linux (amd64/arm64/arm), windows amd64, darwin (amd64/arm64)"
echo "  GUI  – linux amd64 (native)"
echo "  GUI  – windows amd64 (fyne-cross)"
echo ""
echo "  NOTE: macOS GUI builds are not included. Build on a Mac and attach manually."
echo ""
read -rp "Continue? [y/N] " CONFIRM
[[ "$CONFIRM" =~ ^[Yy]$ ]] || { echo "Aborted."; exit 0; }

# ── build CLI ─────────────────────────────────────────────────────────────────
step "Building CLI"
cd "$REPO_ROOT/cli_client_go"
make clean
make build-amd64 build-arm64 build-arm build-windows build-macos
green "CLI done"

# ── build GUI – Linux ─────────────────────────────────────────────────────────
step "Building GUI (Linux amd64)"
cd "$REPO_ROOT/gui_client_go"
make clean
make build-amd64
green "GUI Linux done"

# ── build GUI – Windows ───────────────────────────────────────────────────────
step "Building GUI (Windows amd64 via fyne-cross)"
cd "$REPO_ROOT/gui_client_go"
make fyne-cross-windows
green "GUI Windows done"

# ── verify artifacts ──────────────────────────────────────────────────────────
step "Verifying artifacts"
CLI_DIR="$REPO_ROOT/cli_client_go/build"
GUI_DIR="$REPO_ROOT/gui_client_go"

ARTIFACTS=(
    "$CLI_DIR/rats_client_go-amd64"
    "$CLI_DIR/rats_client_go-arm64"
    "$CLI_DIR/rats_client_go-arm"
    "$CLI_DIR/rats_client_go.exe"
    "$CLI_DIR/rats_client_go-darwin-amd64"
    "$CLI_DIR/rats_client_go-darwin-arm64"
    "$GUI_DIR/build/rats_gui_client-amd64"
    "$GUI_DIR/fyne-cross/bin/windows-amd64/rats_gui_client.exe"
)

MISSING=0
for f in "${ARTIFACTS[@]}"; do
    if [ -e "$f" ]; then
        echo "  OK      $f"
    else
        echo "  MISSING $f"
        MISSING=$((MISSING + 1))
    fi
done

[ "$MISSING" -eq 0 ] || die "$MISSING artifact(s) missing – aborting before tag/push"
green "All artifacts present"

# ── tag and push ──────────────────────────────────────────────────────────────
step "Tagging $TAG"
cd "$REPO_ROOT"
git tag -a "$TAG" -m "Release $TAG"
git push "$REMOTE" "$TAG"
green "Tag pushed"

# ── create GitHub release ─────────────────────────────────────────────────────
step "Creating GitHub release $TAG"
gh release create "$TAG" \
    --repo "$REPO" \
    --title "$TAG" \
    --generate-notes \
    "${ARTIFACTS[@]}"

echo ""
green "Release published: https://github.com/$REPO/releases/tag/$TAG"
