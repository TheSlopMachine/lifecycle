//go:build unix

package privilege

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// account is the owner of a file.
type account struct {
	name    string
	userID  int
	groupID int
	home    string
}

// ownerOf returns the owner of the file at path. Found is false for a file
// owned by root and for a missing file.
//
// A package gives the directory of its configuration file to the service
// user. A symbolic or hard link there could point root at any file, so a
// directory that another user may change admits only a regular file with
// one link.
func ownerOf(path string) (account, bool, error) {
	entry, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return account{}, false, nil
	}
	if err != nil {
		return account{}, false, fmt.Errorf("inspect %s: %w", path, err)
	}
	foreign, err := foreignDirectory(filepath.Dir(path))
	if err != nil {
		return account{}, false, err
	}
	if foreign && (!entry.Mode().IsRegular() || statusOf(entry).Nlink != 1) {
		return account{}, false, fmt.Errorf("%s is a link in a directory another user may change: root does not act on it", path)
	}
	information, err := os.Stat(path)
	if err != nil {
		return account{}, false, fmt.Errorf("inspect %s: %w", path, err)
	}
	status := statusOf(information)
	if status == nil {
		return account{}, false, fmt.Errorf("read the owner of %s", path)
	}
	if status.Uid == 0 {
		return account{}, false, nil
	}
	found, err := user.LookupId(strconv.FormatUint(uint64(status.Uid), 10))
	if err != nil {
		return account{}, false, fmt.Errorf("look up the owner of %s: %w", path, err)
	}
	groupID, err := strconv.Atoi(found.Gid)
	if err != nil {
		return account{}, false, fmt.Errorf("group of user %s: %w", found.Username, err)
	}
	return account{name: found.Username, userID: int(status.Uid), groupID: groupID, home: found.HomeDir}, true, nil
}

// foreignDirectory reports whether a user other than root may change the
// entries of directory.
func foreignDirectory(directory string) (bool, error) {
	information, err := os.Stat(directory)
	if err != nil {
		return false, fmt.Errorf("inspect %s: %w", directory, err)
	}
	status := statusOf(information)
	if status == nil {
		return false, fmt.Errorf("read the owner of %s", directory)
	}
	return status.Uid != 0 || information.Mode().Perm()&0o022 != 0, nil
}

// statusOf returns the system status of a file, or nil where the platform
// gives none.
func statusOf(information os.FileInfo) *syscall.Stat_t {
	status, _ := information.Sys().(*syscall.Stat_t)
	return status
}

// RunAsOwner makes root act as the owner of the file at path. A package
// install gives its configuration file to the service user. Files that
// root creates afterwards belong to that user, and the service can open
// them. A file owned by root, a missing file or a process that is not root
// changes nothing.
func RunAsOwner(path string) error {
	if !IsRoot() {
		return nil
	}
	owner, found, err := ownerOf(path)
	if err != nil || !found {
		return err
	}
	// The group goes first: after Setuid the process may no longer change it.
	if err := syscall.Setgroups([]int{owner.groupID}); err != nil {
		return fmt.Errorf("switch to user %s: %w", owner.name, err)
	}
	if err := syscall.Setgid(owner.groupID); err != nil {
		return fmt.Errorf("switch to user %s: %w", owner.name, err)
	}
	if err := syscall.Setuid(owner.userID); err != nil {
		return fmt.Errorf("switch to user %s: %w", owner.name, err)
	}
	return os.Setenv("HOME", owner.home)
}

// CommandAsOwner makes command run as the owner of the file at path, with
// the home directory of the owner. It changes nothing in the cases where
// RunAsOwner changes nothing. Root keeps its rights while the command runs
// with those of the owner.
func CommandAsOwner(command *exec.Cmd, path string) error {
	if !IsRoot() {
		return nil
	}
	owner, found, err := ownerOf(path)
	if err != nil || !found {
		return err
	}
	if command.SysProcAttr == nil {
		command.SysProcAttr = &syscall.SysProcAttr{}
	}
	command.SysProcAttr.Credential = &syscall.Credential{
		Uid:    uint32(owner.userID),
		Gid:    uint32(owner.groupID),
		Groups: []uint32{uint32(owner.groupID)},
	}
	environment := command.Env
	if environment == nil {
		environment = os.Environ()
	}
	environment = slices.DeleteFunc(slices.Clone(environment), func(variable string) bool {
		return strings.HasPrefix(variable, "HOME=")
	})
	command.Env = append(environment, "HOME="+owner.home)
	return nil
}
