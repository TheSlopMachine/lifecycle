//go:build windows

package privilege

// RunAsOwner has nothing to do on Windows: packages install no service
// there, so no file belongs to a service account.
func RunAsOwner(path string) error {
	return nil
}
