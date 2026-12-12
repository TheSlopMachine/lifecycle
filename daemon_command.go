package lifecycle

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/daemon"
	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/supervisor"
	"github.com/TheSlopMachine/lifecycle/text"
)

// serviceWaitInterval paces the wait for a supervised server.
const serviceWaitInterval = 500 * time.Millisecond

func newDaemonCommand(program *Program) *cobra.Command {
	command := &cobra.Command{
		Use:     "daemon",
		Short:   text.T("lifecycle.daemon.short"),
		Long:    text.T("lifecycle.daemon.long", program.name),
		GroupID: GroupRun,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return command.Help()
		},
	}
	annotate(command, annotationRoot, rootService)
	var enableNow, disableNow bool
	enable := &cobra.Command{
		Use:   "enable",
		Short: text.T("lifecycle.daemon.enable.short"),
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return daemonEnable(ContextOf(command), enableNow)
		},
	}
	enable.Flags().BoolVar(&enableNow, "now", false, text.T("lifecycle.daemon.enable.now"))
	disable := &cobra.Command{
		Use:   "disable",
		Short: text.T("lifecycle.daemon.disable.short"),
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return daemonDisable(ContextOf(command), disableNow)
		},
	}
	disable.Flags().BoolVar(&disableNow, "now", false, text.T("lifecycle.daemon.disable.now"))
	command.AddCommand(
		&cobra.Command{
			Use:   "start",
			Short: text.T("lifecycle.daemon.start.short"),
			Args:  cobra.NoArgs,
			RunE: func(command *cobra.Command, _ []string) error {
				return daemonStart(ContextOf(command))
			},
		},
		&cobra.Command{
			Use:   "stop",
			Short: text.T("lifecycle.daemon.stop.short"),
			Args:  cobra.NoArgs,
			RunE: func(command *cobra.Command, _ []string) error {
				return daemonStop(ContextOf(command))
			},
		},
		&cobra.Command{
			Use:   "restart",
			Short: text.T("lifecycle.daemon.restart.short"),
			Args:  cobra.NoArgs,
			RunE: func(command *cobra.Command, _ []string) error {
				return daemonRestart(ContextOf(command))
			},
		},
		&cobra.Command{
			Use:   "status",
			Short: text.T("lifecycle.daemon.status.short"),
			Args:  cobra.NoArgs,
			RunE: func(command *cobra.Command, _ []string) error {
				return runStatus(command, ContextOf(command), false)
			},
		},
		enable,
		disable,
	)
	return command
}

// background returns the daemon of the instance, started from executable.
func (current *Context) background(executable string) (daemon.Daemon, error) {
	lockPath, err := current.LockPath()
	if err != nil {
		return daemon.Daemon{}, err
	}
	state, err := current.Layout().Directory(directories.State)
	if err != nil {
		return daemon.Daemon{}, err
	}
	return daemon.Daemon{
		Name:       current.Name,
		Executable: executable,
		Arguments:  packaging.ServiceArguments,
		LockPath:   lockPath,
		LogPath:    daemon.LogPath(state, lockPath),
		Output:     current.Output,
		Options:    current.Program.server.daemonOptionsOrDefault(),
	}, nil
}

func daemonStart(current *Context) error {
	if service, err := current.Supervisor(); err != nil {
		return err
	} else if service != nil {
		return runServiceAction(current, service, service.Start)
	}
	return startBackground(current, current.Installation.Executable)
}

