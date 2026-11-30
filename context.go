package lifecycle

import (
	"context"
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/installation"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/supervisor"
)

// Context is what the framework learned before a command runs. Commands
// read it and never resolve configuration or probe the installation on
// their own.
type Context struct {
	Program      *Program
	Installation installation.Installation
	// Configuration is nil for commands that read no configuration:
	// version, help, completion.
	Configuration *configuration.Resolved
	Input         io.Reader
	Output        io.Writer
	Errors        io.Writer
}

type contextKey struct{}

// ContextOf returns the framework context of a running command.
func ContextOf(command *cobra.Command) *Context {
	found, ok := command.Context().Value(contextKey{}).(*Context)
	if !ok {
		panic("lifecycle: ContextOf outside a command that Execute runs")
	}
	return found
}

func withContext(parent context.Context, value *Context) context.Context {
	return context.WithValue(parent, contextKey{}, value)
}

// Values returns the resolved settings.
func (current *Context) Values() configuration.Values {
	return current.Configuration.Values
}

// Layout returns the directories of the instance.
func (current *Context) Layout() directories.Layout {
	return current.Configuration.Layout
}

// LockPath returns the instance lock file.
func (current *Context) LockPath() (string, error) {
	if hook := current.Program.Hooks.InstanceLock; hook != nil {
		return hook(current.Values()), nil
	}
	return current.Layout().File(directories.State, current.Program.Name+".lock")
}

// Instance reports whether a server holds the instance lock and who it is.
func (current *Context) Instance() (instance.Info, bool, error) {
	lockPath, err := current.LockPath()
	if err != nil {
		return instance.Info{}, false, err
	}
	return instance.Probe(lockPath)
}

// Supervisor returns the service manager of a package instance, or nil
// when the commands manage their own process: in user scope, and for a
// system file without an installed service.
func (current *Context) Supervisor() (supervisor.Supervisor, error) {
	if current.Configuration.Scope() != directories.ScopeSystem {
		return nil, nil
	}
	found, err := supervisor.Detect(supervisor.Request{
		Name:   current.Program.Name,
		Output: current.Output,
		Errors: current.Errors,
	})
	if errors.Is(err, supervisor.ErrNoService) {
		return nil, nil
	}
	return found, err
}
