#!/bin/bash
# First-boot setup script for RATS Raspberry Pi
# This script runs once on first boot to configure the system

set -e  # Exit on error

LOG_FILE="/var/log/rats-first-boot.log"
REPO_PATH="/home/pi/RATS"
SERVICE_NAME="rats-box-server"
DONE_FILE="/var/lib/rats/first-boot.done"

# Ensure log file directory exists early
mkdir -p "$(dirname "$LOG_FILE")" 2>/dev/null || true

# Function to log messages
log() {
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] $1" | tee -a "$LOG_FILE"
}

warn() {
    log "WARNING: $1"
}

die() {
    log "ERROR: $1"
    exit 1
}

has_systemd_unit() {
    local unit="$1"
    systemctl cat "$unit" >/dev/null 2>&1
}

detect_wifi_interface() {
    # Prefer wl* / wlan* names.
    ip -o link show 2>/dev/null | awk -F': ' '{print $2}' | grep -E '^(wlan|wl)' | head -1 || true
}

wait_for_wifi_default_route() {
    # Ensure outbound provisioning uses WiFi (not Ethernet).
    local wifi_if="$1"
    local timeout_s="${2:-180}"
    local start
    start=$(date +%s)

    if [ -z "$wifi_if" ]; then
        warn "No WiFi interface detected; cannot guarantee WiFi for provisioning"
        return 1
    fi

    log "Waiting for WiFi ($wifi_if) to become the default route (timeout ${timeout_s}s)..."
    while true; do
        # Must have an IPv4 address.
        if ip -4 addr show dev "$wifi_if" 2>/dev/null | grep -q "inet "; then
            # Must be the default route device.
            if ip route show default 2>/dev/null | grep -q " dev $wifi_if"; then
                log "WiFi is up and is the default route via $wifi_if"
                return 0
            fi
        fi

        local now
        now=$(date +%s)
        if [ $((now - start)) -ge "$timeout_s" ]; then
            warn "Timed out waiting for WiFi default route on $wifi_if"
            ip -4 addr show dev "$wifi_if" 2>/dev/null | sed 's/^/  /' || true
            ip route show default 2>/dev/null | sed 's/^/  /' || true
            return 1
        fi
        sleep 2
    done
}

curl_wifi() {
    # Usage: curl_wifi <wifi_if> <curl args...>
    local wifi_if="$1"
    shift
    if [ -n "$wifi_if" ]; then
        curl --interface "$wifi_if" --retry 10 --retry-connrefused --connect-timeout 5 --max-time 30 "$@"
    else
        curl --retry 10 --retry-connrefused --connect-timeout 5 --max-time 30 "$@"
    fi
}

log "Starting RATS first-boot configuration..."

# systemd oneshot services may not provide HOME/XDG vars, but Go needs a build cache.
# Ensure a sane environment early.
if [ -z "${HOME:-}" ]; then
    export HOME="/root"
fi
export XDG_CACHE_HOME="${XDG_CACHE_HOME:-$HOME/.cache}"
export GOCACHE="${GOCACHE:-$XDG_CACHE_HOME/go-build}"
export GOPATH="${GOPATH:-$HOME/go}"
mkdir -p "$XDG_CACHE_HOME" "$GOCACHE" "$GOPATH" 2>/dev/null || true

# Read configuration from boot partition
BOOT_DIR="/boot"
if [ -d /boot/firmware ] && [ -f /boot/firmware/rats-config.txt ]; then
    BOOT_DIR="/boot/firmware"
fi
CONFIG_FILE="$BOOT_DIR/rats-config.txt"

if [ ! -f "$CONFIG_FILE" ]; then
    log "ERROR: Configuration file not found at $CONFIG_FILE"
    exit 1
fi

# Source configuration
source "$CONFIG_FILE"

# Remove boot-time configuration ASAP (may include optional Git token).
# This reduces the chance credentials linger on the boot partition if provisioning fails mid-run.
rm -f "$CONFIG_FILE" 2>/dev/null || true

