package main

import "testing"

func TestParseDevices(t *testing.T) {
	out := `List of devices attached
192.168.0.223:33223	device
192.168.0.4:36409	device
emulator-5554	offline
`
	got := parseDevices(out)
	if len(got) != 3 {
		t.Fatalf("expected 3 devices, got %d", len(got))
	}
	if got["192.168.0.223:33223"].State != "device" {
		t.Errorf("unexpected state for wifi device: %+v", got["192.168.0.223:33223"])
	}
	if got["emulator-5554"].State != "offline" {
		t.Errorf("unexpected state for emulator: %+v", got["emulator-5554"])
	}
}

func TestStateForIP(t *testing.T) {
	conn := parseDevices("List of devices attached\n192.168.0.223:33223\tdevice\n")
	if st, ok := stateForIP(conn, "192.168.0.223"); !ok || st != "device" {
		t.Errorf("expected connected device, got %q %v", st, ok)
	}
	if _, ok := stateForIP(conn, "10.0.0.1"); ok {
		t.Errorf("expected 10.0.0.1 to be offline")
	}
}

func TestIPPartAndHostFor(t *testing.T) {
	if got := ipPart("192.168.1.42:37123"); got != "192.168.1.42" {
		t.Errorf("ipPart = %q", got)
	}
	if got := ipPart("192.168.1.42"); got != "192.168.1.42" {
		t.Errorf("ipPart no-port = %q", got)
	}
	if got := hostFor("192.168.1.42", ""); got != "192.168.1.42:5555" {
		t.Errorf("hostFor default = %q", got)
	}
	if got := hostFor("192.168.1.42", "5037"); got != "192.168.1.42:5037" {
		t.Errorf("hostFor = %q", got)
	}
}

func TestLooksLikeFailure(t *testing.T) {
	cases := map[string]bool{
		"connected to 192.168.0.4:5555":      false,
		"already connected to 192.168.0.4":   false,
		"failed to connect to '10.0.0.1'":    true,
		"cannot connect to 10.0.0.1: refused": true,
		"Successfully paired":                false,
	}
	for in, want := range cases {
		if got := looksLikeFailure(in); got != want {
			t.Errorf("looksLikeFailure(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestConfigUpsertRemove(t *testing.T) {
	c := &Config{}
	c.Upsert(Device{Name: "Pixel", IP: "192.168.0.4", Port: "5555"})
	c.Upsert(Device{Name: "Pixel renamed", IP: "192.168.0.4", Port: "5556"})
	if len(c.Devices) != 1 {
		t.Fatalf("upsert by IP should replace, got %d devices", len(c.Devices))
	}
	if c.Devices[0].Port != "5556" {
		t.Errorf("expected updated port, got %q", c.Devices[0].Port)
	}
	c.Upsert(Device{Name: "Tablet", IP: "192.168.0.9", Port: "5555"})
	c.Remove(c.indexByIP("192.168.0.4"))
	if len(c.Devices) != 1 || c.Devices[0].IP != "192.168.0.9" {
		t.Errorf("remove failed: %+v", c.Devices)
	}
}
