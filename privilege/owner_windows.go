//go:build windows

package privilege

import "os/exec"

// RunAsOwner has nothing to do on Windows: packages install no service
// there, so no file belongs to a service account.
func RunAsOwner(path string) error {
	return nil
}

// CommandAsOwner has nothing to do on Windows, for the reason of RunAsOwner.
func CommandAsOwner(command *exec.Cmd, path string) error {
	return nil
}