log "Configuration loaded:"
log "  Hostname (desired): ${HOSTNAME:-not set}"
log "  Git repo: ${GIT_REPO_URL:-not set}"
log "  Git commit: ${GIT_COMMIT:-not set}"
log "  WiFi country: ${WIFI_COUNTRY:-not set}"
if [ -n "${GIT_TOKEN:-}" ]; then
    log "  Git auth: token provided"
fi

# Ensure WiFi isn't blocked due to missing regulatory domain.
# On newer Raspberry Pi OS images, WiFi may be rfkill-blocked until the country is set.
WIFI_COUNTRY="${WIFI_COUNTRY:-US}"
WIFI_COUNTRY="$(echo "$WIFI_COUNTRY" | tr -d '"' | tr '[:lower:]' '[:upper:]')"
log "Ensuring WiFi country is set to $WIFI_COUNTRY and unblocking WiFi..."
if command -v raspi-config >/dev/null 2>&1; then
    raspi-config nonint do_wifi_country "$WIFI_COUNTRY" 2>/dev/null || warn "Failed to set WiFi country via raspi-config"
fi
if command -v rfkill >/dev/null 2>&1; then
    rfkill unblock wifi 2>/dev/null || true
fi
if command -v nmcli >/dev/null 2>&1; then
    nmcli radio wifi on >/dev/null 2>&1 || true
fi
WIFI_INTERFACE_EARLY="$(detect_wifi_interface)"
if [ -n "$WIFI_INTERFACE_EARLY" ]; then
    ip link set "$WIFI_INTERFACE_EARLY" up 2>/dev/null || true
fi
if has_systemd_unit "NetworkManager.service"; then
    systemctl restart NetworkManager 2>/dev/null || true
fi

# Ensure hostname is properly configured for mDNS
log "Configuring hostname for mDNS..."
DESIRED_HOSTNAME="${HOSTNAME:-}"
if [ -n "$DESIRED_HOSTNAME" ]; then
    if command -v hostnamectl >/dev/null 2>&1; then
        hostnamectl set-hostname "$DESIRED_HOSTNAME" 2>/dev/null || true
    fi
    if [ -f /etc/hostname ]; then
        echo "$DESIRED_HOSTNAME" > /etc/hostname
    fi
    if [ -f /etc/hosts ]; then
        sed -i "/^127\.0\.1\.1[[:space:]]\+/d" /etc/hosts 2>/dev/null || true
        echo -e "127.0.1.1\t$DESIRED_HOSTNAME" >> /etc/hosts
    fi
    hostname "$DESIRED_HOSTNAME" 2>/dev/null || true
    log "Hostname configured: $DESIRED_HOSTNAME"
fi

