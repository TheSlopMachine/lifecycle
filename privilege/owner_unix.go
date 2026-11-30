//go:build unix

package privilege

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// RunAsOwner makes root act as the owner of the file at path. A package
// install gives its configuration file to the service user. Files that
// root creates afterwards belong to that user, and the service can open
// them. A file owned by root, a missing file or a process that is not root
// changes nothing.
func RunAsOwner(path string) error {
	if !IsRoot() {
		return nil
	}
	information, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	status, ok := information.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("read the owner of %s", path)
	}
	if status.Uid == 0 {
		return nil
	}
	account, err := user.LookupId(strconv.FormatUint(uint64(status.Uid), 10))
	if err != nil {
		return fmt.Errorf("look up the owner of %s: %w", path, err)
	}
	groupID, err := strconv.Atoi(account.Gid)
	if err != nil {
		return fmt.Errorf("group of user %s: %w", account.Username, err)
	}
	// The group goes first: after Setuid the process may no longer change it.
	if err := syscall.Setgroups([]int{groupID}); err != nil {
		return fmt.Errorf("switch to user %s: %w", account.Username, err)
	}
	if err := syscall.Setgid(groupID); err != nil {
		return fmt.Errorf("switch to user %s: %w", account.Username, err)
	}
	if err := syscall.Setuid(int(status.Uid)); err != nil {
		return fmt.Errorf("switch to user %s: %w", account.Username, err)
	}
	return os.Setenv("HOME", account.HomeDir)
}