// startBackground starts the server from executable and reports it.
func startBackground(current *Context, executable string) error {
	background, err := current.background(executable)
	if err != nil {
		return err
	}
	started, err := background.Start()
	if err != nil {
		return err
	}
	if started.Ready {
		fmt.Fprintln(current.Output, text.T("lifecycle.daemon.started", started.Info.PID, started.Info.Address))
		return nil
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.daemon.starting", started.Info.PID, started.LogPath))
	return nil
}

func daemonStop(current *Context) error {
	if service, err := current.Supervisor(); err != nil {
		return err
	} else if service != nil {
		return stopService(current, service)
	}
	_, err := stopBackground(current)
	return err
}

// stopBackground stops a background server and reports whether one ran.
func stopBackground(current *Context) (bool, error) {
	background, err := current.background(current.Installation.Executable)
	if err != nil {
		return false, err
	}
	stopped, info, err := background.Stop()
	if err != nil {
		return false, err
	}
	if !stopped {
		fmt.Fprintln(current.Output, text.T("lifecycle.daemon.not_running"))
		return false, nil
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.daemon.stopped", info.PID))
	return true, nil
}

func daemonRestart(current *Context) error {
	if service, err := current.Supervisor(); err != nil {
		return err
	} else if service != nil {
		return runServiceAction(current, service, service.Restart)
	}
	if _, err := stopBackground(current); err != nil {
		return err
	}
	return startBackground(current, current.Installation.Executable)
}

// requireSupervisor returns the supervisor for the commands that exist only
// with one: enable and disable.
func requireSupervisor(current *Context) (supervisor.Supervisor, error) {
	service, err := current.Supervisor()
	if err != nil {
		return nil, err
	}
	if service == nil {
		path := current.Name
		if current.Configuration != nil {
			path = current.Configuration.Path
		}
		return nil, errors.New(text.T("lifecycle.daemon.no_service", path))
	}
	return service, nil
}

func daemonEnable(current *Context, now bool) error {
	service, err := requireSupervisor(current)
	if err != nil {
		return err
	}
	if err := service.Enable(); errors.Is(err, supervisor.ErrDeclarative) {
		return errors.New(text.T("lifecycle.daemon.declarative", current.Name))
	} else if err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.daemon.enabled", service.Kind()))
	if !now {
		return nil
	}
	return runServiceAction(current, service, service.Start)
}

func daemonDisable(current *Context, now bool) error {
	service, err := requireSupervisor(current)
	if err != nil {
		return err
	}
	if err := service.Disable(); errors.Is(err, supervisor.ErrDeclarative) {
		return errors.New(text.T("lifecycle.daemon.declarative", current.Name))
	} else if err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.daemon.disabled", service.Kind()))
	if !now {
		return nil
	}
	return stopService(current, service)
}

// runServiceAction runs a start or restart through the supervisor, then
// waits for the ready mark of the server. A service that stops being
// active failed to start. A service still starting after the ready timeout
// counts as started.
func runServiceAction(current *Context, service supervisor.Supervisor, action func() error) error {
	if err := action(); err != nil {
		return err
	}
	options := current.Program.server.daemonOptionsOrDefault()
	began := time.Now()
	noticed := false
	for {
		info, held, err := current.Instance()
		if err != nil {
			return err
		}
		if held && info.Ready {
			fmt.Fprintln(current.Output, text.T("lifecycle.daemon.service_started", service.Kind(), info.PID, info.Address))
			return nil
		}
		active, err := service.Active()
		if err != nil {
			return err
		}
		if !active {
			return errors.New(text.T("lifecycle.daemon.service_failed", service.Kind(), service.LogHint()))
		}
		elapsed := time.Since(began)
		if elapsed >= options.ReadyTimeout {
			fmt.Fprintln(current.Output, text.T("lifecycle.daemon.service_starting", service.Kind(), service.LogHint()))
			return nil
		}
		if !noticed && elapsed >= options.NoticeDelay {
			noticed = true
			fmt.Fprintln(current.Output, text.T("lifecycle.daemon.service_waiting", service.Kind()))
		}
		time.Sleep(serviceWaitInterval)
	}
}

// stopService stops the service when it runs.
func stopService(current *Context, service supervisor.Supervisor) error {
	active, err := service.Active()
	if err != nil {
		return err
	}
	if !active {
		fmt.Fprintln(current.Output, text.T("lifecycle.daemon.not_running"))
		return nil
	}
	if err := service.Stop(); err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.daemon.service_stopped", service.Kind()))
	return nil
}
