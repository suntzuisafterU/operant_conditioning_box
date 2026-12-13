// Package config handles box identity: MAC address and OS hostname.
//
// As of the rename-endpoint removal, the OS hostname is the *only*
// source of truth for "what is this box called". There is no JSON
// config file; renaming a box is done by SSH'ing in and running
// `sudo hostnamectl set-hostname`. The server is read-only on
// identity.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

var (
	ErrNoInterface = errors.New("network interface not found")
	ErrEmptyMAC    = errors.New("empty MAC address")
)

const (
	DefaultInterface = "eth0"
)

// Identity is the GET /identity response. Name is the OS hostname,
// always populated on a configured Pi. Empty string is returned only
// if os.Hostname() itself fails, which is essentially never.
type Identity struct {
	MAC  string `json:"mac"`
	Name string `json:"name"`
}

// hostnameFunc is the indirection used by ResolveBoxLabel and
// GetIdentity so tests can simulate a missing hostname without
// spawning a subprocess.
var hostnameFunc = os.Hostname

// GetMACAddress reads the MAC address from the specified network interface.
func GetMACAddress(iface string) (string, error) {
	if iface == "" {
		iface = DefaultInterface
	}

	path := fmt.Sprintf("/sys/class/net/%s/address", iface)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%w: %s at %s", ErrNoInterface, iface, path)
		}
		return "", fmt.Errorf("failed to read MAC address: %w", err)
	}

	mac := strings.TrimSpace(string(data))
	if mac == "" {
		return "", fmt.Errorf("%w for interface %s", ErrEmptyMAC, iface)
	}

	return mac, nil
}

// ResolveBoxLabel returns the OS hostname for use as the run-dir
// label. Returns empty string only if os.Hostname() fails.
func ResolveBoxLabel() string {
	h, err := hostnameFunc()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(h)
}

// GetIdentity returns the full box identity (MAC + hostname).
func GetIdentity(iface string) (*Identity, error) {
	mac, err := GetMACAddress(iface)
	if err != nil {
		return nil, err
	}
	return &Identity{
		MAC:  mac,
		Name: ResolveBoxLabel(),
	}, nil
}

// FlashLEDs flashes the house LEDs to help identify the box.
// Placeholder — actual GPIO control would need cgo or a GPIO library.
func FlashLEDs(durationSeconds float64) error {
	fmt.Printf("Flashing LEDs for %.1f seconds (placeholder)\n", durationSeconds)
	return nil
}
