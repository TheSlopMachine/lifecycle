// Package directories resolves where a program keeps its files. A user
// install follows the XDG layout on every OS: the XDG variable when set,
// else the same home-relative directory. A package install uses the system
// directories of packaging. The development profile keeps its files apart
// from production ones.
package directories

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/TheSlopMachine/lifecycle/packaging"
)

// Scope names which instance a command acts on.
type Scope string

const (
	// ScopeUser is an instance of one user, with its files in the home
	// directory.
	ScopeUser Scope = "user"
	// ScopeSystem is the instance of a package install, run by the package
	// service.
	ScopeSystem Scope = "system"
)

// Profile separates development files from production files on one
// machine.
type Profile string

const (
	ProfileProduction  Profile = "production"
	ProfileDevelopment Profile = "development"
)

// ParseProfile reads a profile name.
func ParseProfile(name string) (Profile, error) {
	switch profile := Profile(strings.ToLower(strings.TrimSpace(name))); profile {
	case ProfileProduction, ProfileDevelopment:
		return profile, nil
	}
	return "", fmt.Errorf("unknown profile %q: want %s or %s", name, ProfileProduction, ProfileDevelopment)
}

// Base names one directory of the layout.
type Base int

const (
	Configuration Base = iota
	Data
	State
	Cache
)

func (base Base) String() string {
	switch base {
	case Configuration:
		return "configuration"
	case Data:
		return "data"
	case State:
		return "state"
	case Cache:
		return "cache"
	}
	return fmt.Sprintf("base(%d)", int(base))
}

// Sentinel errors. Match with errors.Is.
var (
	// ErrNoSystemDirectories reports an OS where packages define no
	// system directories.
	ErrNoSystemDirectories = errors.New("no system directories on this operating system")
	// ErrParentMissing reports a missing parent outside the program's
	// directories: those are never created implicitly.
	ErrParentMissing = errors.New("parent directory missing")
)

// developmentMarker goes before the extension of every development file.
const developmentMarker = ".dev"

// Layout is the set of directories of one program instance.
type Layout struct {
	Name    string
	Scope   Scope
	Profile Profile
	// Root is the file system root of the system directories. Empty means
	// the real root.
	Root string
	// OperatingSystem selects the system directories. Empty means the
	// running one.
	OperatingSystem string
}

// Directory returns the directory of base.
func (layout Layout) Directory(base Base) (string, error) {
	if layout.Scope == ScopeSystem {
		return layout.systemDirectory(base)
	}
	return layout.userDirectory(base)
}

// File returns the default path of a file in base. In the development
// profile, a file in the data, state or cache directory carries ".dev"
// before its extension: "app.sqlite3" becomes "app.dev.sqlite3". Files in
// the configuration directory keep their name in every profile.
func (layout Layout) File(base Base, name string) (string, error) {
	directory, err := layout.Directory(base)
	if err != nil {
		return "", err
	}
	if layout.Profile == ProfileDevelopment && base != Configuration {
		extension := filepath.Ext(name)
		name = strings.TrimSuffix(name, extension) + developmentMarker + extension
	}
	return filepath.Join(directory, name), nil
}

// ConfigurationFile returns the configuration file: ".env", or ".env.dev"
// in the development profile.
func (layout Layout) ConfigurationFile() (string, error) {
	directory, err := layout.Directory(Configuration)
	if err != nil {
		return "", err
	}
	name := packaging.ConfigurationFileName
	if layout.Profile == ProfileDevelopment {
		name += developmentMarker
	}
	return filepath.Join(directory, name), nil
}

// With returns the layout with another scope.
func (layout Layout) With(scope Scope) Layout {
	layout.Scope = scope
	return layout
}

func (layout Layout) operatingSystem() string {
	if layout.OperatingSystem != "" {
		return layout.OperatingSystem
	}
	return runtime.GOOS
}

