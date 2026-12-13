# Makefile for RATS CLI Client (Go)

BINARY_NAME := rats_client_go
BUILD_DIR := build

# Go parameters
GOCMD := go
GOBUILD := $(GOCMD) build
GOTEST := $(GOCMD) test
GOMOD := $(GOCMD) mod

# Build flags
LDFLAGS := -ldflags "-s -w"

# Detect current platform for default build target
OS := $(shell uname -s | tr '[:upper:]' '[:lower:]')
ARCH := $(shell uname -m)

ifeq ($(ARCH),x86_64)
  NATIVE_TARGET := build-amd64
else ifeq ($(ARCH),aarch64)
  NATIVE_TARGET := build-arm64
else ifeq ($(ARCH),armv7l)
  NATIVE_TARGET := build-arm
else
  NATIVE_TARGET := build
endif

.PHONY: all build build-amd64 build-arm64 build-arm build-windows build-darwin-amd64 build-darwin-arm64 build-macos test clean run tidy

all: test build build-windows build-macos

# Build for current platform (generic fallback)
build:
	mkdir -p $(BUILD_DIR)
	$(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) .

# Build for Linux x86_64 (this machine)
build-amd64:
	mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-amd64 .

# Build for Raspberry Pi (64-bit ARM)
build-arm64:
	mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm64 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-arm64 .

# Build for Raspberry Pi (32-bit ARM, for older Pi models)
build-arm:
	mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm GOARM=7 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-arm .

# Build for Windows (64-bit)
build-windows:
	mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME).exe .

# Build for macOS (Intel)
build-darwin-amd64:
	mkdir -p $(BUILD_DIR)
	GOOS=darwin GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-amd64 .

# Build for macOS (Apple Silicon)
build-darwin-arm64:
	mkdir -p $(BUILD_DIR)
	GOOS=darwin GOARCH=arm64 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-darwin-arm64 .

# Build both macOS binaries; symlink -macos to Apple Silicon (default for modern Macs)
build-macos: build-darwin-amd64 build-darwin-arm64
	ln -sf $(BINARY_NAME)-darwin-arm64 $(BUILD_DIR)/$(BINARY_NAME)-macos

# Run tests
test:
	$(GOTEST) -v ./...

# Clean build artifacts
clean:
	rm -rf $(BUILD_DIR)

# Run the client locally (uses native binary)
run: $(NATIVE_TARGET)
	./$(BUILD_DIR)/$(BINARY_NAME)-$(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/;s/armv7l/arm/')

# Tidy dependencies
tidy:
	$(GOMOD) tidy
