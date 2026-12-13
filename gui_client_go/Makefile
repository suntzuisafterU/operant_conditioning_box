# Makefile for RATS GUI Client (Go + Fyne)
#
# Compilation strategy
# ─────────────────────────────────────────────────────────────────────────────
# Fyne requires CGO, so pure Go cross-compilation doesn't work. The strategy
# is: native builds for the host platform, fyne-cross (Docker) for Windows.
#
# macOS: build natively on a Mac (see build-darwin-* targets). Cross-compiling
# macOS GUI builds via fyne-cross was attempted but the resulting binaries
# could not be code-signed and would not launch. Build on a real Mac instead.
#
# Typical flow on Linux (primary dev platform):
#   make build-amd64          # native Linux binary, fast iteration
#   make fyne-cross-windows   # cross-compile for Windows via Docker + mingw-w64
#
# On macOS:
#   make build-macos          # native macOS binary (both arches)
#   make fyne-cross-windows   # cross-compile for Windows via Docker
#
# On Windows:
#   make build                # native Windows binary
#
# fyne-cross prerequisites:
#   go install github.com/fyne-io/fyne-cross@latest
#   Docker must be running

BINARY_NAME := rats_gui_client
BUILD_DIR := build

GOCMD := go
GOBUILD := $(GOCMD) build
GOTEST := $(GOCMD) test
GOMOD := $(GOCMD) mod
GOVET := $(GOCMD) vet

LDFLAGS := -ldflags "-s -w"

OS := $(shell uname -s | tr '[:upper:]' '[:lower:]')
ARCH := $(shell uname -m)

.PHONY: all build build-amd64 build-darwin-amd64 build-darwin-arm64 build-macos build-windows fyne-cross-windows test vet clean run tidy

all: vet test build fyne-cross-windows

# Native build for the current host.
build:
	mkdir -p $(BUILD_DIR)
	$(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) .

# Linux x86_64 native build (same host).
build-amd64:
	mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 CGO_ENABLED=1 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-amd64 .

# macOS Intel (must be run on macOS with Xcode tools).
build-darwin-amd64:
	@command -v clang >/dev/null 2>&1 || { \
		echo ""; \
		echo "ERROR: clang not found. This target must run on macOS."; \
		echo "  Install Xcode command-line tools:  xcode-select --install"; \
		echo ""; \
		exit 1; \
	}
	mkdir -p $(BUILD_DIR)
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=1 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-amd64 .

# macOS Apple Silicon (must be run on macOS).
build-darwin-arm64:
	@command -v clang >/dev/null 2>&1 || { \
		echo ""; \
		echo "ERROR: clang not found. This target must run on macOS."; \
		echo "  Install Xcode command-line tools:  xcode-select --install"; \
		echo ""; \
		exit 1; \
	}
	mkdir -p $(BUILD_DIR)
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-arm64 .

# Both macOS arches; default symlink points at Apple Silicon.
build-macos: build-darwin-amd64 build-darwin-arm64
	ln -sf $(BINARY_NAME)-darwin-arm64 $(BUILD_DIR)/$(BINARY_NAME)-macos

# Windows x86_64 via mingw-w64 cross-compiler.
# Requires: apt install gcc-mingw-w64-x86-64
build-windows:
	@command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1 || { \
		echo ""; \
		echo "ERROR: mingw-w64 cross-compiler not found."; \
		echo "  Install it with:  sudo apt install gcc-mingw-w64-x86-64  (provides x86_64-w64-mingw32-gcc)"; \
		echo "  Or use Docker:    make fyne-cross-windows"; \
		echo ""; \
		exit 1; \
	}
	mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc \
		$(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME).exe .

# Windows via fyne-cross (Docker-based, no local toolchain needed).
fyne-cross-windows:
	@command -v fyne-cross >/dev/null 2>&1 || { \
		echo ""; \
		echo "ERROR: fyne-cross not found."; \
		echo "  Install it with:  go install github.com/fyne-io/fyne-cross@latest"; \
		echo "  Docker must also be running."; \
		echo ""; \
		exit 1; \
	}
	fyne-cross windows -arch amd64 -app-id local.rats.gui -name $(BINARY_NAME)

test:
	$(GOTEST) -v ./...

vet:
	$(GOVET) ./...

clean:
	rm -rf $(BUILD_DIR)

run: build
	./$(BUILD_DIR)/$(BINARY_NAME)

tidy:
	$(GOMOD) tidy
