// Package system detects the running distro and host.
package system

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// distroIDs maps os-release ID values to cdots distro names.
var distroIDs = map[string]string{
	"cachyos":   "cachyos",
	"fedora":    "fedora",
	"linuxmint": "mint",
}

// supported lists the distro names cdots supports.
const supported = "cachyos, fedora, mint"

// ParseOSRelease returns the cdots distro name for the given /etc/os-release content.
func ParseOSRelease(content string) (string, error) {
	for _, line := range strings.Split(content, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "ID=")
		if !ok {
			continue
		}
		id := strings.Trim(value, `"'`)
		if distro, ok := distroIDs[id]; ok {
			return distro, nil
		}
		return "", fmt.Errorf("unsupported distro %q (supported: %s)", id, supported)
	}
	return "", errors.New("os-release has no ID field")
}

// DetectDistro reads /etc/os-release and returns the cdots distro name.
func DetectDistro() (string, error) {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", fmt.Errorf("detect distro: %w", err)
	}
	return ParseOSRelease(string(data))
}

// Hostname returns the machine's hostname.
func Hostname() (string, error) {
	name, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("detect hostname: %w", err)
	}
	return name, nil
}
