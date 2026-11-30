//go:build windows

package configuration

import "os"

// copyOwner has nothing to do on Windows: a replaced file inherits the
// access rules of its directory.
func copyOwner(existing os.FileInfo, path string) error {
	return nil
}
