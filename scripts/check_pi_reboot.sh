#!/bin/bash
# Check Pi status after reboot (first-boot already completed)
# Since first-boot completed, static IP should already be configured

EXPECTED_IP="192.168.7.3"
ETH_INTERFACE="enx9cebe8b16f63"

echo "=== Checking Pi Status (Post First-Boot) ==="
echo "Expected IP: $EXPECTED_IP"
echo ""

echo "1. Testing connectivity to expected IP..."
if ping -c 1 -W 2 "$EXPECTED_IP" >/dev/null 2>&1; then
    echo "   ✓ Pi is reachable at $EXPECTED_IP"
    echo ""
    echo "   Testing SSH..."
    if timeout 3 ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$EXPECTED_IP" 'echo "SSH OK"' 2>/dev/null | grep -q "SSH OK"; then
        echo "   ✓ SSH is working!"
        echo ""
        echo "=== PI IS ACCESSIBLE ==="
        echo "Connect with: ssh pi@$EXPECTED_IP"
        exit 0
    else
        echo "   ⏳ SSH not responding (Pi may still be booting)"
    fi
else
    echo "   ✗ Pi not responding at $EXPECTED_IP"
fi

echo ""
echo "2. Checking ARP table for Ethernet interface..."
ETH_ENTRIES=$(arp -n | grep "$ETH_INTERFACE" | grep -v "^Address")
if [ -n "$ETH_ENTRIES" ]; then
    echo "   Found entries on Ethernet:"
    echo "$ETH_ENTRIES"
else
    echo "   No ARP entries on Ethernet interface"
fi

echo ""
echo "3. Scanning for any devices on Ethernet network..."
if command -v nmap >/dev/null 2>&1; then
    echo "   Scanning 192.168.7.0/24 (this may take 30-60 seconds)..."
    nmap -sn 192.168.7.0/24 2>/dev/null | grep -E "Nmap scan report|MAC Address" | head -20
else
    echo "   nmap not installed. Trying ping scan..."
    for ip in 192.168.7.{2..10}; do
        if timeout 0.3 ping -c 1 -W 1 "$ip" >/dev/null 2>&1; then
            echo "   Found: $ip"
            arp -n "$ip" 2>/dev/null | head -1
        fi
    done
fi

echo ""
echo "=== Troubleshooting ==="
echo "If first-boot completed, the static IP should be configured."
echo "Possible issues:"
echo "  1. Pi is still booting (normal boot should take 1-2 minutes)"
echo "  2. Static IP config was lost/corrupted"
echo "  3. Network interface name changed (eth0 vs en*)"
echo "  4. dhcpcd service not running"
echo "  5. Hardware/connection issue"
echo ""
echo "Next steps:"
echo "  - Wait 2-3 more minutes for boot to complete"
echo "  - Check physical connections (power, Ethernet cable)"
echo "  - Try accessing via WiFi if configured"
echo "  - Check boot partition: sudo mount /dev/mmcblk0p1 /mnt && ls -la /mnt/"
