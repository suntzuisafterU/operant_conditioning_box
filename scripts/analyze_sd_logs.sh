#!/bin/bash
# Analyze SD card logs - run with sudo or as root
# Usage: sudo ./analyze_sd_logs.sh /dev/mmcblk0

SD_DEVICE="${1:-/dev/mmcblk0}"
ROOT_PART="${SD_DEVICE}p2"
BOOT_PART="${SD_DEVICE}p1"
MOUNT_ROOT="/mnt/rpi-root"
MOUNT_BOOT="/mnt/rpi-boot"

# Check if running as root
if [ "$EUID" -ne 0 ]; then
    echo "ERROR: This script must be run as root (use sudo)"
    exit 1
fi

# Create mount points
mkdir -p "$MOUNT_ROOT" "$MOUNT_BOOT"

# Mount partitions
echo "Mounting partitions..."
echo "Checking filesystem type..."
FSTYPE=$(blkid -s TYPE -o value "$ROOT_PART" 2>/dev/null)
echo "Filesystem type: ${FSTYPE:-unknown}"

# Try mounting with detected filesystem type
if [ -n "$FSTYPE" ]; then
    echo "Attempting to mount as $FSTYPE..."
    mount -t "$FSTYPE" "$ROOT_PART" "$MOUNT_ROOT" 2>&1
    MOUNT_STATUS=$?
else
    echo "Attempting to mount (auto-detect filesystem)..."
    mount "$ROOT_PART" "$MOUNT_ROOT" 2>&1
    MOUNT_STATUS=$?
fi

if [ $MOUNT_STATUS -ne 0 ]; then
    echo ""
    echo "❌ Failed to mount root filesystem!"
    echo ""
    echo "Diagnostics:"
    echo "  Partition: $ROOT_PART"
    echo "  Filesystem: ${FSTYPE:-unknown}"
    echo ""
    echo "Possible issues:"
    echo "  1. Filesystem may be corrupted - try: sudo fsck $ROOT_PART"
    echo "  2. Filesystem may be in use (unmount first)"
    echo "  3. Wrong partition number"
    echo ""
    echo "Checking partition table:"
    fdisk -l "$SD_DEVICE" 2>/dev/null | grep -A 10 "Device\|$ROOT_PART"
    echo ""
    echo "Trying to read boot partition instead (FAT32, no mount needed for some files)..."
    exit 1
fi

mount "$BOOT_PART" "$MOUNT_BOOT" 2>/dev/null || {
    echo "Warning: Could not mount boot partition"
}

echo ""
echo "=========================================="
echo "RASPBERRY PI SD CARD LOG ANALYSIS"
echo "=========================================="
echo ""

# Check boot partition
echo "=== BOOT PARTITION FILES ==="
if [ -d "$MOUNT_BOOT" ]; then
    ls -la "$MOUNT_BOOT" | grep -E "static-ip|hostname|rats|rpi_first"
    echo ""
    if [ -f "$MOUNT_BOOT/static-ip-config.txt" ]; then
        echo "Static IP Config:"
        cat "$MOUNT_BOOT/static-ip-config.txt"
        echo ""
    fi
    if [ -f "$MOUNT_BOOT/hostname" ]; then
        echo "Hostname: $(cat "$MOUNT_BOOT/hostname")"
        echo ""
    fi
    if [ -f "$MOUNT_BOOT/rpi_first_boot.sh" ]; then
        echo "⚠️  First-boot script still exists (may not have run)"
    else
        echo "✓ First-boot script removed (has run)"
    fi
else
    echo "Boot partition not accessible"
fi
echo ""

# Check first-boot log
echo "=== FIRST-BOOT SCRIPT LOG ==="
if [ -f "$MOUNT_ROOT/var/log/rats-first-boot.log" ]; then
    echo "Log file exists. Showing last 100 lines:"
    echo ""
    tail -100 "$MOUNT_ROOT/var/log/rats-first-boot.log"
    echo ""
    echo "--- Full log size: $(wc -l < "$MOUNT_ROOT/var/log/rats-first-boot.log") lines ---"
else
    echo "❌ First-boot log NOT FOUND at /var/log/rats-first-boot.log"
    echo "This could mean:"
    echo "  - Script hasn't run yet"
    echo "  - Script failed before creating log"
    echo "  - Log was deleted"
fi
echo ""

# Check network configuration
echo "=== NETWORK CONFIGURATION ==="
if [ -f "$MOUNT_ROOT/etc/dhcpcd.conf" ]; then
    echo "dhcpcd.conf exists. Checking for static IP config:"
    STATIC_CONFIG=$(grep -A 5 "interface eth\|interface en" "$MOUNT_ROOT/etc/dhcpcd.conf")
    if [ -n "$STATIC_CONFIG" ]; then
        echo "$STATIC_CONFIG"
    else
        echo "❌ No static IP configuration found in dhcpcd.conf"
        echo "This means the static IP was NOT configured"
    fi
else
    echo "❌ dhcpcd.conf not found"
fi
echo ""

# Check system logs
echo "=== SYSTEM LOGS ==="
if [ -f "$MOUNT_ROOT/var/log/syslog" ]; then
    echo "Last 30 lines of syslog:"
    tail -30 "$MOUNT_ROOT/var/log/syslog"
elif [ -f "$MOUNT_ROOT/var/log/messages" ]; then
    echo "Last 30 lines of messages:"
    tail -30 "$MOUNT_ROOT/var/log/messages"
else
    echo "System logs not found"
fi
echo ""

# Check available log files
echo "=== AVAILABLE LOG FILES ==="
if [ -d "$MOUNT_ROOT/var/log" ]; then
    ls -lh "$MOUNT_ROOT/var/log/" | head -20
fi
echo ""

# Check if script is configured to run
echo "=== FIRST-BOOT SCRIPT STATUS ==="
if [ -f "$MOUNT_ROOT/etc/rc.local" ]; then
    if grep -q "rpi_first_boot" "$MOUNT_ROOT/etc/rc.local"; then
        echo "⚠️  Script still in rc.local"
        grep "rpi_first_boot" "$MOUNT_ROOT/etc/rc.local"
    else
        echo "✓ Script removed from rc.local"
    fi
fi

# Check systemd services
if [ -d "$MOUNT_ROOT/etc/systemd/system" ]; then
    if [ -f "$MOUNT_ROOT/etc/systemd/system/rats-box-server.service" ]; then
        echo "✓ rats-box-server service file exists"
    fi
fi
echo ""

# Summary
echo "=========================================="
echo "SUMMARY"
echo "=========================================="
if [ -f "$MOUNT_ROOT/var/log/rats-first-boot.log" ]; then
    LAST_LINE=$(tail -1 "$MOUNT_ROOT/var/log/rats-first-boot.log")
    echo "Last log entry: $LAST_LINE"
    
    if echo "$LAST_LINE" | grep -q "completed successfully"; then
        echo "✓ First-boot script completed"
    elif echo "$LAST_LINE" | grep -q "ERROR"; then
        echo "❌ First-boot script encountered an error"
    else
        echo "⚠️  First-boot script may still be running or incomplete"
    fi
else
    echo "❌ First-boot log not found - script may not have run"
fi

# Unmount
echo ""
echo "Unmounting..."
umount "$MOUNT_ROOT" 2>/dev/null
umount "$MOUNT_BOOT" 2>/dev/null
rmdir "$MOUNT_ROOT" "$MOUNT_BOOT" 2>/dev/null

echo "Done."
