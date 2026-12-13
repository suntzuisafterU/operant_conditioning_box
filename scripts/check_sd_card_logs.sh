#!/bin/bash
# Helper script to check logs from Raspberry Pi SD card
# Usage: ./check_sd_card_logs.sh <sd_card_device>
# Example: ./check_sd_card_logs.sh /dev/sdb

if [ $# -lt 1 ]; then
    echo "Usage: $0 <sd_card_device>"
    echo "Example: $0 /dev/sdb"
    echo ""
    echo "This will mount the root filesystem and show logs."
    exit 1
fi

SD_DEVICE="$1"

# Check if device exists
if [ ! -b "$SD_DEVICE" ]; then
    echo "ERROR: Device $SD_DEVICE does not exist or is not a block device"
    exit 1
fi

# Find root filesystem partition (usually second partition)
ROOT_PARTITION="${SD_DEVICE}2"
if [ ! -b "$ROOT_PARTITION" ]; then
    ROOT_PARTITION="${SD_DEVICE}p2"
fi

if [ ! -b "$ROOT_PARTITION" ]; then
    echo "ERROR: Root filesystem partition not found at ${SD_DEVICE}2 or ${SD_DEVICE}p2"
    echo "Available partitions:"
    lsblk "$SD_DEVICE"
    exit 1
fi

# Create mount point
MOUNT_POINT=$(mktemp -d)
trap "sudo umount '$MOUNT_POINT' 2>/dev/null; rmdir '$MOUNT_POINT' 2>/dev/null" EXIT

echo "Mounting root filesystem from $ROOT_PARTITION..."
if ! sudo mount "$ROOT_PARTITION" "$MOUNT_POINT" 2>/dev/null; then
    echo "ERROR: Failed to mount root filesystem"
    echo "You may need to run with sudo or the filesystem may be corrupted"
    exit 1
fi

echo "Mounted at: $MOUNT_POINT"
echo ""

# Check for first-boot log
FIRST_BOOT_LOG="$MOUNT_POINT/var/log/rats-first-boot.log"
if [ -f "$FIRST_BOOT_LOG" ]; then
    echo "=== First-Boot Script Log ==="
    echo "File: /var/log/rats-first-boot.log"
    echo ""
    tail -50 "$FIRST_BOOT_LOG"
    echo ""
else
    echo "First-boot log not found (script may not have run yet)"
    echo ""
fi

# Check for system logs
echo "=== System Logs (last 30 lines) ==="
if [ -f "$MOUNT_POINT/var/log/syslog" ]; then
    echo "File: /var/log/syslog"
    tail -30 "$MOUNT_POINT/var/log/syslog"
elif [ -f "$MOUNT_POINT/var/log/messages" ]; then
    echo "File: /var/log/messages"
    tail -30 "$MOUNT_POINT/var/log/messages"
else
    echo "System log not found"
fi
echo ""

# Check for boot logs
if [ -f "$MOUNT_POINT/var/log/boot.log" ]; then
    echo "=== Boot Log ==="
    tail -30 "$MOUNT_POINT/var/log/boot.log"
    echo ""
fi

# Check network configuration
echo "=== Network Configuration ==="
if [ -f "$MOUNT_POINT/etc/dhcpcd.conf" ]; then
    echo "dhcpcd.conf (static IP config):"
    grep -A 10 "interface eth\|interface en" "$MOUNT_POINT/etc/dhcpcd.conf" | head -20
    echo ""
fi

# Check if first-boot script ran
if [ -f "$MOUNT_POINT/boot/rpi_first_boot.sh" ]; then
    echo "⚠️  First-boot script still exists in /boot (script may not have run yet)"
else
    echo "✓ First-boot script has been removed (script completed)"
fi
echo ""

echo "=== All log files in /var/log ==="
ls -lh "$MOUNT_POINT/var/log/" 2>/dev/null | head -20

echo ""
echo "To view full logs, check:"
echo "  First-boot: $FIRST_BOOT_LOG"
echo "  System: $MOUNT_POINT/var/log/syslog"
echo ""
echo "Unmounting..."
sudo umount "$MOUNT_POINT"
rmdir "$MOUNT_POINT"
