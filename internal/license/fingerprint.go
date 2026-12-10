package license

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

// Fingerprint identifies this computer to the server without sending the
// machine id itself: "mg:" + the first 32 hex digits of its SHA-256.
func Fingerprint() (string, error) {
	id, err := machineID()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(id))))
	return "mg:" + hex.EncodeToString(sum[:])[:32], nil
}

// DeviceName is the computer's name, shown in the user's account center.
func DeviceName() string {
	name, _ := os.Hostname()
	return name
}
