// Package privilege moves between root and the account that owns the
// configuration of an instance.
package privilege

import (
	"errors"
	"os"
)

// ErrNoElevationTool reports a system without sudo and doas.
var ErrNoElevationTool = errors.New("neither sudo nor doas is installed")

// IsRoot reports whether the process runs as root. It is false on Windows.
func IsRoot() bool {
	return os.Geteuid() == 0
}

// Elevation returns the command prefix that runs a command as root: sudo,
// else doas.
func Elevation(lookPath func(string) (string, error)) ([]string, error) {
	for _, tool := range []string{"sudo", "doas"} {
		if _, err := lookPath(tool); err == nil {
			return []string{tool}, nil
		}
	}
	return nil, ErrNoElevationTool
}
