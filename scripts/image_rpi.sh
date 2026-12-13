#!/bin/bash
# Raspberry Pi Imaging Script
# Usage: ./image_rpi.sh <sd_card_device> <device_id>
# Example: ./image_rpi.sh /dev/sdb 01

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Check arguments
if [ $# -lt 2 ]; then
    echo -e "${RED}Usage: $0 <sd_card_device> <device_id>${NC}"
    echo "Example: $0 /dev/sdb 01"
    exit 1
fi

SD_DEVICE="$1"
DEVICE_ID="$2"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
CONFIG_FILE="$SCRIPT_DIR/rpi_imaging_config.yaml"
ENV_FILE="$PROJECT_ROOT/.env"

# Check if config file exists
if [ ! -f "$CONFIG_FILE" ]; then
    echo -e "${RED}ERROR: Configuration file not found: $CONFIG_FILE${NC}"
    exit 1
fi

# Load .env file if it exists
if [ -f "$ENV_FILE" ]; then
    set -a  # Automatically export all variables
    source "$ENV_FILE"
    set +a
fi

# Check if device exists
if [ ! -b "$SD_DEVICE" ]; then
    echo -e "${RED}ERROR: Device $SD_DEVICE does not exist or is not a block device${NC}"
    exit 1
fi

# Check if running as root (needed for mounting)
if [ "$EUID" -ne 0 ]; then
    echo -e "${YELLOW}WARNING: Not running as root. Mounting may fail.${NC}"
    echo "Consider running with sudo: sudo $0 $*"
    echo ""
fi

# Check for required tools
command -v rpi-imager >/dev/null 2>&1 || {
    echo -e "${RED}ERROR: rpi-imager not found. Please install it:${NC}"
    echo "  sudo apt install rpi-imager"
    exit 1
}

command -v yq >/dev/null 2>&1 || {
    echo -e "${YELLOW}WARNING: yq not found. Will use basic YAML parsing.${NC}"
    echo "  For better YAML support, install yq: sudo apt install yq"
    USE_YQ=false
}

# Parse configuration
if command -v yq >/dev/null 2>&1; then
    HOSTNAME_PATTERN=$(yq eval '.hostname.pattern' "$CONFIG_FILE")
    WIFI_COUNTRY=$(yq eval '.wifi.country // "US"' "$CONFIG_FILE" 2>/dev/null || echo "US")
    WIFI_SSID1=$(yq eval '.wifi.networks[0].ssid // ""' "$CONFIG_FILE")
    WIFI_SSID_ENV1=$(yq eval '.wifi.networks[0].ssid_env // ""' "$CONFIG_FILE" 2>/dev/null || echo "")
    WIFI_PASS_ENV1=$(yq eval '.wifi.networks[0].password_env' "$CONFIG_FILE" 2>/dev/null || echo "")
    WIFI_SSID2=$(yq eval '.wifi.networks[1].ssid // ""' "$CONFIG_FILE" 2>/dev/null || echo "")
    WIFI_SSID_ENV2=$(yq eval '.wifi.networks[1].ssid_env // ""' "$CONFIG_FILE" 2>/dev/null || echo "")
    WIFI_PASS_ENV2=$(yq eval '.wifi.networks[1].password_env' "$CONFIG_FILE" 2>/dev/null || echo "")
    GIT_REPO_URL=$(yq eval '.git.repository_url' "$CONFIG_FILE")
    GIT_COMMIT=$(yq eval '.git.default_commit' "$CONFIG_FILE")
    INSTALL_PATH=$(yq eval '.git.install_path' "$CONFIG_FILE")
    GIT_TOKEN_ENV=$(yq eval '.git.token_env // ""' "$CONFIG_FILE" 2>/dev/null || echo "")
    OS_IMAGE=$(yq eval '.system.os_image' "$CONFIG_FILE")
    TIMEZONE=$(yq eval '.system.timezone' "$CONFIG_FILE")
    SSH_USERNAME=$(yq eval '.ssh.username // "pi"' "$CONFIG_FILE" 2>/dev/null || echo "pi")
    SSH_PASSWORD_ENV=$(yq eval '.ssh.password_env // "PI_PASSWORD"' "$CONFIG_FILE" 2>/dev/null || echo "PI_PASSWORD")
else
    # Basic YAML parsing (fallback)
    HOSTNAME_PATTERN=$(grep -A1 "hostname:" "$CONFIG_FILE" | grep "pattern:" | sed 's/.*pattern: *"\(.*\)"/\1/')
    WIFI_COUNTRY=$(grep -A5 "wifi:" "$CONFIG_FILE" | grep "country:" | head -1 | sed 's/.*country: *"\(.*\)"/\1/' || echo "US")
    WIFI_SSID1=$(grep -A5 "wifi:" "$CONFIG_FILE" | grep -A1 "networks:" | grep "ssid:" | head -1 | sed 's/.*ssid: *"\(.*\)"/\1/')
    WIFI_SSID_ENV1=$(grep -A10 "wifi:" "$CONFIG_FILE" | grep -A4 "networks:" | grep "ssid_env:" | head -1 | sed 's/.*ssid_env: *"\(.*\)"/\1/' || echo "")
    WIFI_PASS_ENV1=$(grep -A5 "wifi:" "$CONFIG_FILE" | grep -A2 "networks:" | grep "password_env:" | head -1 | sed 's/.*password_env: *"\(.*\)"/\1/' || echo "")
    WIFI_SSID2=$(grep -A10 "wifi:" "$CONFIG_FILE" | grep "ssid:" | tail -1 | sed 's/.*ssid: *"\(.*\)"/\1/' || echo "")
    WIFI_SSID_ENV2=$(grep -A20 "wifi:" "$CONFIG_FILE" | grep "ssid_env:" | tail -1 | sed 's/.*ssid_env: *"\(.*\)"/\1/' || echo "")
    WIFI_PASS_ENV2=$(grep -A10 "wifi:" "$CONFIG_FILE" | grep "password_env:" | tail -1 | sed 's/.*password_env: *"\(.*\)"/\1/' || echo "")
    GIT_REPO_URL=$(grep "repository_url:" "$CONFIG_FILE" | sed 's/.*repository_url: *"\(.*\)"/\1/')
    GIT_COMMIT=$(grep "default_commit:" "$CONFIG_FILE" | sed 's/.*default_commit: *"\(.*\)"/\1/')
    INSTALL_PATH=$(grep "install_path:" "$CONFIG_FILE" | sed 's/.*install_path: *"\(.*\)"/\1/')
    GIT_TOKEN_ENV=$(grep -A10 "git:" "$CONFIG_FILE" | grep "token_env:" | head -1 | sed 's/.*token_env: *"\(.*\)"/\1/' || echo "")
    OS_IMAGE=$(grep "os_image:" "$CONFIG_FILE" | sed 's/.*os_image: *"\(.*\)"/\1/')
    TIMEZONE=$(grep "timezone:" "$CONFIG_FILE" | sed 's/.*timezone: *"\(.*\)"/\1/')
    SSH_USERNAME="pi"
    SSH_PASSWORD_ENV="PI_PASSWORD"
fi

# Normalize WiFi country
if [ -z "$WIFI_COUNTRY" ] || [ "$WIFI_COUNTRY" = "null" ]; then
    WIFI_COUNTRY="US"
fi
WIFI_COUNTRY=$(echo "$WIFI_COUNTRY" | tr -d '"' | tr '[:lower:]' '[:upper:]')

# Resolve WiFi SSIDs from environment variables if configured
if [ -n "$WIFI_SSID_ENV1" ] && [ "$WIFI_SSID_ENV1" != "null" ]; then
    WIFI_SSID1="${!WIFI_SSID_ENV1}"
fi
if [ -n "$WIFI_SSID_ENV2" ] && [ "$WIFI_SSID_ENV2" != "null" ]; then
    WIFI_SSID2="${!WIFI_SSID_ENV2}"
fi

# Validate primary WiFi SSID
if [ -z "$WIFI_SSID1" ] || [ "$WIFI_SSID1" = "null" ]; then
    echo -e "${RED}ERROR: WiFi SSID for primary network is not set.${NC}"
    echo "Set wifi.networks[0].ssid_env in rpi_imaging_config.yaml (recommended), and export it in .env,"
    echo "or set wifi.networks[0].ssid directly in the config."
    exit 1
fi

# Parse Ethernet static IP configuration
if command -v yq >/dev/null 2>&1; then
    ETH_BASE_IP=$(yq eval '.ethernet.base_ip' "$CONFIG_FILE" 2>/dev/null || echo "")
    ETH_GATEWAY=$(yq eval '.ethernet.gateway' "$CONFIG_FILE" 2>/dev/null || echo "")
    ETH_NETMASK=$(yq eval '.ethernet.netmask' "$CONFIG_FILE" 2>/dev/null || echo "24")
    ETH_IP_OFFSET=$(yq eval '.ethernet.ip_offset' "$CONFIG_FILE" 2>/dev/null || echo "2")
else
    ETH_BASE_IP=$(grep "base_ip:" "$CONFIG_FILE" | sed 's/.*base_ip: *"\(.*\)"/\1/' || echo "")
    ETH_GATEWAY=$(grep "gateway:" "$CONFIG_FILE" | sed 's/.*gateway: *"\(.*\)"/\1/' || echo "")
    ETH_NETMASK=$(grep "netmask:" "$CONFIG_FILE" | sed 's/.*netmask: *"\(.*\)"/\1/' || echo "24")
    ETH_IP_OFFSET=$(grep "ip_offset:" "$CONFIG_FILE" | sed 's/.*ip_offset: *"\(.*\)"/\1/' || echo "2")
fi

# Generate static IP based on device ID if base_ip is configured
ETH_STATIC_IP=""
if [ -n "$ETH_BASE_IP" ]; then
    # Convert device ID to number (remove leading zeros)
    DEVICE_ID_NUM=$((10#$DEVICE_ID))
    # Calculate IP: base_ip.(offset + device_id)
    LAST_OCTET=$((ETH_IP_OFFSET + DEVICE_ID_NUM))
    ETH_STATIC_IP="${ETH_BASE_IP}.${LAST_OCTET}"
fi

# Get WiFi passwords from environment variables
if [ -n "$WIFI_PASS_ENV1" ]; then
    WIFI_PASS1="${!WIFI_PASS_ENV1}"
    if [ -z "$WIFI_PASS1" ]; then
        echo -e "${RED}ERROR: Environment variable $WIFI_PASS_ENV1 not set in .env file${NC}"
        exit 1
    fi
else
    echo -e "${RED}ERROR: password_env not specified for first WiFi network${NC}"
    exit 1
fi

# Optional: Git token for private repos
GIT_TOKEN=""
if [ -n "$GIT_TOKEN_ENV" ] && [ "$GIT_TOKEN_ENV" != "null" ]; then
    GIT_TOKEN="${!GIT_TOKEN_ENV}"
fi

if [ -n "$WIFI_SSID2" ] && [ "$WIFI_SSID2" != "null" ] && [ -n "$WIFI_PASS_ENV2" ] && [ "$WIFI_PASS_ENV2" != "null" ]; then
    WIFI_PASS2="${!WIFI_PASS_ENV2}"
    if [ -z "$WIFI_PASS2" ]; then
        echo -e "${YELLOW}WARNING: Environment variable $WIFI_PASS_ENV2 not set, skipping second WiFi network${NC}"
        WIFI_SSID2=""
        WIFI_PASS2=""
    fi
fi

# Generate hostname
HOSTNAME=$(echo "$HOSTNAME_PATTERN" | sed "s/{id}/$DEVICE_ID/g")

echo -e "${GREEN}=== Raspberry Pi Imaging Configuration ===${NC}"
echo "SD Card Device: $SD_DEVICE"
echo "Device ID: $DEVICE_ID"
echo "Hostname: $HOSTNAME"
echo "OS Image: $OS_IMAGE"
echo "WiFi country: $WIFI_COUNTRY"
echo "Git Repository: $GIT_REPO_URL"
echo "Git Commit/Tag: $GIT_COMMIT"
if [ -n "$GIT_TOKEN" ]; then
    echo "Git auth: token provided via $GIT_TOKEN_ENV"
fi
echo ""
echo -e "${YELLOW}WARNING: This will erase all data on $SD_DEVICE${NC}"
read -p "Continue? (yes/no): " confirm

if [ "$confirm" != "yes" ]; then
    echo "Aborted."
    exit 1
fi

# Create temporary directory for configuration files
TEMP_DIR=$(mktemp -d)
trap "rm -rf $TEMP_DIR" EXIT

# Create wpa_supplicant.conf for WiFi
WPA_CONF="$TEMP_DIR/wpa_supplicant.conf"
cat > "$WPA_CONF" << EOF
country=$WIFI_COUNTRY
ctrl_interface=DIR=/var/run/wpa_supplicant GROUP=netdev
update_config=1

network={
    ssid="$WIFI_SSID1"
    psk="$WIFI_PASS1"
    priority=1
}
EOF

# Add second network if configured
if [ -n "$WIFI_SSID2" ] && [ -n "$WIFI_PASS2" ]; then
    cat >> "$WPA_CONF" << EOF

network={
    ssid="$WIFI_SSID2"
    psk="$WIFI_PASS2"
    priority=2
}
EOF
fi

# Create userconf.txt for SSH (empty file enables SSH with default user)
# For newer Raspberry Pi OS (Bullseye+), a user must be provisioned for headless login.
# We use userconf.txt with a hashed password: username:password_hash
USERCONF="$TEMP_DIR/userconf.txt"
SSH_FILE="$TEMP_DIR/ssh"

# Create configuration file for first-boot script
RATS_CONFIG="$TEMP_DIR/rats-config.txt"
cat > "$RATS_CONFIG" << EOF
HOSTNAME="$HOSTNAME"
GIT_REPO_URL="$GIT_REPO_URL"
GIT_COMMIT="$GIT_COMMIT"
INSTALL_PATH="$INSTALL_PATH"
WIFI_COUNTRY="$WIFI_COUNTRY"
EOF

if [ -n "$GIT_TOKEN" ]; then
    # NOTE: This writes the token onto the boot partition temporarily.
    # The first-boot script deletes rats-config.txt immediately after reading it.
    echo "GIT_TOKEN=\"$GIT_TOKEN\"" >> "$RATS_CONFIG"
fi

# Copy first-boot script
cp "$SCRIPT_DIR/rpi_first_boot.sh" "$TEMP_DIR/"

# Provision default user for headless login (required on modern Raspberry Pi OS images)
if [ -z "$SSH_USERNAME" ] || [ "$SSH_USERNAME" = "null" ]; then
    SSH_USERNAME="pi"
fi
if [ -z "$SSH_PASSWORD_ENV" ] || [ "$SSH_PASSWORD_ENV" = "null" ]; then
    SSH_PASSWORD_ENV="PI_PASSWORD"
fi

PI_PASSWORD="${!SSH_PASSWORD_ENV}"
if [ -z "$PI_PASSWORD" ]; then
    echo -e "${RED}ERROR: Environment variable $SSH_PASSWORD_ENV not set in .env file${NC}"
    echo "This is required to provision a login user on modern Raspberry Pi OS images."
    exit 1
fi

PASS_HASH=""
if command -v openssl >/dev/null 2>&1; then
    PASS_HASH=$(openssl passwd -6 "$PI_PASSWORD" 2>/dev/null || true)
fi
if [ -z "$PASS_HASH" ] && command -v python3 >/dev/null 2>&1; then
    PASS_HASH=$(PI_PASSWORD_PLAINTEXT="$PI_PASSWORD" python3 - << 'PY'
import crypt, os
pw = os.environ["PI_PASSWORD_PLAINTEXT"]
print(crypt.crypt(pw, crypt.mksalt(crypt.METHOD_SHA512)))
PY
)
fi
if [ -z "$PASS_HASH" ]; then
    echo -e "${RED}ERROR: Failed to generate password hash for userconf.txt (need openssl or python3 crypt).${NC}"
    exit 1
fi
echo "${SSH_USERNAME}:${PASS_HASH}" > "$USERCONF"

echo -e "${GREEN}Writing image to $SD_DEVICE...${NC}"
echo "This may take several minutes..."

# Function to download latest Raspberry Pi OS image
# Returns file path on stdout, progress messages go to stderr
download_rpi_image() {
    local image_type="$1"  # "lite" or "full"
    local arch="$2"        # "64" or "32"
    
    # Build base URL based on type and architecture
    local base_url="https://downloads.raspberrypi.com/raspios"
    if [ "$image_type" = "lite" ]; then
        if [ "$arch" = "64" ]; then
            base_url="${base_url}_lite_arm64/images"
        else
            base_url="${base_url}_lite_armhf/images"
        fi
    else
        if [ "$arch" = "64" ]; then
            base_url="${base_url}_arm64/images"
        else
            base_url="${base_url}_armhf/images"
        fi
    fi
    
    echo "Fetching latest image information from ${base_url}..." >&2
    
    # Get the HTML page and extract the latest directory
    local html_content
    if command -v curl >/dev/null 2>&1; then
        html_content=$(curl -sL "${base_url}/")
    elif command -v wget >/dev/null 2>&1; then
        html_content=$(wget -qO- "${base_url}/")
    else
        echo -e "${RED}ERROR: Neither curl nor wget found. Please install one.${NC}" >&2
        return 1
    fi
    
    # Extract the latest directory (usually a date-based folder)
    local latest_dir=$(echo "$html_content" | grep -oE 'href="[^"]*/"' | grep -v '\.\.' | sed 's|href="||;s|/.*||' | sort -r | head -1)
    
    if [ -z "$latest_dir" ]; then
        echo -e "${YELLOW}WARNING: Could not auto-detect latest version, trying alternative method...${NC}" >&2
        # Try to get the first directory that looks like a version
        latest_dir=$(echo "$html_content" | grep -oE 'raspios[^/]*' | head -1)
    fi
    
    if [ -z "$latest_dir" ]; then
        echo -e "${RED}ERROR: Could not determine latest image version${NC}" >&2
        echo "Please download manually from: ${base_url}/" >&2
        return 1
    fi
    
    # Get the image file from the version directory
    local version_url="${base_url}/${latest_dir}/"
    echo "Checking version directory: ${version_url}" >&2
    
    local version_html
    if command -v curl >/dev/null 2>&1; then
        version_html=$(curl -sL "$version_url")
    else
        version_html=$(wget -qO- "$version_url")
    fi
    
    # Look for .zip or .img.xz files
    local image_file=$(echo "$version_html" | grep -oE 'href="[^"]*\.(zip|img\.xz)"' | sed 's|href="||;s|"||' | head -1)
    
    if [ -z "$image_file" ]; then
        echo -e "${RED}ERROR: Could not find image file in version directory${NC}" >&2
        return 1
    fi
    
    local full_url="${version_url}${image_file}"
    local cache_dir="$HOME/.cache/rpi-imager"
    mkdir -p "$cache_dir"
    local local_file="${cache_dir}/${image_file}"
    
    if [ -f "$local_file" ]; then
        echo "Using cached image: $local_file" >&2
    else
        echo "Downloading image from ${full_url}..." >&2
        echo "This may take a while (image is several GB)..." >&2
        
        if command -v wget >/dev/null 2>&1; then
            wget --progress=bar:force -O "$local_file" "$full_url" >&2 || return 1
        elif command -v curl >/dev/null 2>&1; then
            curl -L --progress-bar -o "$local_file" "$full_url" >&2 || return 1
        else
            echo -e "${RED}ERROR: Neither wget nor curl found. Please install one.${NC}" >&2
            return 1
        fi
    fi
    
    # If it's a compressed .xz file, decompress it (rpi-imager CLI doesn't handle .xz)
    if [[ "$local_file" == *.xz ]]; then
        local decompressed_file="${local_file%.xz}"
        if [ -f "$decompressed_file" ]; then
            echo "Using existing decompressed image: $decompressed_file" >&2
            echo "$decompressed_file"
            return 0
        fi
        
        echo "Decompressing image (this may take a few minutes)..." >&2
        # Try to find xz in common locations (important when running with sudo)
        local xz_cmd=""
        for xz_path in /usr/bin/xz /bin/xz $(command -v xz 2>/dev/null); do
            if [ -x "$xz_path" ] 2>/dev/null; then
                xz_cmd="$xz_path"
                break
            fi
        done
        
        if [ -n "$xz_cmd" ]; then
            if "$xz_cmd" -d -k "$local_file" 2>&1; then
                if [ -f "$decompressed_file" ]; then
                    echo "Decompression complete: $decompressed_file" >&2
                    echo "$decompressed_file"
                    return 0
                else
                    echo -e "${RED}ERROR: Decompression completed but file not found: $decompressed_file${NC}" >&2
                    return 1
                fi
            else
                echo -e "${RED}ERROR: Failed to decompress image${NC}" >&2
                return 1
            fi
        else
            echo -e "${RED}ERROR: xz not found. Please install xz-utils:${NC}" >&2
            echo "  sudo apt install xz-utils" >&2
            return 1
        fi
    else
        echo "$local_file"
        return 0
    fi
    
    return 0
}

# Check if OS_IMAGE is already a file path
IMAGE_FILE=""
if [ -f "$OS_IMAGE" ]; then
    # It's a file path, use it directly
    echo "Using image file: $OS_IMAGE"
    IMAGE_FILE="$OS_IMAGE"
else
    # It's a GUI name, try to map it to a downloadable image
    echo "Image name: $OS_IMAGE"
    
    # Determine image type from name
    if echo "$OS_IMAGE" | grep -qi "64-bit\|arm64"; then
        ARCH="64"
    else
        ARCH="32"
    fi
    
    if echo "$OS_IMAGE" | grep -qi "lite"; then
        TYPE="lite"
    else
        TYPE="full"
    fi
    
    # Try to download the image
    echo "Attempting to download latest Raspberry Pi OS ${TYPE} (${ARCH}-bit)..."
    if IMAGE_FILE=$(download_rpi_image "$TYPE" "$ARCH"); then
        echo "Downloaded image: $IMAGE_FILE"
    else
        echo -e "${RED}ERROR: Failed to download image${NC}"
        echo ""
        echo "Please download the image manually:"
        echo "  Visit: https://downloads.raspberrypi.com/raspios_lite_arm64/images/"
        echo "  Then update rpi_imaging_config.yaml with the file path"
        exit 1
    fi
fi

# Write the image using CLI
echo "Writing image with rpi-imager CLI..."
echo "Image file: $IMAGE_FILE"
echo "Device: $SD_DEVICE"

# Verify IMAGE_FILE is actually a file path, not error messages
if [[ "$IMAGE_FILE" == *"http"* ]] || [[ "$IMAGE_FILE" == *"ERROR"* ]] || [[ "$IMAGE_FILE" == *"Fetching"* ]]; then
    echo -e "${RED}ERROR: Invalid image file path detected. The download function may have failed.${NC}"
    echo "IMAGE_FILE value: $IMAGE_FILE"
    exit 1
fi

# Check if file exists
if [ ! -f "$IMAGE_FILE" ]; then
    echo -e "${RED}ERROR: Image file not found: $IMAGE_FILE${NC}"
    echo "Please check the file path and try again."
    exit 1
fi

# Check file size (should be > 100MB for a valid image)
FILE_SIZE=$(stat -f%z "$IMAGE_FILE" 2>/dev/null || stat -c%s "$IMAGE_FILE" 2>/dev/null || echo "0")
if [ "$FILE_SIZE" -lt 104857600 ]; then  # 100MB in bytes
    echo -e "${YELLOW}WARNING: Image file seems too small (${FILE_SIZE} bytes). It may be corrupted.${NC}"
fi

# Try writing with rpi-imager
if rpi-imager --cli "$IMAGE_FILE" "$SD_DEVICE" 2>&1; then
    IMAGE_WRITTEN=true
elif rpi-imager --cli --disable-verify "$IMAGE_FILE" "$SD_DEVICE" 2>&1; then
    IMAGE_WRITTEN=true
else
    EXIT_CODE=${PIPESTATUS[0]}
    echo -e "${RED}ERROR: Failed to write image with rpi-imager (exit code: $EXIT_CODE)${NC}"
    echo ""
    echo "Troubleshooting:"
    echo "1. Check if rpi-imager supports this image format"
    echo "2. Try decompressing .xz files manually: xz -d $IMAGE_FILE"
    echo "3. Verify the device path is correct: $SD_DEVICE"
    exit 1
fi

# Wait for device to be ready and partitions to be created
echo "Waiting for partitions to be ready..."
sleep 3

# Sync to ensure all writes are complete
sync

# Find boot partition (usually first partition)
BOOT_PARTITION="${SD_DEVICE}1"
if [ ! -b "$BOOT_PARTITION" ]; then
    BOOT_PARTITION="${SD_DEVICE}p1"
fi

# Wait a bit more if partition still doesn't exist
if [ ! -b "$BOOT_PARTITION" ]; then
    echo "Waiting for boot partition to appear..."
    sleep 2
    # Try again
    BOOT_PARTITION="${SD_DEVICE}1"
    if [ ! -b "$BOOT_PARTITION" ]; then
        BOOT_PARTITION="${SD_DEVICE}p1"
    fi
fi

if [ ! -b "$BOOT_PARTITION" ]; then
    echo -e "${RED}ERROR: Boot partition not found at ${SD_DEVICE}1 or ${SD_DEVICE}p1${NC}"
    echo "Please check the device and try again."
    exit 1
fi

# Mount boot partition
echo "Mounting boot partition..."
MOUNT_POINT=$(mktemp -d)
if ! mount "$BOOT_PARTITION" "$MOUNT_POINT" 2>/dev/null; then
    # Try with explicit filesystem type
    mount -t vfat "$BOOT_PARTITION" "$MOUNT_POINT" || {
        echo -e "${RED}ERROR: Failed to mount boot partition${NC}"
        echo "You may need to run this script with sudo for mounting."
        rmdir "$MOUNT_POINT"
        exit 1
    }
fi

# Copy configuration files
echo "Injecting configuration files..."
touch "$MOUNT_POINT/ssh"  # Enable SSH
cp "$WPA_CONF" "$MOUNT_POINT/wpa_supplicant.conf"
cp "$RATS_CONFIG" "$MOUNT_POINT/"
cp "$TEMP_DIR/rpi_first_boot.sh" "$MOUNT_POINT/"
cp "$USERCONF" "$MOUNT_POINT/userconf.txt"

# Set hostname
echo "$HOSTNAME" > "$MOUNT_POINT/hostname"

# Configure static IP for Ethernet if specified
if [ -n "$ETH_STATIC_IP" ]; then
    echo "Configuring static IP for Ethernet: $ETH_STATIC_IP"
    # Create static IP configuration file for first-boot script
    STATIC_IP_CONFIG="$MOUNT_POINT/static-ip-config.txt"
    cat > "$STATIC_IP_CONFIG" << EOF
STATIC_IP=$ETH_STATIC_IP
GATEWAY=$ETH_GATEWAY
NETMASK=$ETH_NETMASK
EOF
    echo "  Static IP: $ETH_STATIC_IP/$ETH_NETMASK"
    if [ -n "$ETH_GATEWAY" ]; then
        echo "  Gateway: $ETH_GATEWAY"
    fi
fi

# Sync before unmounting
sync

# Unmount boot partition temporarily to mount root partition
echo "Unmounting boot partition temporarily..."
umount "$MOUNT_POINT"

# Find and mount root partition to set up first-boot trigger + hostname
echo "Setting up first-boot script trigger..."
ROOT_PARTITION="${SD_DEVICE}2"
if [ ! -b "$ROOT_PARTITION" ]; then
    ROOT_PARTITION="${SD_DEVICE}p2"
fi

if [ ! -b "$ROOT_PARTITION" ]; then
    echo -e "${YELLOW}WARNING: Root partition not found, cannot set up first-boot trigger${NC}"
    echo "You may need to manually configure the first-boot script to run."
else
    # Mount root partition
    ROOT_MOUNT=$(mktemp -d)
    if mount "$ROOT_PARTITION" "$ROOT_MOUNT" 2>/dev/null; then
        # Configure WiFi country and connection profiles in the root filesystem.
        # This is critical on newer Raspberry Pi OS (NetworkManager) where boot/wpa_supplicant.conf
        # may not be honored and WiFi can be rfkill-blocked until the country is set.
        if [ -d "$ROOT_MOUNT/etc/default" ]; then
            cat > "$ROOT_MOUNT/etc/default/crda" << EOF
# Set regulatory domain for WiFi
REGDOMAIN=$WIFI_COUNTRY
EOF
        fi

        # Also seed wpa_supplicant config (used on some images / as a fallback).
        mkdir -p "$ROOT_MOUNT/etc/wpa_supplicant"
        cp "$WPA_CONF" "$ROOT_MOUNT/etc/wpa_supplicant/wpa_supplicant.conf" 2>/dev/null || true

        # Seed NetworkManager system connections if NetworkManager is present.
        NM_DIR="$ROOT_MOUNT/etc/NetworkManager/system-connections"
        if [ -d "$NM_DIR" ]; then
            # Primary WiFi profile
            NM_WIFI1="$NM_DIR/rats-wifi-1.nmconnection"
            cat > "$NM_WIFI1" << EOF
[connection]
id=rats-wifi-1
type=wifi
interface-name=wlan0
autoconnect=true
autoconnect-priority=10

[wifi]
mode=infrastructure
ssid=$WIFI_SSID1

[wifi-security]
key-mgmt=wpa-psk
psk=$WIFI_PASS1

[ipv4]
method=auto

[ipv6]
method=auto
EOF
            chmod 600 "$NM_WIFI1" 2>/dev/null || true

            # Optional secondary WiFi profile
            if [ -n "$WIFI_SSID2" ] && [ -n "$WIFI_PASS2" ]; then
                NM_WIFI2="$NM_DIR/rats-wifi-2.nmconnection"
                cat > "$NM_WIFI2" << EOF
[connection]
id=rats-wifi-2
type=wifi
interface-name=wlan0
autoconnect=true
autoconnect-priority=5

[wifi]
mode=infrastructure
ssid=$WIFI_SSID2

[wifi-security]
key-mgmt=wpa-psk
psk=$WIFI_PASS2

[ipv4]
method=auto

[ipv6]
method=auto
EOF
                chmod 600 "$NM_WIFI2" 2>/dev/null || true
            fi
        fi

        # Set hostname directly in the root filesystem (boot/hostname is not reliably honored on modern images)
        if [ -f "$ROOT_MOUNT/etc/hostname" ]; then
            echo "$HOSTNAME" > "$ROOT_MOUNT/etc/hostname"
        fi
        if [ -f "$ROOT_MOUNT/etc/hosts" ]; then
            # Remove old 127.0.1.1 hostname line and replace
            sed -i "/^127\.0\.1\.1[[:space:]]\+/d" "$ROOT_MOUNT/etc/hosts" 2>/dev/null || true
            echo -e "127.0.1.1\t$HOSTNAME" >> "$ROOT_MOUNT/etc/hosts"
        fi

        # Install a dedicated systemd oneshot service for first-boot.
        # This is more reliable than rc.local and works with both /boot and /boot/firmware layouts.
        FIRST_BOOT_SERVICE="$ROOT_MOUNT/etc/systemd/system/rats-first-boot.service"
        cat > "$FIRST_BOOT_SERVICE" << 'SERVICE_EOF'
[Unit]
Description=RATS first boot provisioning
After=network-online.target
Wants=network-online.target
ConditionPathExists=!/var/lib/rats/first-boot.done

[Service]
Type=oneshot
Environment=HOME=/root
Environment=XDG_CACHE_HOME=/root/.cache
Environment=GOCACHE=/root/.cache/go-build
ExecStart=/bin/bash -c 'for d in /boot/firmware /boot; do if [ -f "$d/rpi_first_boot.sh" ]; then exec /bin/bash "$d/rpi_first_boot.sh"; fi; done; echo "rpi_first_boot.sh not found in /boot or /boot/firmware"; exit 1'
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
SERVICE_EOF

        ENABLE_DIR="$ROOT_MOUNT/etc/systemd/system/multi-user.target.wants"
        mkdir -p "$ENABLE_DIR"
        if [ ! -L "$ENABLE_DIR/rats-first-boot.service" ]; then
            ln -s ../rats-first-boot.service "$ENABLE_DIR/rats-first-boot.service" 2>/dev/null || true
        fi
        echo "  Installed and enabled rats-first-boot.service"
        
        sync
        umount "$ROOT_MOUNT"
        rmdir "$ROOT_MOUNT"
        echo "  First-boot trigger configured successfully"
    else
        echo -e "${YELLOW}WARNING: Failed to mount root partition, cannot set up first-boot trigger${NC}"
        echo "You may need to manually configure the first-boot script to run."
    fi
fi

# Remount boot partition to verify everything is in place
echo "Remounting boot partition to verify configuration..."
if ! mount "$BOOT_PARTITION" "$MOUNT_POINT" 2>/dev/null; then
    mount -t vfat "$BOOT_PARTITION" "$MOUNT_POINT" || {
        echo -e "${YELLOW}WARNING: Could not remount boot partition${NC}"
    }
fi

# Final sync and unmount
sync
echo "Unmounting boot partition..."
umount "$MOUNT_POINT"
rmdir "$MOUNT_POINT"

echo -e "${GREEN}Image written successfully!${NC}"
echo ""
echo -e "${GREEN}Configuration applied:${NC}"
echo "  Hostname: $HOSTNAME"
echo "  WiFi networks configured"
echo "  SSH enabled"
echo "  First-boot script installed"
echo ""
echo -e "${YELLOW}Next steps:${NC}"
echo "1. Eject the SD card safely"
echo "2. Insert into Raspberry Pi and power on"
echo "3. The first-boot script will configure the system automatically"
echo "4. SSH into the Pi: ssh pi@$HOSTNAME.local (or use IP address)"
echo "5. Check service status: ssh pi@$HOSTNAME.local 'systemctl status rats-box-server'"