# Configure static IP for Ethernet if specified
# Skipped on box-01: box-01 owns the isolated LAN and is configured explicitly below.
STATIC_IP_CONFIG="$BOOT_DIR/static-ip-config.txt"
if [ "$DESIRED_HOSTNAME" != "box-01" ] && [ -f "$STATIC_IP_CONFIG" ]; then
    log "Configuring static IP for Ethernet..."
    source "$STATIC_IP_CONFIG"
    
    if [ -n "$STATIC_IP" ]; then
        NETMASK="${NETMASK:-24}"
        # Find Ethernet interface (usually eth0)
        ETH_INTERFACE=$(ip link show | grep -E "^[0-9]+: eth" | head -1 | cut -d: -f2 | tr -d ' ')
        if [ -z "$ETH_INTERFACE" ]; then
            # Try en* interfaces (USB Ethernet adapters)
            ETH_INTERFACE=$(ip link show | grep -E "^[0-9]+: en" | head -1 | cut -d: -f2 | tr -d ' ')
        fi
        
        if [ -n "$ETH_INTERFACE" ]; then
            log "  Ethernet interface: $ETH_INTERFACE"
            log "  Static IP: $STATIC_IP/$NETMASK"
            log "  Note: Ethernet will be configured as 'local-only' (no default route); WiFi must provide internet"
            
            # Configure using dhcpcd only if it is actually installed/managed by systemd.
            # On modern Raspberry Pi OS images, /etc/dhcpcd.conf may exist but dhcpcd is not used.
            DHCPCD_CONF="/etc/dhcpcd.conf"
            if has_systemd_unit "dhcpcd.service" && [ -f "$DHCPCD_CONF" ]; then
                # Remove any existing static IP config for this interface (best-effort)
                sed -i "/^interface $ETH_INTERFACE$/,/^$/d" "$DHCPCD_CONF" 2>/dev/null || true
                {
                    echo ""
                    echo "interface $ETH_INTERFACE"
                    echo "static ip_address=$STATIC_IP/$NETMASK"
                    # Do NOT set a gateway on Ethernet. We want WiFi to be used for all internet access.
                    # The host at 192.168.7.1 is still reachable on-link without a default route.
                    echo "metric 400"
                } >> "$DHCPCD_CONF"
                log "  Static IP configured in $DHCPCD_CONF"
                systemctl restart dhcpcd 2>/dev/null || warn "Failed to restart dhcpcd"
            # Configure using NetworkManager if present (newer Raspberry Pi OS / Bookworm)
            elif command -v nmcli >/dev/null 2>&1 && has_systemd_unit "NetworkManager.service"; then
                log "  Configuring Ethernet via NetworkManager (nmcli)"
                # Find connection profile associated with this device
                CON_NAME=$(nmcli -t -f NAME,DEVICE con show --active 2>/dev/null | grep ":$ETH_INTERFACE$" | head -1 | cut -d: -f1 || true)
                if [ -z "$CON_NAME" ]; then
                    CON_NAME=$(nmcli -t -f NAME,DEVICE con show 2>/dev/null | grep ":$ETH_INTERFACE$" | head -1 | cut -d: -f1 || true)
                fi
                if [ -z "$CON_NAME" ]; then
                    CON_NAME="static-$ETH_INTERFACE"
                    nmcli con add type ethernet ifname "$ETH_INTERFACE" con-name "$CON_NAME" ipv4.method manual ipv4.addresses "$STATIC_IP/$NETMASK" >/dev/null 2>&1 || true
                fi
                nmcli con mod "$CON_NAME" ipv4.method manual ipv4.addresses "$STATIC_IP/$NETMASK" >/dev/null 2>&1 || true
                # Ensure Ethernet never steals the default route from WiFi.
                nmcli con mod "$CON_NAME" ipv4.gateway "" >/dev/null 2>&1 || true
                nmcli con mod "$CON_NAME" ipv4.never-default yes >/dev/null 2>&1 || true
                nmcli con mod "$CON_NAME" ipv4.route-metric 400 >/dev/null 2>&1 || true
                nmcli con mod "$CON_NAME" ipv4.dns "" >/dev/null 2>&1 || true
                nmcli con mod "$CON_NAME" ipv4.ignore-auto-dns yes >/dev/null 2>&1 || true
                nmcli con mod "$CON_NAME" connection.autoconnect yes >/dev/null 2>&1 || true
                nmcli con down "$CON_NAME" >/dev/null 2>&1 || true
                nmcli con up "$CON_NAME" >/dev/null 2>&1 || true
                log "  Static IP configured via NetworkManager connection: $CON_NAME"
            else
                warn "Could not configure Ethernet static IP (no dhcpcd.service and no NetworkManager)"
            fi
        else
            warn "Ethernet interface not found, cannot configure static IP"
        fi
    fi
fi

# Enable GPIO and I2C
log "Enabling GPIO and I2C..."
raspi-config nonint do_i2c 0 || log "WARNING: Failed to enable I2C"
# GPIO is enabled by default in newer Raspberry Pi OS, but ensure it's enabled
if [ -f /boot/config.txt ]; then
    if ! grep -q "^dtparam=i2c_arm=on" /boot/config.txt; then
        echo "dtparam=i2c_arm=on" >> /boot/config.txt
    fi
fi

# Update system packages
log "Updating system packages..."
# Wait for WiFi to be up and selected for outbound traffic before apt/curl/git.
WIFI_INTERFACE="$(detect_wifi_interface)"
if ! wait_for_wifi_default_route "$WIFI_INTERFACE" 180; then
    die "WiFi is not available as default route; refusing to run provisioning downloads over Ethernet"
fi

apt-get update -qq
apt-get upgrade -y -qq

# Install system dependencies
log "Installing system dependencies..."
apt-get install -y -qq \
    python3-rpi.gpio \
    python3-pip \
    git \
    i2c-tools \
    curl \
    avahi-daemon \
    || log "WARNING: Some packages failed to install"

