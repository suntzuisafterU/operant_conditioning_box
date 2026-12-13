#!/bin/bash
# Batch Raspberry Pi Imaging Script
# Prompts for multiple devices and images them sequentially

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
IMAGE_SCRIPT="$SCRIPT_DIR/image_rpi.sh"

if [ ! -f "$IMAGE_SCRIPT" ]; then
    echo -e "${RED}ERROR: image_rpi.sh not found at $IMAGE_SCRIPT${NC}"
    exit 1
fi

echo -e "${BLUE}=== Batch Raspberry Pi Imaging ===${NC}"
echo ""
echo "This script will help you image multiple Raspberry Pi devices."
echo "You'll be prompted for each device's SD card and ID."
echo ""

# Array to store device mappings
declare -a DEVICES
declare -a DEVICE_IDS

# Function to get available block devices
list_block_devices() {
    lsblk -d -n -o NAME,SIZE,MODEL | grep -E "sd[a-z]|mmcblk[0-9]" | awk '{print "/dev/" $1 " (" $2 ")"}'
}

# Main loop
while true; do
    echo -e "${YELLOW}--- Device Configuration ---${NC}"
    
    # List available devices
    echo ""
    echo "Available block devices:"
    list_block_devices
    echo ""
    
    # Get device ID
    read -p "Enter device ID (e.g., 01, 02, or 'done' to finish): " device_id
    
    if [ "$device_id" = "done" ] || [ -z "$device_id" ]; then
        break
    fi
    
    # Get SD card device
    read -p "Enter SD card device path (e.g., /dev/sdb): " sd_device
    
    if [ -z "$sd_device" ]; then
        echo -e "${RED}ERROR: SD card device cannot be empty${NC}"
        continue
    fi
    
    # Validate device exists
    if [ ! -b "$sd_device" ]; then
        echo -e "${RED}ERROR: Device $sd_device does not exist or is not a block device${NC}"
        continue
    fi
    
    # Store mapping
    DEVICES+=("$sd_device")
    DEVICE_IDS+=("$device_id")
    
    echo -e "${GREEN}Added: Device ID $device_id -> $sd_device${NC}"
    echo ""
done

# Check if we have any devices
if [ ${#DEVICES[@]} -eq 0 ]; then
    echo -e "${YELLOW}No devices configured. Exiting.${NC}"
    exit 0
fi

# Summary
echo ""
echo -e "${BLUE}=== Imaging Summary ===${NC}"
for i in "${!DEVICES[@]}"; do
    echo "  Device ID ${DEVICE_IDS[$i]} -> ${DEVICES[$i]}"
done
echo ""

read -p "Proceed with imaging? (yes/no): " confirm
if [ "$confirm" != "yes" ]; then
    echo "Aborted."
    exit 0
fi

# Image each device
for i in "${!DEVICES[@]}"; do
    device="${DEVICES[$i]}"
    device_id="${DEVICE_IDS[$i]}"
    
    echo ""
    echo -e "${BLUE}========================================${NC}"
    echo -e "${BLUE}Imaging Device ID: $device_id${NC}"
    echo -e "${BLUE}SD Card: $device${NC}"
    echo -e "${BLUE}========================================${NC}"
    echo ""
    
    # Call the imaging script
    "$IMAGE_SCRIPT" "$device" "$device_id" || {
        echo -e "${RED}ERROR: Failed to image device $device_id on $device${NC}"
        read -p "Continue with next device? (yes/no): " continue_choice
        if [ "$continue_choice" != "yes" ]; then
            echo "Stopping batch imaging."
            exit 1
        fi
    }
    
    echo ""
    echo -e "${GREEN}Completed imaging for device $device_id${NC}"
    echo ""
    
    # Ask if user wants to continue
    if [ $i -lt $((${#DEVICES[@]} - 1)) ]; then
        read -p "Press Enter to continue to next device, or 'q' to quit: " next_choice
        if [ "$next_choice" = "q" ]; then
            echo "Stopping batch imaging."
            exit 0
        fi
    fi
done

echo ""
echo -e "${GREEN}=== Batch Imaging Complete ===${NC}"
echo "All devices have been imaged successfully!"
echo ""
echo -e "${YELLOW}Next steps:${NC}"
echo "1. Eject all SD cards safely"
echo "2. Insert each SD card into its corresponding Raspberry Pi"
echo "3. Power on all Pis"
echo "4. Wait for first-boot scripts to complete (check logs on each Pi)"
echo "5. Verify services are running: ssh pi@rats-box-XX.local 'systemctl status rats-box-server'"
