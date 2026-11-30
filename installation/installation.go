// Package installation answers how the running binary arrived: a
// development build, a standalone binary, a package or a container image.
// Commands read the answer and never probe on their own.
package installation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/TheSlopMachine/lifecycle/packagemanager"
	"github.com/TheSlopMachine/lifecycle/version"
)

// Kind names how the binary arrived.
type Kind string

const (
	// KindContainer is a binary in a container image: the image owns it.
	KindContainer Kind = "container"
	// KindPackage is a binary that a package manager installed.
	KindPackage Kind = "package"
	// KindDevelopment is a build without a release version.
	KindDevelopment Kind = "development"
	// KindStandalone is a release binary placed by hand or by an install
	// script.
	KindStandalone Kind = "standalone"
)

// ErrConflict reports signals that contradict each other.
var ErrConflict = errors.New("conflicting installation signals")

// containerMarkers exist in Docker and Podman containers.
var containerMarkers = []string{"/.dockerenv", "/run/.containerenv"}

// Installation is the answer of Detect.
type Installation struct {
	Kind Kind
	// Executable is the running binary, with symbolic links resolved.
	Executable string
	// Manager is the package manager of a package install, else nil.
	Manager *packagemanager.Manager
}

// Request describes the running program.
type Request struct {
	Program      packagemanager.Program
	BuildVersion string
	// Executable is the binary to inspect. Empty means the running one.
	Executable string
	// Root is the file system root of the container markers. Empty means
	// the real root.
	Root string
}

// Detect answers how the binary arrived. The first match wins: container,
// package, development, standalone.
func Detect(request Request) (Installation, error) {
	executable := request.Executable
	if executable == "" {
		running, err := os.Executable()
		if err != nil {
			return Installation{}, fmt.Errorf("resolve the running binary: %w", err)
		}
		executable = running
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	result := Installation{Executable: executable}
	inContainer, err := containerized(request.Root)
	if err != nil {
		return Installation{}, err
	}
	if inContainer {
		result.Kind = KindContainer
		return result, nil
	}
	manager, err := packagemanager.InstalledBy(executable, request.Program)
	if err != nil {
		return Installation{}, err
	}
	_, versionErr := version.Parse(request.BuildVersion)
	switch {
	case manager != nil && versionErr != nil:
		return Installation{}, fmt.Errorf("%w: a %s package holds build %q, which has no release version", ErrConflict, manager.Name, request.BuildVersion)
	case manager != nil:
		result.Kind, result.Manager = KindPackage, manager
	case versionErr != nil:
		result.Kind = KindDevelopment
	default:
		result.Kind = KindStandalone
	}
	return result, nil
}

func containerized(root string) (bool, error) {
	if root == "" {
		root = string(filepath.Separator)
	}
	for _, marker := range containerMarkers {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(marker)))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("inspect %s: %w", marker, err)
		}
	}
	return false, nil
}
