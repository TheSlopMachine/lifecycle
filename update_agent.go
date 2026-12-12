package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/process"
	"github.com/TheSlopMachine/lifecycle/text"
)

// Files of the update agent in its runtime directory.
const (
	updateAgentLockFile = "agent.lock"
	updateResultFile    = "result.json"
)

// updateRequestInterval paces the check for an update request.
const updateRequestInterval = time.Second

// newUpdateAgentCommand runs the update agent of a package service. The
// service runs as an unprivileged user and cannot upgrade its package. It
// asks with an empty request file in its state directory. The agent runs as
// root under its own service, removes the request, updates and runs the
// installed binary in its own process.
func newUpdateAgentCommand(_ *Program) *cobra.Command {
	command := &cobra.Command{
		Use:    packaging.UpdaterArguments[0],
		Short:  text.T("lifecycle.agent.short"),
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return runUpdateAgent(command.Context(), ContextOf(command))
		},
	}
	annotate(command, annotationRoot, rootAgent)
	// The agent never writes the configuration file: root would own the
	// backup of a migration. The update migrates it as its owner.
	annotatePreparation(command, PrepareLenient)
	return command
}

func runUpdateAgent(ctx context.Context, current *Context) error {
	service, err := current.Supervisor()
	if err != nil {
		return err
	}
	if service == nil {
		target := current.Name
		if current.Configuration != nil {
			target = current.Configuration.Path
		}
		return errors.New(text.T("lifecycle.agent.no_service", target))
	}
	directory, err := updateRuntimeDirectory(current.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", directory, err)
	}
	// The service user probes the lock, so it may read it.
	lockPath := filepath.Join(directory, updateAgentLockFile)
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDONLY, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", lockPath, err)
	}
	if err := errors.Join(lockFile.Chmod(0o644), lockFile.Close()); err != nil {
		return fmt.Errorf("create %s: %w", lockPath, err)
	}
	lock, err := instance.Acquire(lockPath, instance.Info{
		Mode:       instance.ModeUpdateAgent,
		Executable: current.Installation.Executable,
		Version:    current.Build.Version,
	})
	if err != nil {
		return err
	}
	defer lock.Release()
	request, err := updateRequestPath(current)
	if err != nil {
		return err
	}
	ctx, stop, err := process.ShutdownContext(ctx, current.Name+"-updater")
	if err != nil {
		return err
	}
	defer stop()
	replaced, err := binaryReplaced(current.Installation.Executable)
	if err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.agent.waiting", request))
	restart, err := awaitUpdateRequest(ctx, request, updateRequestInterval, func() (bool, error) {
		changed, err := replaced()
		if changed {
			fmt.Fprintln(current.Output, text.T("lifecycle.agent.replaced"))
		}
		return changed, err
	}, func() error {
		fmt.Fprintln(current.Output, text.T("lifecycle.agent.requested"))
		report, err := runUpdate(ctx, current, updateOptions{})
		if err != nil {
			fmt.Fprintln(current.Errors, err)
		}
		return writeUpdateResult(filepath.Join(directory, updateResultFile), report, err)
	})
	if err != nil || !restart {
		return err
	}
	// The installed binary takes over this process. A restart by the
	// supervisor would leave the agent absent for its restart delay, and
	// the server would report it missing.
	stop()
	if err := lock.Release(); err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.agent.restart", current.Installation.Executable))
	return process.Replace(current.Installation.Executable)
}

// awaitUpdateRequest checks for the request file every interval. It removes
// a request before it runs update, so a failed update never runs again by
// itself. It reports a restart after one update or when replaced reports a
// new binary, and returns without one when ctx ends.
func awaitUpdateRequest(ctx context.Context, request string, interval time.Duration, replaced func() (bool, error), update func() error) (restart bool, err error) {
	for {
		_, err := os.Lstat(request)
		switch {
		case err == nil:
			if err := os.Remove(request); err != nil {
				return false, fmt.Errorf("remove %s: %w", request, err)
			}
			return true, update()
		case !errors.Is(err, os.ErrNotExist):
			return false, fmt.Errorf("inspect %s: %w", request, err)
		}
		if changed, err := replaced(); err != nil || changed {
			return changed, err
		}
		select {
		case <-ctx.Done():
			return false, nil
		case <-time.After(interval):
		}
	}
}

// binaryReplaced watches the binary of the agent. The returned check reports
// whether a package upgrade outside the agent replaced it: the agent then
// exits, and its service manager starts the new binary. A missing file is
// not a replacement: an upgrade renames the new binary into place, and a
// removal stops the agent first.
func binaryReplaced(executable string) (func() (bool, error), error) {
	started, err := os.Stat(executable)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", executable, err)
	}
	return func() (bool, error) {
		current, err := os.Stat(executable)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return false, nil
		case err != nil:
			return false, fmt.Errorf("inspect %s: %w", executable, err)
		}
		return !os.SameFile(started, current), nil
	}, nil
}

// updateRequestPath returns the file that asks the update agent for an
// update. The service user writes it; root only removes it.
func updateRequestPath(current *Context) (string, error) {
	return current.Layout().File(directories.State, current.Name+".update-request")
}

// requestUpdate asks the update agent for an update.
func requestUpdate(current *Context) error {
	request, err := updateRequestPath(current)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(request, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", request, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("create %s: %w", request, err)
	}
	return nil
}

// updateAgentRuns reports whether the update agent holds its lock.
func updateAgentRuns(current *Context) (bool, error) {
	directory, err := updateRuntimeDirectory(current.Name)
	if err != nil {
		return false, err
	}
	_, held, err := instance.Probe(filepath.Join(directory, updateAgentLockFile))
	return held, err
}
