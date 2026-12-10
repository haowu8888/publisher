//go:build !windows

package license

import (
	"os"
	"strings"
)

// machineID is the systemd machine id (Linux) for development builds.
func machineID() (string, error) {
	data, err := os.ReadFile("/etc/machine-id")
	return strings.TrimSpace(string(data)), err
}