# Ensure avahi-daemon is enabled and running for mDNS
log "Configuring mDNS (avahi-daemon)..."
systemctl enable avahi-daemon 2>/dev/null || log "WARNING: Failed to enable avahi-daemon"
systemctl restart avahi-daemon 2>/dev/null || log "WARNING: Failed to restart avahi-daemon"
if systemctl is-active --quiet avahi-daemon; then
    log "mDNS (avahi-daemon) is running"
else
    log "WARNING: mDNS (avahi-daemon) is not running. .local domain may not work."
fi

# Box-1 only: own the isolated LAN (static eth0 + dnsmasq DHCP/DNS).
if [ "$DESIRED_HOSTNAME" = "box-01" ]; then
    log "Configuring box-01 LAN: static IP on eth0 + dnsmasq..."

    if command -v nmcli >/dev/null 2>&1 && has_systemd_unit "NetworkManager.service"; then
        # Drop ALL other profiles bound to eth0 so they can't race our "lan" profile
        # into DHCP-client mode (which would leave eth0 with no IP on a direct-cable link).
        nmcli -t -f NAME,DEVICE con show 2>/dev/null \
            | awk -F: '$2=="eth0" && $1!="lan"{print $1}' \
            | while IFS= read -r prof; do
                [ -n "$prof" ] && nmcli con delete "$prof" >/dev/null 2>&1 || true
            done
        # Idempotent: drop any prior "lan" profile so the add always succeeds.
        nmcli con delete lan >/dev/null 2>&1 || true
        nmcli con add type ethernet ifname eth0 con-name lan \
            ipv4.method manual ipv4.addresses 192.168.50.1/24 \
            ipv4.gateway "" ipv4.never-default yes ipv4.route-metric 400 \
            ipv4.ignore-auto-dns yes ipv4.dns "" \
            ipv6.method ignore \
            connection.autoconnect yes connection.autoconnect-priority 100 \
            >/dev/null 2>&1 || warn "Failed to create lan nmcli connection"
        nmcli con up lan >/dev/null 2>&1 || warn "Failed to bring up lan connection"
    else
        warn "NetworkManager/nmcli unavailable; cannot configure box-01 static IP"
    fi

    apt-get install -y -qq dnsmasq || die "Failed to install dnsmasq (box-01 LAN unusable without it)"

    mkdir -p /etc/dnsmasq.d
    cat > /etc/dnsmasq.d/lan.conf <<'EOF'
interface=eth0
bind-interfaces
domain=lan
local=/lan/
expand-hosts
dhcp-authoritative
dhcp-range=192.168.50.50,192.168.50.200,12h
# Do NOT push a default route — box-01 has no upstream/NAT, so a pushed
# gateway would blackhole client internet traffic via eth0.
dhcp-option=3
# Do NOT push DNS — clients keep their own resolver (WiFi-side DNS for
# RPi peers, laptop's own DNS for direct-cable debug).
dhcp-option=6
# no upstream "server=" lines — isolated network
EOF

    systemctl enable --now dnsmasq || die "Failed to enable/start dnsmasq (box-01 LAN unusable without it)"
    log "box-01 LAN ready (192.168.50.1/24, dnsmasq serving 192.168.50.50-200)"
fi

# Install Python dependencies (needed for control scripts that the Go server runs)
log "Installing Python dependencies..."
pip3 install --quiet --break-system-packages \
    tqdm \
    pytest \
    || log "WARNING: Some Python packages failed to install"

