// Package lifecycle is a framework for single-binary Go servers with a
// command line. A program declares its name, settings, configuration
// migrations and server in a Program and calls Execute. The framework
// gives it serve, daemon, config, status, update and version, detects how
// the binary was installed, migrates configuration files and speaks the
// language of the user.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/text"
)

// Build is the build stamp of the binary, set with -ldflags in main.
type Build struct {
	Version string
	Commit  string
	Time    string
}

// Command groups of the help output.
const (
	GroupRun       = "run"
	GroupConfigure = "configure"
	GroupMaintain  = "maintain"
)

// Command is a command of the program next to the framework ones.
type Command struct {
	// Group is GroupRun, GroupConfigure or GroupMaintain.
	Group string
	// New builds the command. It runs after the language is chosen, so its
	// help text can be translated. RunE reads ContextOf(command).
	New func() *cobra.Command
}

// Run is what Serve gets.
type Run struct {
	Context *Context
	Values  configuration.Values
	// Mode is foreground, or daemon when `daemon start` launched the server.
	Mode instance.Mode
	// Ready marks the instance ready and records the address it listens
	// on. `daemon start` returns once it is called.
	Ready func(address string) error
	// Updater reports and starts updates of the running server.
	Updater *Updater
}

// StatusRow is one line of `status`.
type StatusRow struct {
	Label string
	Value string
}

// Hooks let a program take part in framework commands.
type Hooks struct {
	// InstanceLock names the lock file of the instance. Default: the state
	// directory, file "<name>.lock".
	InstanceLock func(configuration.Values) string
	// BeforeUpdate runs after the server stops and before the binary or
	// the package changes. The returned lines are printed after a
	// successful update. An update that runs as root runs the hook as the
	// owner of the configuration file, in `update --before-update`.
	BeforeUpdate func(context.Context, *Context) ([]string, error)
	// Status adds rows to `status` while the server runs.
	Status func(context.Context, *Context, instance.Info) []StatusRow
}

// Program describes a program to the framework.
type Program struct {
	// Name is the binary name without extension and the root of every
	// derived name: directories, environment prefix, service names,
	// package marker, release assets.
	Name string
	// Summary is the text key of the one-line description in the help.
	Summary string
	// Repository is the GitHub "owner/name" that publishes releases.
	Repository string
	// HomebrewTap is the tap of the Homebrew formula, "owner/name".
	HomebrewTap string
	Build       Build
	Settings    *configuration.Schema
	Migrations  []configuration.Migration
	// Text is the catalog of the program's own keys.
	Text     text.Catalog
	Serve    func(context.Context, Run) error
	Commands []Command
	Hooks    Hooks
}

// Validate rejects a program the framework cannot run.
func (program *Program) Validate() error {
	if program.Name == "" || strings.ContainsAny(program.Name, `/\ .`) {
		return fmt.Errorf("program name %q must be a plain binary name", program.Name)
	}
	if owner, name, found := strings.Cut(program.Repository, "/"); !found || owner == "" || name == "" || strings.Contains(name, "/") {
		return fmt.Errorf("program repository %q must be owner/name", program.Repository)
	}
	if program.Serve == nil {
		return errors.New("program has no Serve function")
	}
	if program.Settings == nil {
		return errors.New("program has no settings schema: use configuration.NewSchema()")
	}
	if err := program.Settings.Validate(); err != nil {
		return err
	}
	if err := configuration.ValidateMigrations(program.Migrations); err != nil {
		return err
	}
	if program.Text != nil {
		if err := text.Verify(program.Text); err != nil {
			return err
		}
	}
	for _, command := range program.Commands {
		switch command.Group {
		case GroupRun, GroupConfigure, GroupMaintain:
		default:
			return fmt.Errorf("program command group %q must be run, configure or maintain", command.Group)
		}
		if command.New == nil {
			return errors.New("a program command has no New function")
		}
	}
	return nil
}

// prefix returns the environment prefix of the program.
func (program *Program) prefix() string {
	return configuration.Prefix(program.Name)
}
