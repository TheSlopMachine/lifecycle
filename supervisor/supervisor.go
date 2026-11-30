// Package supervisor controls the system service that a package install
// defines for a program: a systemd unit, an OpenRC script or a FreeBSD
// rc.d script. The packages come from TheSlopMachine/llm-packages; package
// packaging owns the service names.
package supervisor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Sentinel errors. Match with errors.Is.
var (
	// ErrNoService reports that no package installed a service.
	ErrNoService = errors.New("no system service is installed")
	// ErrManagerNotRunning matches ManagerNotRunningError.
	ErrManagerNotRunning = errors.New("the service manager does not run")
	// ErrDeclarative reports a system whose configuration owns the service
	// state: NixOS.
	ErrDeclarative = errors.New("the system configuration owns the service state")
)

// Kind names a service manager.
type Kind string

const (
	KindSystemd Kind = "systemd"
	KindOpenRC  Kind = "OpenRC"
	KindRC      Kind = "rc.d"
)

// ManagerNotRunningError reports a service file whose service manager does
// not run, as in a container.
type ManagerNotRunningError struct {
	Kind Kind
}

func (err *ManagerNotRunningError) Error() string {
	return string(err.Kind) + " does not run"
}

func (err *ManagerNotRunningError) Unwrap() error { return ErrManagerNotRunning }

// Supervisor controls one installed service through the tools of its
// service manager.
type Supervisor interface {
	Kind() Kind
	// Start starts the service now. It does not change the start at boot.
	Start() error
	// Stop stops the service and waits for the process to exit.
	Stop() error
	// Restart stops the service if it runs, then starts it.
	Restart() error
	// Enable makes the service start at boot.
	Enable() error
	// Disable stops the start at boot. A running service keeps running.
	Disable() error
	// Enabled reports whether the service starts at boot.
	Enabled() (bool, error)
	// Active reports whether the service runs or starts. A service that
	// failed and waits for its next restart does not count.
	Active() (bool, error)
	// LogHint tells where the service writes its output.
	LogHint() string
}

// Request describes what to detect.
type Request struct {
	Name string
	// Output and Errors receive the output of the service tools.
	Output io.Writer
	Errors io.Writer
	// Root and OperatingSystem select the files to inspect. Empty means the
	// real ones.
	Root            string
	OperatingSystem string
}

// Detect returns the supervisor of the installed service. It returns
// ErrNoService when no package installed one, and *ManagerNotRunningError
// when the service file exists but its manager does not run.
func Detect(request Request) (Supervisor, error) {
	root := request.Root
	if root == "" {
		root = string(filepath.Separator)
	}
	goos := request.OperatingSystem
	if goos == "" {
		goos = runtime.GOOS
	}
	tools := commandRunner{output: request.Output, errors: request.Errors}
	exists := func(path string) (bool, error) {
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(path)))
		if err == nil {
			return true, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("inspect %s: %w", path, err)
	}
	var found Supervisor
	var serviceFile, runningMarker string
	switch goos {
	case "linux":
		unit := newSystemd(request.Name, tools)
		for _, directory := range []string{"/etc/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"} {
			present, err := exists(directory + "/" + unit.unit)
			if err != nil {
				return nil, err
			}
			if present {
				found, serviceFile, runningMarker = unit, directory+"/"+unit.unit, "/run/systemd/system"
				break
			}
		}
		if found == nil {
			script := newOpenRC(request.Name, root, tools)
			found, serviceFile, runningMarker = script, "/etc/init.d/"+script.service, "/run/openrc"
		}
		declarative, err := exists("/etc/NIXOS")
		if err != nil {
			return nil, err
		}
		if declarative {
			found = nixos{Supervisor: found}
		}
	case "freebsd":
		// rc.d runs whenever FreeBSD runs.
		script := newRC(request.Name, tools)
		found, serviceFile = script, "/usr/local/etc/rc.d/"+script.service
	default:
		return nil, ErrNoService
	}
	present, err := exists(serviceFile)
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, ErrNoService
	}
	if runningMarker != "" {
		running, err := exists(runningMarker)
		if err != nil {
			return nil, err
		}
		if !running {
			return nil, &ManagerNotRunningError{Kind: found.Kind()}
		}
	}
	return found, nil
}

// nixos wraps the supervisor of a NixOS system: its configuration owns the
// start at boot.
type nixos struct {
	Supervisor
}

func (nixos) Enable() error  { return ErrDeclarative }
func (nixos) Disable() error { return ErrDeclarative }

// runner runs the tools of a service manager.
type runner interface {
	// run executes a command and fails on a non-zero exit.
	run(name string, arguments ...string) error
	// succeeds executes a status query and reports whether it exited with
	// 0. Its exit code carries the answer, so its output is not shown.
	succeeds(name string, arguments ...string) (bool, error)
}

type commandRunner struct {
	output io.Writer
	errors io.Writer
}

func (tools commandRunner) run(name string, arguments ...string) error {
	command := exec.Command(name, arguments...)
	command.Stdout = tools.output
	command.Stderr = tools.errors
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", commandLine(name, arguments), err)
	}
	return nil
}

func (commandRunner) succeeds(name string, arguments ...string) (bool, error) {
	err := exec.Command(name, arguments...).Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit):
		return false, nil
	}
	return false, fmt.Errorf("%s: %w", commandLine(name, arguments), err)
}

func commandLine(name string, arguments []string) string {
	return strings.Join(append([]string{name}, arguments...), " ")
}
