#!/bin/bash
# Find Raspberry Pi on Ethernet network
# Usage: ./find_pi_ethernet.sh

ETH_INTERFACE="enx9cebe8b16f63"
NETWORK="192.168.7.0/24"

echo "=== Finding Raspberry Pi on Ethernet Network ==="
echo "Interface: $ETH_INTERFACE"
echo "Network: $NETWORK"
echo ""

# Check if interface exists
if ! ip link show "$ETH_INTERFACE" >/dev/null 2>&1; then
    echo "ERROR: Ethernet interface $ETH_INTERFACE not found"
    echo "Available interfaces:"
    ip link show | grep -E "^[0-9]+:" | awk '{print $2}' | sed 's/:$//'
    exit 1
fi

echo "1. Checking ARP table for Raspberry Pi MAC addresses..."
echo "   (Raspberry Pi MACs typically start with: b8:27:eb, dc:a6:32, e4:5f:01)"
echo "   (This step is instant - just reading local ARP cache)"
echo ""

FOUND_IN_ARP=false
# Check ARP table for known Raspberry Pi MAC prefixes
# Use -n flag to skip hostname resolution (much faster)
# Skip header line and process entries
arp -n | tail -n +2 | while read line; do
    # Parse IP, MAC, and interface from arp -n output
    # Format: IP_ADDRESS  HWtype  HWaddress  Flags  Mask  Iface
    IP=$(echo "$line" | awk '{print $1}')
    MAC=$(echo "$line" | awk '{print $3}')
    INTERFACE=$(echo "$line" | awk '{print $NF}')
    
    # Only check entries on our Ethernet interface
    if [ "$INTERFACE" != "$ETH_INTERFACE" ]; then
        continue
    fi
    
    # Skip incomplete entries (MAC is 00:00:00:00:00:00 or empty)
    if [ "$MAC" = "00:00:00:00:00:00" ] || [ -z "$MAC" ] || [ "$MAC" = "(incomplete)" ]; then
        continue
    fi
    
    # Check if it has a known Pi MAC prefix
    if echo "$MAC" | grep -qiE "^b8:27:eb|^dc:a6:32|^e4:5f:01"; then
        FOUND_IN_ARP=true
        echo "   ✓ Found potential Pi: $IP (MAC: $MAC)"
        echo ""
        echo "   Testing connectivity..."
        if ping -c 1 -W 2 "$IP" >/dev/null 2>&1; then
            echo "   ✓ Pi is reachable at $IP"
            echo ""
            echo "   Testing SSH..."
            if timeout 3 ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$IP" 'echo "SSH OK"' 2>/dev/null | grep -q "SSH OK"; then
                echo "   ✓ SSH is working!"
                echo ""
                echo "=== FOUND PI ==="
                echo "IP Address: $IP"
                echo "Connect with: ssh pi@$IP"
                echo ""
                echo "Check first-boot status:"
                echo "  ssh pi@$IP 'tail -20 /var/log/rats-first-boot.log'"
                exit 0
            else
                echo "   ⏳ SSH not ready yet (Pi may still be booting)"
                echo ""
                echo "=== FOUND PI (but not ready) ==="
                echo "IP Address: $IP"
                echo "Wait a few minutes, then try: ssh pi@$IP"
                exit 0
            fi
        fi
    fi
done

# Also check for any entries on Ethernet interface (even incomplete ones)
ETH_ENTRIES=$(arp -n | grep "$ETH_INTERFACE" | grep -v "^Address" | wc -l)
if [ "$ETH_ENTRIES" -gt 0 ] && [ "$FOUND_IN_ARP" = false ]; then
    echo "   (Found $ETH_ENTRIES entry/entries on Ethernet, but no known Pi MAC addresses)"
    echo "   (Entries may be incomplete - Pi might still be booting)"
    # Show incomplete entries
    arp -n | grep "$ETH_INTERFACE" | grep -v "^Address" | while read line; do
        IP=$(echo "$line" | awk '{print $1}')
        MAC=$(echo "$line" | awk '{print $3}')
        if [ "$MAC" = "(incomplete)" ] || [ "$MAC" = "00:00:00:00:00:00" ]; then
            echo "   ? Incomplete entry: $IP (Pi may be at this address but not responding yet)"
        fi
    done
elif [ "$FOUND_IN_ARP" = false ]; then
    echo "   (No entries found on Ethernet interface - Pi may not be connected or booted yet)"
fi

echo ""
echo "2. Scanning network for SSH services..."
echo "   ⏳ This step takes 30-60 seconds (scanning entire subnet)..."
if command -v nmap >/dev/null 2>&1; then
    echo "   This may take 30-60 seconds..."
    nmap -p 22 --open "$NETWORK" 2>/dev/null | while IFS= read -r line; do
        if [[ "$line" =~ Nmap\ scan\ report\ for\ (.*)$ ]]; then
            HOST="${BASH_REMATCH[1]}"
            HOST_IP=$(echo "$HOST" | grep -oE '[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+' || echo "$HOST")
        elif [[ "$line" =~ ^22.*open ]]; then
            if [ -n "$HOST_IP" ] && [ "$HOST_IP" != "192.168.7.1" ]; then
                echo "   Found SSH on: $HOST_IP"
                echo ""
                echo "   Testing if it's a Raspberry Pi..."
                if timeout 3 ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$HOST_IP" 'uname -a' 2>/dev/null | grep -qi 'raspberry\|arm\|linux'; then
                    echo "   ✓ This is a Raspberry Pi!"
                    echo ""
                    echo "=== FOUND PI ==="
                    echo "IP Address: $HOST_IP"
                    echo "Connect with: ssh pi@$HOST_IP"
                    echo ""
                    HOSTNAME=$(ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$HOST_IP" 'hostname' 2>/dev/null)
                    if [ -n "$HOSTNAME" ]; then
                        echo "Hostname: $HOSTNAME"
                    fi
                    exit 0
                fi
            fi
        fi
    done
else
    echo "   nmap not installed. Install with: sudo apt install nmap"
fi

echo ""
echo "3. Trying common IP addresses..."
for ip in 192.168.7.{2..10}; do
    if ping -c 1 -W 1 "$ip" >/dev/null 2>&1; then
        echo "   Found device at $ip"
        if timeout 2 ssh -o ConnectTimeout=1 -o StrictHostKeyChecking=no pi@"$ip" 'echo "SSH OK"' 2>/dev/null | grep -q "SSH OK"; then
            echo "   ✓ SSH working at $ip"
            echo ""
            echo "=== FOUND PI ==="
            echo "IP Address: $ip"
            echo "Connect with: ssh pi@$ip"
            exit 0
        fi
    fi
done

echo ""
echo "=== Pi not found yet ==="
echo "Possible reasons:"
echo "  - Pi is still booting (wait 2-5 minutes)"
echo "  - Pi hasn't obtained IP via DHCP yet"
echo "  - Pi is on a different network/subnet"
echo ""
echo "Try again in a few minutes, or check:"
echo "  - Router/DHCP server for new clients"
echo "  - Physical connection (cable, switch)"
echo "  - Pi's power/status LED"
