#!/bin/bash
# Helper script to find Raspberry Pi on the network
# Usage: ./find_rpi.sh [hostname]

HOSTNAME="${1:-box-01}"
NETWORK=$(ip route | grep default | awk '{print $3}' | cut -d. -f1-3)

echo "=== Finding Raspberry Pi: $HOSTNAME ==="
echo "Your network: ${NETWORK}.0/24"
echo ""

# Method 1: Try mDNS
echo "1. Trying mDNS (.local domain)..."
if ping -c 1 -W 2 "${HOSTNAME}.local" >/dev/null 2>&1; then
    IP=$(getent hosts "${HOSTNAME}.local" | awk '{print $1}')
    echo "   ✓ Found via mDNS: ${HOSTNAME}.local -> $IP"
    echo ""
    echo "You can connect with:"
    echo "  ssh pi@${HOSTNAME}.local"
    echo "  ssh pi@$IP"
    exit 0
else
    echo "   ✗ mDNS not working (this is common)"
fi

# Method 2: Try ARP table
echo ""
echo "2. Checking ARP table for known Raspberry Pi MAC addresses..."
if command -v arp >/dev/null 2>&1; then
    # Raspberry Pi MAC addresses typically start with b8:27:eb, dc:a6:32, or e4:5f:01
    arp -a | grep -iE 'b8:27:eb|dc:a6:32|e4:5f:01' | while read line; do
        IP=$(echo "$line" | grep -oE '\([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+\)' | tr -d '()')
        MAC=$(echo "$line" | grep -oE '([0-9a-f]{2}:){5}[0-9a-f]{2}' | head -1)
        echo "   Found potential Pi: $IP (MAC: $MAC)"
    done
fi

# Method 3: Scan network (requires nmap)
echo ""
echo "3. Scanning network for SSH services..."
if command -v nmap >/dev/null 2>&1; then
    echo "   Scanning ${NETWORK}.0/24 for SSH (this may take 30-60 seconds)..."
    nmap -p 22 --open ${NETWORK}.0/24 2>/dev/null | grep -E 'Nmap scan report|^[0-9]' | while read line; do
        if [[ "$line" =~ ^Nmap\ scan\ report\ for\ (.*)$ ]]; then
            HOST="${BASH_REMATCH[1]}"
        elif [[ "$line" =~ ^22.*open ]]; then
            echo "   Found SSH on: $HOST"
            # Try to identify if it's a Raspberry Pi
            if timeout 2 ssh -o ConnectTimeout=1 -o StrictHostKeyChecking=no pi@"$HOST" 'uname -a' 2>/dev/null | grep -qi 'raspberry\|arm'; then
                echo "   ✓ This appears to be a Raspberry Pi!"
                echo ""
                echo "You can connect with:"
                echo "  ssh pi@$HOST"
                echo ""
                echo "To verify it's $HOSTNAME, run:"
                echo "  ssh pi@$HOST 'hostname'"
            fi
        fi
    done
else
    echo "   nmap not installed. Install with: sudo apt install nmap"
fi

# Method 4: Check router/DHCP
echo ""
echo "4. Alternative methods:"
echo "   - Check your router's DHCP client list for 'box-01' or 'raspberrypi'"
echo "   - Check router admin page (usually http://${NETWORK}.1)"
echo "   - If Pi is connected via USB/Ethernet, check: ip addr show"
echo ""

# Method 5: Manual connection
echo "5. If you know the IP address, try:"
echo "   ssh pi@<IP_ADDRESS>"
echo ""
echo "Common first-boot issues:"
echo "   - Pi may still be running first-boot script (check logs on Pi)"
echo "   - Pi may not have connected to WiFi yet"
echo "   - Pi may be on a different network"
echo "   - mDNS may not be enabled on Pi (install avahi-daemon)"