# Install Go
log "Installing Go..."
GO_VERSION=$(curl_wifi "$WIFI_INTERFACE" -fsSL https://go.dev/VERSION?m=text | head -n 1)
if [ -z "$GO_VERSION" ]; then
    die "Failed to fetch Go version (WiFi connectivity/DNS issue?)"
fi

# Download and install Go for ARM64 (Raspberry Pi 3B+)
log "Downloading Go ${GO_VERSION} for ARM64..."
cd /tmp
curl_wifi "$WIFI_INTERFACE" -fL -O "https://go.dev/dl/${GO_VERSION}.linux-arm64.tar.gz" || die "Failed to download Go"

# Remove any existing Go install
rm -rf /usr/local/go

# Install Go
tar -C /usr/local -xzf "${GO_VERSION}.linux-arm64.tar.gz" || {
    log "ERROR: Failed to extract Go"
    exit 1
}

# Add Go to PATH
export PATH=$PATH:/usr/local/go/bin
echo 'export PATH=$PATH:/usr/local/go/bin' >> /home/pi/.profile

# Verify Go installation
go version || {
    log "ERROR: Go installation failed"
    exit 1
}

log "Go installed successfully: $(go version)"

# Clone repository
if [ -n "$GIT_REPO_URL" ]; then
    log "Cloning RATS repository..."
    if [ -d "$REPO_PATH" ]; then
        log "Repository directory already exists, removing..."
        rm -rf "$REPO_PATH"
    fi
    
    # Non-interactive git clone (systemd has no TTY for prompts).
    export GIT_TERMINAL_PROMPT=0

    CLONE_URL="$GIT_REPO_URL"
    if [ -n "${GIT_TOKEN:-}" ] && echo "$GIT_REPO_URL" | grep -qE '^https://github\.com/'; then
        # GitHub token auth for private repos (do NOT log the URL).
        # Format: https://x-access-token:<token>@github.com/owner/repo.git
        CLONE_URL="$(echo "$GIT_REPO_URL" | sed "s#^https://github\\.com/#https://x-access-token:${GIT_TOKEN}@github.com/#")"
    fi

    # Routing should already prefer WiFi due to the checks above.
    git clone "$CLONE_URL" "$REPO_PATH" || die "Failed to clone repository (auth or connectivity?)"
    
    cd "$REPO_PATH"
    
    if [ -n "$GIT_COMMIT" ]; then
        log "Checking out commit/tag: $GIT_COMMIT"
        git checkout "$GIT_COMMIT" || {
            die "Failed to checkout $GIT_COMMIT"
        }
    fi
    
    log "Repository cloned successfully at commit: $(git rev-parse HEAD)"
else
    log "WARNING: GIT_REPO_URL not set, skipping repository clone"
fi

# Build and install Go server
log "Building Go server..."
cd "$REPO_PATH/box_server_go"

# Ensure Go is in PATH for this session
export PATH=$PATH:/usr/local/go/bin

log "Compiling Go server..."
log "Installing Go server binary..."
make rpi || {
    log "ERROR: Failed to build/install Go server"
    exit 1
}

log "Go server installed successfully to /usr/local/bin/rats_server"

# Create systemd service
log "Creating systemd service..."
SERVICE_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
cp "$REPO_PATH/box_server_go/rats_box_server_go.service" "$SERVICE_FILE"

# Reload systemd and enable service
log "Enabling and starting service..."
systemctl daemon-reload
systemctl enable "$SERVICE_NAME"
systemctl start "$SERVICE_NAME" || log "WARNING: Failed to start service immediately"

# Verify service status
if systemctl is-active --quiet "$SERVICE_NAME"; then
    log "Service started successfully"
else
    log "WARNING: Service is not running. Check status with: systemctl status $SERVICE_NAME"
fi

# Clean up
log "Cleaning up temporary files..."
rm -f /tmp/*.tar.gz

# Clean up first-boot script
log "Cleaning up first-boot script..."
# Mark provisioning done (prevents reruns)
mkdir -p "$(dirname "$DONE_FILE")"
touch "$DONE_FILE"

# Remove first-boot systemd service if installed by imaging script
if [ -f /etc/systemd/system/rats-first-boot.service ]; then
    systemctl disable rats-first-boot.service 2>/dev/null || true
    rm -f /etc/systemd/system/rats-first-boot.service
    rm -f /etc/systemd/system/multi-user.target.wants/rats-first-boot.service
    systemctl daemon-reload 2>/dev/null || true
fi

# Remove the script itself
rm -f /boot/rpi_first_boot.sh
rm -f /boot/firmware/rpi_first_boot.sh
rm -f "$0"  # Remove this script

log "First-boot configuration completed successfully!"
log "Service logs available via: journalctl -u $SERVICE_NAME -f"
