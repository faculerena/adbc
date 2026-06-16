package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

// adbResult is the outcome of running an adb subcommand.
type adbResult struct {
	title  string
	output string
	failed bool
}

// runADB executes `adb args...` and combines stdout/stderr into the result.
func runADB(title string, args ...string) adbResult {
	cmd := exec.Command("adb", args...)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	res := adbResult{title: title, output: text}
	if err != nil {
		res.failed = true
		if text == "" {
			res.output = err.Error()
		}
	}
	return res
}

// adbConnect runs `adb connect host`.
func adbConnect(host string) adbResult {
	r := runADB("Connect "+host, "connect", host)
	// adb exits 0 even on failure; detect failure phrases in the output.
	if !r.failed && looksLikeFailure(r.output) {
		r.failed = true
	}
	return r
}

// adbDisconnect runs `adb disconnect host`.
func adbDisconnect(host string) adbResult {
	return runADB("Disconnect "+host, "disconnect", host)
}

// adbPair runs `adb pair host code`.
func adbPair(host, code string) adbResult {
	r := runADB("Pair "+host, "pair", host, code)
	if !r.failed && looksLikeFailure(r.output) {
		r.failed = true
	}
	return r
}

// startScrcpy launches `scrcpy -s serial` detached from the TUI's terminal, so
// the mirror window runs alongside adbc and keeps running if adbc exits. It
// does not block; the returned error only covers the launch itself.
func startScrcpy(serial string) error {
	if _, err := exec.LookPath("scrcpy"); err != nil {
		return fmt.Errorf("scrcpy not found in PATH")
	}
	cmd := exec.Command("scrcpy", "-s", serial)
	// Detach stdio (the TUI owns the terminal) and put scrcpy in its own
	// process group so terminal signals to adbc don't reach it.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reap when the mirror window is closed
	return nil
}

// connectedDevice is one entry from `adb devices`.
type connectedDevice struct {
	Serial string
	State  string // device, offline, unauthorized, ...
}

// adbDevices parses `adb devices` into a map keyed by serial.
func adbDevices() (map[string]connectedDevice, error) {
	cmd := exec.Command("adb", "devices")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return parseDevices(string(out)), nil
}

// parseDevices turns `adb devices` output into a map keyed by serial.
func parseDevices(out string) map[string]connectedDevice {
	result := make(map[string]connectedDevice)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		result[fields[0]] = connectedDevice{Serial: fields[0], State: fields[1]}
	}
	return result
}

func looksLikeFailure(out string) bool {
	low := strings.ToLower(out)
	for _, phrase := range []string{"failed", "cannot", "error", "refused", "unable", "no pairing"} {
		if strings.Contains(low, phrase) {
			return true
		}
	}
	return false
}

// stateForIP reports the connection state of any TCP/IP serial whose host
// part matches ip. Returns ("", false) if none is connected.
func stateForIP(connected map[string]connectedDevice, ip string) (string, bool) {
	if serial, ok := serialForIP(connected, ip); ok {
		return connected[serial].State, true
	}
	return "", false
}

// serialForIP returns the full connected serial (host:port) whose host part
// matches ip, e.g. "192.168.0.4:36409". Returns ("", false) if none.
func serialForIP(connected map[string]connectedDevice, ip string) (string, bool) {
	for serial := range connected {
		host := serial
		if i := strings.LastIndex(serial, ":"); i >= 0 {
			host = serial[:i]
		}
		if host == ip {
			return serial, true
		}
	}
	return "", false
}
