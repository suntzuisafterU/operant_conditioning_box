package config

import (
	"os"
	"testing"
)

func TestGetMACAddress(t *testing.T) {
	// Test with non-existent interface
	_, err := GetMACAddress("nonexistent_interface_xyz")
	if err == nil {
		t.Error("expected error for non-existent interface")
	}

	// Test with empty interface should use default
	// This will only work on Linux with eth0
	if _, err := os.Stat("/sys/class/net/eth0/address"); err == nil {
		mac, err := GetMACAddress("")
		if err != nil {
			t.Errorf("failed to get MAC for default interface: %v", err)
		}
		if mac == "" {
			t.Error("expected non-empty MAC address")
		}
		if len(mac) != 17 {
			t.Errorf("expected MAC length 17, got %d: %s", len(mac), mac)
		}
	}

	// Test with lo interface (loopback should exist on Linux)
	if _, err := os.Stat("/sys/class/net/lo/address"); err == nil {
		mac, err := GetMACAddress("lo")
		if err != nil {
			t.Errorf("failed to get MAC for lo: %v", err)
		}
		if mac == "" {
			t.Error("expected non-empty MAC for loopback")
		}
	}
}

func TestGetIdentity(t *testing.T) {
	// Test with non-existent interface
	_, err := GetIdentity("nonexistent_xyz")
	if err == nil {
		t.Error("expected error for non-existent interface")
	}

	// Test with valid interface (if eth0 exists)
	if _, err := os.Stat("/sys/class/net/eth0/address"); err == nil {
		identity, err := GetIdentity("eth0")
		if err != nil {
			t.Errorf("expected no error, got: %v", err)
		}
		if identity.MAC == "" {
			t.Error("expected non-empty MAC")
		}
		// Name is the OS hostname, always populated unless os.Hostname fails.
		if identity.Name == "" {
			want, herr := os.Hostname()
			if herr == nil && want != "" {
				t.Errorf("expected hostname in identity.Name, got empty")
			}
		}
	}
}

func TestFlashLEDs(t *testing.T) {
	if err := FlashLEDs(1.0); err != nil {
		t.Errorf("expected no error from placeholder FlashLEDs, got: %v", err)
	}
	if err := FlashLEDs(0.0); err != nil {
		t.Errorf("expected no error, got: %v", err)
	}
}

func TestErrorTypes(t *testing.T) {
	if ErrNoInterface.Error() == "" {
		t.Error("ErrNoInterface should have message")
	}
	if ErrEmptyMAC.Error() == "" {
		t.Error("ErrEmptyMAC should have message")
	}
}

func TestConstants(t *testing.T) {
	if DefaultInterface == "" {
		t.Error("DefaultInterface should not be empty")
	}
}

func TestResolveBoxLabelReturnsHostname(t *testing.T) {
	old := hostnameFunc
	hostnameFunc = func() (string, error) { return "boxA", nil }
	t.Cleanup(func() { hostnameFunc = old })

	if got := ResolveBoxLabel(); got != "boxA" {
		t.Errorf("got %q, want boxA", got)
	}
}

func TestResolveBoxLabelTrimsWhitespace(t *testing.T) {
	old := hostnameFunc
	hostnameFunc = func() (string, error) { return "  boxA  ", nil }
	t.Cleanup(func() { hostnameFunc = old })

	if got := ResolveBoxLabel(); got != "boxA" {
		t.Errorf("got %q, want boxA", got)
	}
}

func TestResolveBoxLabelEmptyOnHostnameError(t *testing.T) {
	old := hostnameFunc
	hostnameFunc = func() (string, error) { return "", os.ErrInvalid }
	t.Cleanup(func() { hostnameFunc = old })

	if got := ResolveBoxLabel(); got != "" {
		t.Errorf("got %q, want empty string on hostname error", got)
	}
}
