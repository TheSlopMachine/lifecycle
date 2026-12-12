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

// ErrNoServer reports an operation that requires the Server feature.
var ErrNoServer = errors.New("server feature is not enabled")

// Context is what the framework learned before a command runs. Commands
// read it and never resolve configuration or probe the installation on
// their own.
type Context struct {
	Program      *Program
	Name         string
	Build        Build
	Installation installation.Installation
	// Configuration is nil when the Configuration feature is not enabled or
	// for commands that read no configuration (version, help, completion).
	Configuration *configuration.Resolved
	Input         io.Reader
	Output        io.Writer
	Errors        io.Writer

	layout directories.Layout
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

// Values returns the resolved settings. It panics when called without
// resolved configuration.
func (current *Context) Values() configuration.Values {
	if current.Configuration == nil {
		panic("lifecycle: Values called without resolved configuration")
	}
	return current.Configuration.Values
}

// Layout returns the directories of the instance.
func (current *Context) Layout() directories.Layout {
	return current.layout
}

// LockPath returns the instance lock file.
func (current *Context) LockPath() (string, error) {
	if current.Program.server == nil {
		return "", ErrNoServer
	}
	if hook := current.Program.server.lockPath; hook != nil {
		return hook(current)
	}
	return current.Layout().File(directories.State, current.Name+".lock")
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
// when the commands manage their own process: without Daemon enabled, in
// user scope, and for a system file without an installed service.
func (current *Context) Supervisor() (supervisor.Supervisor, error) {
	if !current.Program.hasDaemon() || current.Layout().Scope != directories.ScopeSystem {
		return nil, nil
	}
	found, err := supervisor.Detect(supervisor.Request{
		Name:   current.Name,
		Output: current.Output,
		Errors: current.Errors,
	})
	if errors.Is(err, supervisor.ErrNoService) {
		return nil, nil
	}
	return found, err
}
