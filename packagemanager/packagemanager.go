// Package packagemanager knows the package managers that install a
// program from TheSlopMachine/llm-packages and the commands that upgrade
// it.
package packagemanager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/privilege"
)

// ErrUnknownManager reports a package marker with a name this build does
// not know.
var ErrUnknownManager = errors.New("unknown package manager")

// Manager is the package manager that installed a program.
type Manager struct {
	// Name is the marker text, one of packaging.Managers.
	Name string
	// Commands upgrade the package, in order. They never prompt: each carries
	// the confirmation flag of its tool. Nix has none: a profile and a NixOS
	// configuration upgrade in different ways.
	Commands [][]string
	// Privileged reports commands that need root.
	Privileged bool
	// ReplacesRunning reports that the manager upgrades a program while it
	// runs. Scoop does not: it skips an app with a running process, and the
	// update command is one.
	ReplacesRunning bool
	// MovesBinary reports that the upgrade puts the binary in a new place:
	// Scoop, Homebrew and Nix keep one directory per version behind a link
	// or a shim in PATH. The other managers replace the file in place.
	MovesBinary bool
	// Environment holds variables the commands run with.
	Environment []string
}

// aptOptions keep a configuration file that both the administrator and the
// package changed, instead of asking on a terminal that may not exist.
var aptOptions = []string{"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"}

// Program names what a manager upgrades.
type Program struct {
	Name        string
	HomebrewTap string
}

// InstalledBy returns the manager named by the package marker next to
// executable, or nil for a binary installed by hand.
func InstalledBy(executable string, program Program) (*Manager, error) {
	marker := packaging.MarkerPath(executable, program.Name)
	content, err := os.ReadFile(marker)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", marker, err)
	}
	name := strings.TrimSpace(string(content))
	manager, err := Named(name, program, exec.LookPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", marker, err)
	}
	return manager, nil
}

// Named returns the manager that a marker names. lookPath finds the tool
// behind an rpm package: DNF or Zypper.
func Named(name string, program Program, lookPath func(string) (string, error)) (*Manager, error) {
	installed := func(tool string) bool {
		_, err := lookPath(tool)
		return err == nil
	}
	binary := program.Name
	switch name {
	case packaging.ManagerScoop:
		return &Manager{Name: name, Commands: [][]string{{"scoop", "update"}, {"scoop", "update", binary}}, MovesBinary: true}, nil
	case packaging.ManagerHomebrew:
		if program.HomebrewTap == "" {
			return &Manager{Name: name, ReplacesRunning: true, MovesBinary: true}, nil
		}
		return &Manager{Name: name, Commands: [][]string{{"brew", "upgrade", program.HomebrewTap + "/" + binary}}, ReplacesRunning: true, MovesBinary: true}, nil
	case packaging.ManagerNix:
		return &Manager{Name: name, MovesBinary: true}, nil
	case packaging.ManagerAPT:
		return &Manager{
			Name:            name,
			Commands:        [][]string{{"apt-get", "update"}, slices.Concat([]string{"apt-get", "install", "-y"}, aptOptions, []string{"--only-upgrade", binary})},
			Privileged:      true,
			ReplacesRunning: true,
			// needrestart would restart the update agent, and with it the
			// apt-get that the agent runs.
			Environment: []string{"DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_SUSPEND=1"},
		}, nil
	case packaging.ManagerDNFOrZypper:
		switch {
		case installed("dnf"):
			return &Manager{Name: name, Commands: [][]string{{"dnf", "upgrade", "-y", "--refresh", binary}}, Privileged: true, ReplacesRunning: true}, nil
		case installed("zypper"):
			return &Manager{Name: name, Commands: [][]string{{"zypper", "--non-interactive", "refresh"}, {"zypper", "--non-interactive", "update", binary}}, Privileged: true, ReplacesRunning: true}, nil
		}
		return nil, fmt.Errorf("package manager %q: neither dnf nor zypper is installed", name)
	case packaging.ManagerAPK:
		return &Manager{Name: name, Commands: [][]string{{"apk", "update"}, {"apk", "upgrade", binary}}, Privileged: true, ReplacesRunning: true}, nil
	case packaging.ManagerPkg:
		return &Manager{Name: name, Commands: [][]string{{"pkg", "update"}, {"pkg", "upgrade", "-y", binary}}, Privileged: true, ReplacesRunning: true}, nil
	}
	return nil, fmt.Errorf("%w %q", ErrUnknownManager, name)
}

// CommandLine renders the commands as one shell line.
func (manager Manager) CommandLine() string {
	lines := make([]string, len(manager.Commands))
	for i, command := range manager.Commands {
		lines[i] = strings.Join(command, " ")
	}
	return strings.Join(lines, " && ")
}

// Terminal is where the upgrade commands read and write.
type Terminal struct {
	Input  io.Reader
	Output io.Writer
	Errors io.Writer
}

// Upgrade runs the commands on the terminal. A privileged manager runs
// through sudo or doas unless the process is root. The environment passes
// through env, which sudo and doas do not reset.
func (manager Manager) Upgrade(ctx context.Context, terminal Terminal) error {
	var elevation []string
	if manager.Privileged && !privilege.IsRoot() {
		var err error
		if elevation, err = privilege.Elevation(exec.LookPath); err != nil {
			return fmt.Errorf("%w: run as root: %s", err, manager.CommandLine())
		}
	}
	return manager.upgrade(ctx, elevation, func(ctx context.Context, command []string) error {
		process := exec.CommandContext(ctx, command[0], command[1:]...)
		process.Stdin = terminal.Input
		process.Stdout = terminal.Output
		process.Stderr = terminal.Errors
		return process.Run()
	})
}

func (manager Manager) upgrade(ctx context.Context, elevation []string, run func(context.Context, []string) error) error {
	prefix := elevation
	if len(manager.Environment) > 0 {
		prefix = slices.Concat(elevation, []string{"env"}, manager.Environment)
	}
	for _, command := range manager.Commands {
		if err := run(ctx, slices.Concat(prefix, command)); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(command, " "), err)
		}
	}
	return nil
}
