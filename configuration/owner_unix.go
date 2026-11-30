//go:build unix

package configuration

import (
	"fmt"
	"os"
	"syscall"
)

// copyOwner gives path the owner and group of existing. A package
// configuration belongs to the service user even when root rewrites it.
func copyOwner(existing os.FileInfo, path string) error {
	status, ok := existing.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("read the owner of %s", existing.Name())
	}
	if int(status.Uid) == os.Geteuid() && int(status.Gid) == os.Getegid() {
		return nil
	}
	if err := os.Chown(path, int(status.Uid), int(status.Gid)); err != nil {
		return fmt.Errorf("keep the owner of %s: %w", existing.Name(), err)
	}
	return nil
}
