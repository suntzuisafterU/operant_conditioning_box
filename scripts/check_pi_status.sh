#!/bin/bash
# Check Raspberry Pi status and first-boot progress
# Usage: ./check_pi_status.sh [hostname] [ip_address]

HOSTNAME="${1:-box-01}"
IP_ADDRESS="$2"

echo "=== Checking Raspberry Pi Status: $HOSTNAME ==="
echo ""

# Try to find IP if not provided
if [ -z "$IP_ADDRESS" ]; then
    echo "1. Looking for Pi on network..."
    
    # Try mDNS first
    if ping -c 1 -W 2 "${HOSTNAME}.local" >/dev/null 2>&1; then
        IP_ADDRESS=$(getent hosts "${HOSTNAME}.local" | awk '{print $1}')
        echo "   ✓ Found via mDNS: $IP_ADDRESS"
    else
        echo "   ✗ mDNS not responding (Pi may still be booting)"
        echo ""
        echo "   Trying to find Pi by scanning network..."
        
        # Try to find in ARP table
        NETWORK=$(ip route | grep default | awk '{print $3}' | cut -d. -f1-3)
        if command -v nmap >/dev/null 2>&1; then
            echo "   Scanning ${NETWORK}.0/24 for SSH (this may take 30-60 seconds)..."
            SCAN_RESULT=$(nmap -p 22 --open ${NETWORK}.0/24 2>/dev/null | grep -E 'Nmap scan report|^22.*open' | head -20)
            if [ -n "$SCAN_RESULT" ]; then
                echo "$SCAN_RESULT"
                echo ""
                echo "   Please provide the IP address manually:"
                echo "   ./check_pi_status.sh $HOSTNAME <IP_ADDRESS>"
                exit 0
            fi
        else
            echo "   Install nmap for network scanning: sudo apt install nmap"
            echo ""
            echo "   Or check your router's DHCP client list for the Pi's IP"
            echo "   Then run: ./check_pi_status.sh $HOSTNAME <IP_ADDRESS>"
            exit 0
        fi
    fi
fi

if [ -z "$IP_ADDRESS" ]; then
    echo "   Could not find Pi. It may still be booting or not connected to WiFi."
    echo ""
    echo "   Troubleshooting:"
    echo "   - Wait 2-5 minutes for WiFi connection"
    echo "   - Check router admin page for new DHCP clients"
    echo "   - Verify WiFi credentials in rpi_imaging_config.yaml"
    exit 1
fi

echo ""
echo "2. Testing connectivity to $IP_ADDRESS..."
if ping -c 1 -W 2 "$IP_ADDRESS" >/dev/null 2>&1; then
    echo "   ✓ Pi is reachable"
else
    echo "   ✗ Pi is not responding to ping"
    echo "   It may still be booting or not on the network"
    exit 1
fi

echo ""
echo "3. Checking SSH access..."
if timeout 3 ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$IP_ADDRESS" 'echo "SSH OK"' 2>/dev/null | grep -q "SSH OK"; then
    echo "   ✓ SSH is accessible"
    SSH_AVAILABLE=true
else
    echo "   ✗ SSH not accessible yet (Pi may still be booting)"
    SSH_AVAILABLE=false
fi

if [ "$SSH_AVAILABLE" = true ]; then
    echo ""
    echo "4. Checking first-boot script status..."
    
    # Check if first-boot script is still running
    FIRST_BOOT_RUNNING=$(ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$IP_ADDRESS" 'pgrep -f rpi_first_boot.sh' 2>/dev/null)
    
    if [ -n "$FIRST_BOOT_RUNNING" ]; then
        echo "   ⏳ First-boot script is STILL RUNNING (PID: $FIRST_BOOT_RUNNING)"
        echo ""
        echo "   Checking progress..."
        ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$IP_ADDRESS" "tail -20 /var/log/rats-first-boot.log 2>/dev/null || echo 'Log file not found yet'"
        echo ""
        echo "   This can take 10-30 minutes. Monitor with:"
        echo "   ssh pi@$IP_ADDRESS 'tail -f /var/log/rats-first-boot.log'"
    else
        # Check if first-boot completed
        if ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$IP_ADDRESS" 'test -f /var/log/rats-first-boot.log && tail -1 /var/log/rats-first-boot.log | grep -q "completed successfully"' 2>/dev/null; then
            echo "   ✓ First-boot script completed!"
        else
            echo "   ? First-boot script status unknown"
        fi
        
        echo ""
        echo "5. Checking service status..."
        ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$IP_ADDRESS" 'systemctl status rats-box-server --no-pager -l' 2>/dev/null || echo "   Service not found or not accessible"
        
        echo ""
        echo "6. System information:"
        ssh -o ConnectTimeout=2 -o StrictHostKeyChecking=no pi@"$IP_ADDRESS" 'echo "   Hostname: $(hostname)"; echo "   Uptime: $(uptime -p)"; echo "   IP: $(hostname -I | awk "{print \$1}")"' 2>/dev/null
    fi
    
    echo ""
    echo "=== Summary ==="
    echo "Pi is accessible at: $IP_ADDRESS"
    echo "Connect with: ssh pi@$IP_ADDRESS"
    if [ -n "$FIRST_BOOT_RUNNING" ]; then
        echo "Status: First-boot in progress (be patient!)"
    else
        echo "Status: First-boot completed (or not running)"
    fi
else
    echo ""
    echo "=== Summary ==="
    echo "Pi is on network at: $IP_ADDRESS"
    echo "SSH not ready yet - Pi is still booting"
    echo "Wait a few more minutes and try again"
fi
