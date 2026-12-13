# Makefile for RATS Box Server (Go)

BINARY_NAME=rats_server
BUILD_DIR=build
SERVICE_NAME=rats-box-server
SERVICE_FILE=rats_box_server_go.service

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOTEST=$(GOCMD) test
GOMOD=$(GOCMD) mod

# Build flags
LDFLAGS=-ldflags "-s -w"

.PHONY: all build build-arm64 build-arm build-windows test clean run tidy rpi install-service

all: build-arm64 build-arm build-windows test

# Build for current platform
build:
	mkdir -p $(BUILD_DIR)
	$(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/server

# Build for Raspberry Pi (64-bit ARM)
build-arm64:
	mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm64 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-arm64 ./cmd/server

# Build for Raspberry Pi (32-bit ARM, for older Pi models)
build-arm:
	mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm GOARM=7 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)-arm ./cmd/server

# Build for Windows (64-bit)
build-windows:
	mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME).exe ./cmd/server

# Run tests
test:
	$(GOTEST) -v ./...

# Clean build artifacts
clean:
	rm -rf $(BUILD_DIR)

# Run the server locally
run: build
	./$(BUILD_DIR)/$(BINARY_NAME) --port 8000

# Tidy dependencies
tidy:
	$(GOMOD) tidy

# Build and install using the Raspberry Pi provisioning flow
rpi:
	@active=0; \
	if sudo systemctl is-active --quiet $(SERVICE_NAME); then \
		active=1; \
		echo "Service is running; stopping $(SERVICE_NAME) before binary install"; \
		sudo systemctl stop $(SERVICE_NAME); \
	else \
		echo "Service is not running"; \
	fi; \
	echo "Installing systemd unit /etc/systemd/system/$(SERVICE_NAME).service"; \
	sudo cp $(SERVICE_FILE) /etc/systemd/system/$(SERVICE_NAME).service; \
	echo "Ensuring Go is available in PATH"; \
	export PATH=$$PATH:/usr/local/go/bin; \
	echo "Compiling Go server to /tmp/$(BINARY_NAME)"; \
	$(GOBUILD) $(LDFLAGS) -o /tmp/$(BINARY_NAME) ./cmd/server; \
	echo "Copying /tmp/$(BINARY_NAME) to /usr/local/bin/$(BINARY_NAME)"; \
	sudo cp /tmp/$(BINARY_NAME) /usr/local/bin/$(BINARY_NAME); \
	echo "Setting executable bit on /usr/local/bin/$(BINARY_NAME)"; \
	sudo chmod +x /usr/local/bin/$(BINARY_NAME); \
	echo "Removing temporary binary /tmp/$(BINARY_NAME)"; \
	rm -f /tmp/$(BINARY_NAME); \
	echo "Reloading systemd"; \
	sudo systemctl daemon-reload; \
	echo "Enabling $(SERVICE_NAME)"; \
	sudo systemctl enable $(SERVICE_NAME); \
	if [ $$active -eq 1 ]; then \
		echo "Restarting $(SERVICE_NAME)"; \
		sudo systemctl restart $(SERVICE_NAME); \
	else \
		echo "Starting $(SERVICE_NAME)"; \
		sudo systemctl start $(SERVICE_NAME); \
	fi
	@echo "Installed to /usr/local/bin/$(BINARY_NAME) and ensured $(SERVICE_NAME) is running"

# Install systemd service (run on RPi)
install-service: rpi
