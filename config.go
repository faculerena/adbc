package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Device is a saved Android device identified by its IP address.
type Device struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
	// Port is the default port used for `adb connect`. Pairing uses an
	// ephemeral port shown on the phone, so it is asked for each time.
	Port string `json:"port"`
}

// Config is the persisted list of saved devices.
type Config struct {
	Devices []Device `json:"devices"`

	path string
}

// configPath returns ~/.config/adbc/devices.json (respecting $XDG_CONFIG_HOME).
func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "adbc", "devices.json"), nil
}

// LoadConfig reads the saved devices, returning an empty config if none exists.
func LoadConfig() (*Config, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}
	cfg := &Config{path: path}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	cfg.path = path
	cfg.sort()
	return cfg, nil
}

// Save writes the config to disk, creating the directory if needed.
func (c *Config) Save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.path, data, 0o644)
}

func (c *Config) sort() {
	sort.SliceStable(c.Devices, func(i, j int) bool {
		return strings.ToLower(c.Devices[i].Name) < strings.ToLower(c.Devices[j].Name)
	})
}

// indexByIP returns the index of a device with the given IP, or -1.
func (c *Config) indexByIP(ip string) int {
	for i, d := range c.Devices {
		if d.IP == ip {
			return i
		}
	}
	return -1
}

// Upsert adds a new device or updates the existing one matching by IP.
func (c *Config) Upsert(d Device) {
	if i := c.indexByIP(d.IP); i >= 0 {
		c.Devices[i] = d
	} else {
		c.Devices = append(c.Devices, d)
	}
	c.sort()
}

// Remove deletes the device at index i.
func (c *Config) Remove(i int) {
	if i < 0 || i >= len(c.Devices) {
		return
	}
	c.Devices = append(c.Devices[:i], c.Devices[i+1:]...)
}
