# Raspberry Pi Imaging Scripts

This directory contains scripts for automating the imaging and configuration of multiple Raspberry Pi devices for the RATS system.

## Setup

### 1. Configure Environment Variables

WiFi passwords (sensitive information) are stored in the `.env` file in the project root. Add the following to your `.env` file:

```bash
# WiFi passwords for Raspberry Pi imaging
WIFI_SSID_1=your_wifi_ssid_here
WIFI_PASSWORD_1=your_wifi_password_here
WIFI_SSID_2=your_second_wifi_ssid_here          # Optional
WIFI_PASSWORD_2=your_second_wifi_password_here  # Optional
PI_PASSWORD=changeme  # Set a secure password for your Pi

# Optional: GitHub token for cloning a private repo during first boot
# (recommended to use a fine-scoped token)
GITHUB_TOKEN=ghp_...
```

The environment variable names correspond to the `ssid_env` / `password_env` values in `rpi_imaging_config.yaml`.

### 2. Configure Repository URL

Edit `rpi_imaging_config.yaml` and update the `git.repository_url` field with your actual repository URL (if different from the default).

### 3. Install Dependencies

On your imaging laptop, install the required tools:

```bash
# Install Raspberry Pi Imager
sudo apt install rpi-imager

# Optional: Install yq for better YAML parsing
sudo apt install yq
```

## Usage

### Image a Single Device

```bash
./scripts/image_rpi.sh <sd_card_device> <device_id>
```

Example:
```bash
./scripts/image_rpi.sh /dev/sdb 01
```

This will:
- Write Raspberry Pi OS to the SD card
- Configure hostname (e.g., `box-01` based on config)
- Enable SSH
- Configure WiFi networks
- Set up first-boot script

### Image Multiple Devices

```bash
./scripts/image_multiple_rpis.sh
```

This interactive script will prompt you for:
- Device IDs (e.g., 01, 02, 03)
- SD card device paths (e.g., /dev/sdb, /dev/sdc)

It will then image each device sequentially.

## First Boot

After imaging, insert the SD card into a Raspberry Pi and power it on. The first-boot script (`rpi_first_boot.sh`) will automatically:

1. Enable GPIO and I2C
2. Update system packages
3. Install dependencies (python3-rpi.gpio, Go compiler, etc.)
4. Clone the RATS repository at the specified commit/tag
5. Build and install the Go box server
6. Create and enable the `rats-box-server` systemd service
7. Start the service

The first-boot script logs to `/var/log/rats-first-boot.log` for debugging.

### WiFi vs Ethernet (important)

- **WiFi is used for provisioning downloads** (apt, fetching Go, cloning the repo). The first-boot script waits for WiFi to be up and the default route before starting any downloads.
- **Ethernet static IP is “local-only” reachability** (e.g. `192.168.7.x`) and is configured **without** a default route so it won’t break WiFi internet access.
- **WiFi country is required**: newer Raspberry Pi OS images may rfkill-block WiFi until the regulatory domain is set. The imaging process sets `wifi.country` (default `US`) and the first-boot script enforces it.
- **Private GitHub repos**: set `git.token_env` in `rpi_imaging_config.yaml` (e.g. `"GITHUB_TOKEN"`) and add that token to `.env`. The first-boot script uses it non-interactively and deletes `rats-config.txt` immediately after reading it.

## Service Management

Once the Pi is configured, the Go box server runs as a systemd service:

```bash
# Check service status
systemctl status rats-box-server

# View service logs
journalctl -u rats-box-server -f

# Restart service
sudo systemctl restart rats-box-server

# Check if Go server binary is installed
which rats_server
/usr/local/bin/rats_server --help
```

## Configuration Files

- `rpi_imaging_config.yaml` - Main configuration file (hostname pattern, WiFi SSIDs, git repo, etc.)
- `.env` - Contains sensitive WiFi passwords (not committed to git)
- `rpi_first_boot.sh` - Script that runs on first boot to complete setup
- `rats-box-server.service` - Systemd service file for the Go box server

## Troubleshooting

### WiFi Not Connecting

- Check that WiFi passwords are correctly set in `.env`
- Verify the environment variable names match `password_env` in the config
- Check WiFi logs on the Pi: `journalctl -u wpa_supplicant`

### Service Not Starting

- Check first-boot log: `cat /var/log/rats-first-boot.log`
- Verify repository was cloned: `ls -la /home/pi/RATS`
- Verify Go server was built: `ls -la /usr/local/bin/rats_server`
- Check Go installation: `go version`
- Check service status: `systemctl status rats-box-server`
- View service logs: `journalctl -u rats-box-server`
- Test Go server manually: `/usr/local/bin/rats_server --help`

### SSH Access

- Default user: `pi`
- Default password: (set by Raspberry Pi OS, change on first login)
- If you're super lucky: Hostname: `box-XX.local` (where XX is the device ID)
- Find the IP address (recommended order):
  - Router/DHCP leases page:
    - Look for hostname `box-XX` or a device named “raspberrypi”.
  - From your laptop on the same LAN (Linux/macOS):
    - Try mDNS first: `ping -c 1 box-XX.local` (or `avahi-resolve -n box-XX.local` on Linux)
    - If you know the LAN subnet, scan for port 22:
      - `nmap -p 22 --open 192.168.1.0/24`
      - then `ssh pi@<found-ip>`
    - If you see the MAC address on the Pi label (or in your router), you can also:
      - `ip neigh | grep -i <mac-fragment>`
  - If you’re using the “imaging switch” Ethernet setup:
    - This repo configures a static IP of `192.168.7.(2 + device_id)` (e.g. `box-01` → `192.168.7.3`).
    - So you can usually just do: `ssh pi@192.168.7.3`
  - On the Pi itself (if you have a keyboard/HDMI):
    - `ip -4 addr` and look for the `wlan0`/`eth0` address.

## Security Notes

- The `.env` file contains sensitive credentials and is excluded from git
- Consider changing the default `pi` user password after first boot
- For production, consider using SSH keys instead of passwords
- The config file `rpi_imaging_config.yaml` is also excluded from git by default


---
# Developer Experience notes:
- It seems to take around 5 minutes for the box service to show up on my home internet connection. 
- DNS to .local just started working randomly on the last successful attempt. I'm super happy that it works, but wtf
- If you're iterating on this script, you'll find that you're going to offend whatever ssh security keeps track of remote hosts. Get used to running `ssh-keygen -f "/path/to/.ssh/known_hosts" -R "pi-ip-here"`

# Areas for future development
- It's nice that each pi can download its own shit
- But we're going to manually be flashing sd cards, so why not just download the repo + golang compiler on flashing machine once and burn into the image?
- Downloading go is the longest non-compile step in the RPi startup