func (layout Layout) systemDirectory(base Base) (string, error) {
	system, found := packaging.SystemDirectoriesFor(layout.Name, layout.operatingSystem())
	if !found {
		return "", fmt.Errorf("%s: %w", layout.operatingSystem(), ErrNoSystemDirectories)
	}
	var directory string
	switch base {
	case Configuration:
		directory = system.Configuration
	case Data, State:
		directory = system.State
	case Cache:
		directory = system.Cache
	default:
		return "", fmt.Errorf("unknown directory %s", base)
	}
	root := layout.Root
	if root == "" {
		root = string(filepath.Separator)
	}
	return filepath.Join(root, filepath.FromSlash(directory)), nil
}

func (layout Layout) userDirectory(base Base) (string, error) {
	variable, fallback, err := userBase(base)
	if err != nil {
		return "", err
	}
	directory, err := baseDirectory(variable, fallback)
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, layout.Name), nil
}

func userBase(base Base) (variable, fallback string, err error) {
	switch base {
	case Configuration:
		return "XDG_CONFIG_HOME", ".config", nil
	case Data:
		return "XDG_DATA_HOME", filepath.Join(".local", "share"), nil
	case State:
		return "XDG_STATE_HOME", filepath.Join(".local", "state"), nil
	case Cache:
		return "XDG_CACHE_HOME", ".cache", nil
	}
	return "", "", fmt.Errorf("unknown directory %s", base)
}

// baseDirectory resolves one XDG base: the variable when set, else the
// home-relative fallback.
func baseDirectory(variable, fallback string) (string, error) {
	if value := strings.TrimSpace(os.Getenv(variable)); value != "" {
		expanded, err := ExpandPath(value)
		if err != nil {
			return "", fmt.Errorf("invalid %s: %w", variable, err)
		}
		if expanded == "" {
			return "", fmt.Errorf("invalid %s: %w", variable, ErrHomeDirectoryUnresolvable)
		}
		return expanded, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("resolve home directory for %s: %w", variable, ErrHomeDirectoryUnresolvable)
	}
	return filepath.Join(home, fallback), nil
}

// Managed reports whether path sits inside one of the program's own
// directories: the user ones, both XDG-resolved and home-relative, and the
// system ones. Unresolvable directories do not count.
func (layout Layout) Managed(path string) bool {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned == "" || cleaned == "." {
		return false
	}
	for _, directory := range layout.managedDirectories() {
		if within(cleaned, directory) {
			return true
		}
	}
	return false
}

func (layout Layout) managedDirectories() []string {
	var directories []string
	for _, base := range []Base{Configuration, Data, State, Cache} {
		for _, scope := range []Scope{ScopeUser, ScopeSystem} {
			if directory, err := layout.With(scope).Directory(base); err == nil {
				directories = append(directories, directory)
			}
		}
		_, fallback, _ := userBase(base)
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			directories = append(directories, filepath.Join(home, fallback, layout.Name))
		}
	}
	return directories
}

// EnsureParentDirectory creates the parent of path when it is missing and
// one of the program's directories. A missing parent elsewhere returns
// ErrParentMissing: custom locations never gain directories implicitly.
func (layout Layout) EnsureParentDirectory(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil
	}
	parent := filepath.Dir(filepath.Clean(trimmed))
	if parent == "." || parent == "" {
		return nil
	}
	if information, err := os.Stat(parent); err == nil {
		if information.IsDir() {
			return nil
		}
		return fmt.Errorf("parent path %s is not a directory: %w", parent, ErrParentMissing)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect parent directory %s: %w", parent, err)
	}
	if !layout.Managed(parent) {
		return fmt.Errorf("parent directory %s does not exist: %w", parent, ErrParentMissing)
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create parent directory %s: %w", parent, err)
	}
	return nil
}

// within reports whether candidate equals directory or lives below it.
// Comparison ignores case to cover Windows paths.
func within(candidate, directory string) bool {
	cleanedCandidate := filepath.Clean(candidate)
	cleanedDirectory := filepath.Clean(directory)
	if strings.EqualFold(cleanedCandidate, cleanedDirectory) {
		return true
	}
	prefix := cleanedDirectory
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return len(cleanedCandidate) > len(prefix) && strings.EqualFold(cleanedCandidate[:len(prefix)], prefix)
}
