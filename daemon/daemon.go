// Package daemon runs a server in the background without a service
// manager. The instance lock proves that the server lives, so a recorded
// pid can never be stale; the ready mark in the lock record says that it
// finished starting.
package daemon

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/process"
	"github.com/TheSlopMachine/lifecycle/text"
)

// Options bound the waits of start and stop.
type Options struct {
	// LockTimeout bounds the wait for the child to take the instance lock.
	LockTimeout time.Duration
	// ReadyTimeout bounds the wait for the ready mark. A child that holds
	// the lock past this wait counts as started.
	ReadyTimeout time.Duration
	// StopTimeout bounds a graceful shutdown. A process still running after
	// it is killed.
	StopTimeout time.Duration
	// KillWait bounds the wait for the kernel to end a killed process.
	KillWait time.Duration
	// NoticeDelay is the wait after which start and stop print what they
	// wait for.
	NoticeDelay  time.Duration
	PollInterval time.Duration
	// LogLimit truncates the daemon log at start when it is larger.
	LogLimit int64
	// LogTailLines is the size of the log tail of a failed start.
	LogTailLines int
}

// DefaultOptions returns the waits of the framework.
func DefaultOptions() Options {
	return Options{
		LockTimeout:  20 * time.Second,
		ReadyTimeout: 2 * time.Minute,
		StopTimeout:  5 * time.Minute,
		KillWait:     10 * time.Second,
		NoticeDelay:  2 * time.Second,
		PollInterval: 100 * time.Millisecond,
		LogLimit:     1 << 20,
		LogTailLines: 15,
	}
}

// Daemon is one background server.
type Daemon struct {
	// Name is the program name. Windows stop requests carry it.
	Name string
	// Executable and Arguments start the server: "<binary> serve
	// --launched-by daemon".
	Executable string
	Arguments  []string
	LockPath   string
	LogPath    string
	// Output receives what start and stop wait for.
	Output  io.Writer
	Options Options
}

// LogPath names the file that keeps the output of a background server: in
// the state directory, after the lock file, so instances never share it.
func LogPath(stateDirectory, lockPath string) string {
	return filepath.Join(stateDirectory, strings.TrimSuffix(filepath.Base(lockPath), ".lock")+".daemon.log")
}

// Started describes a started server. Ready reports that it marked itself
// ready within the ready timeout.
type Started struct {
	Info    instance.Info
	Ready   bool
	LogPath string
}

// Start launches the server detached and waits for it to start. A held
// lock returns *instance.HeldError.
func (daemon Daemon) Start() (Started, error) {
	if info, held, err := instance.Probe(daemon.LockPath); err != nil {
		return Started{}, err
	} else if held {
		return Started{}, &instance.HeldError{Info: info}
	}
	logFile, err := openLog(daemon.LogPath, daemon.Options.LogLimit)
	if err != nil {
		return Started{}, err
	}
	defer logFile.Close()
	child := exec.Command(daemon.Executable, daemon.Arguments...)
	child.Stdin = nil
	child.Stdout = logFile
	child.Stderr = logFile
	child.SysProcAttr = process.DetachedAttributes()
	if err := child.Start(); err != nil {
		return Started{}, text.Wrap(err, "lifecycle.daemon.start", daemon.Executable)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	return daemon.awaitStart(child.Process, exited, interrupts)
}

// awaitStart waits until the child holds the lock, then for the ready mark.
// A child that exits during either wait fails the start with the tail of
// its output. Ctrl+C, or no lock within the lock timeout, stops the child:
// a failed start leaves no server behind.
func (daemon Daemon) awaitStart(child *os.Process, exited <-chan error, interrupts <-chan os.Signal) (Started, error) {
	options := daemon.Options
	started := Started{LogPath: daemon.LogPath}
	launched := time.Now()
	noticed := false
	for {
		select {
		case waitError := <-exited:
			return Started{}, daemon.startFailure(waitError)
		case <-interrupts:
			if err := daemon.abort(child, exited, interrupts); err != nil {
				return Started{}, err
			}
			return Started{}, errors.New(text.T("lifecycle.daemon.aborted", child.Pid))
		case <-time.After(options.PollInterval):
		}
		if info, held, _ := instance.Probe(daemon.LockPath); held && info.PID == child.Pid {
			started.Info = info
			if info.Ready {
				started.Ready = true
				return started, nil
			}
		}
		if !noticed && time.Since(launched) >= options.NoticeDelay {
			noticed = true
			daemon.notice("lifecycle.daemon.waiting_ready", child.Pid)
		}
		if started.Info.PID == 0 {
			if time.Since(launched) >= options.LockTimeout {
				timeout := errors.New(text.T("lifecycle.daemon.start_timeout", child.Pid, options.LockTimeout, daemon.LogPath))
				return Started{}, errors.Join(timeout, daemon.abort(child, exited, interrupts))
			}
			continue
		}
		if time.Since(launched) >= options.ReadyTimeout {
			return started, nil
		}
	}
}

// abort stops a child that did not finish starting and waits for it to
// exit. A failed stop request, a second Ctrl+C or the stop timeout kills
// the child.
func (daemon Daemon) abort(child *os.Process, exited <-chan error, interrupts <-chan os.Signal) error {
	daemon.notice("lifecycle.daemon.aborting", child.Pid)
	if err := process.RequestStop(daemon.Name, child.Pid); err != nil {
		daemon.notice("lifecycle.daemon.stop_request_failed", child.Pid, err)
	} else {
		select {
		case <-exited:
			return nil
		case <-interrupts:
		case <-time.After(daemon.Options.StopTimeout):
			daemon.notice("lifecycle.daemon.killing", child.Pid, daemon.Options.StopTimeout)
		}
	}
	if err := child.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return text.Wrap(err, "lifecycle.daemon.stop_pid", child.Pid)
	}
	select {
	case <-exited:
		return nil
	case <-time.After(daemon.Options.KillWait):
		return errors.New(text.T("lifecycle.daemon.did_not_exit", child.Pid, daemon.Options.KillWait))
	}
}

func (daemon Daemon) startFailure(waitError error) error {
	reason := text.T("lifecycle.daemon.exited")
	if waitError != nil {
		reason = waitError.Error()
	}
	tail, err := TailLines(daemon.LogPath, daemon.Options.LogTailLines)
	if err != nil || strings.TrimSpace(tail) == "" {
		return errors.New(text.T("lifecycle.daemon.start_failed_log", reason, daemon.LogPath))
	}
	return errors.New(text.T("lifecycle.daemon.start_failed", reason, tail))
}

// ErrMaintenance reports a lock held by a short maintenance command, which
// stop never interrupts.
var ErrMaintenance = errors.New("a maintenance command holds the instance lock")

// errLockStillHeld reports a lock that waitForRelease saw held to the end.
var errLockStillHeld = errors.New("lock still held")

// Stop asks the lock holder to stop and waits for the lock to drop: the
// kernel drops it when the process exits. A holder still running after the
// stop timeout is killed. Stopped is false when nothing ran.
func (daemon Daemon) Stop() (stopped bool, info instance.Info, err error) {
	info, held, err := instance.Probe(daemon.LockPath)
	if err != nil {
		return false, instance.Info{}, err
	}
	if !held {
		return false, info, nil
	}
	if info.Mode == instance.ModeMaintenance {
		return false, info, fmt.Errorf("%w: %s", ErrMaintenance, text.T("lifecycle.daemon.maintenance", info.PID))
	}
	if info.PID == 0 {
		return false, info, errors.New(text.T("lifecycle.daemon.no_pid"))
	}
	if err := process.RequestStop(daemon.Name, info.PID); err != nil {
		if errors.Is(err, process.ErrNoStopEvent) {
			return false, info, errors.New(text.T("lifecycle.daemon.no_stop_event"))
		}
		return false, info, text.Wrap(err, "lifecycle.daemon.stop_pid", info.PID)
	}
	options := daemon.Options
	err = daemon.waitForRelease(options.StopTimeout, options.NoticeDelay, func() {
		daemon.notice("lifecycle.daemon.waiting_exit", info.PID)
	})
	if !errors.Is(err, errLockStillHeld) {
		return err == nil, info, err
	}
	// A process that ignores the stop request past the timeout is hung.
	daemon.notice("lifecycle.daemon.killing", info.PID, options.StopTimeout)
	if err := process.Kill(info.PID); err != nil {
		return false, info, text.Wrap(err, "lifecycle.daemon.stop_pid", info.PID)
	}
	err = daemon.waitForRelease(options.KillWait, options.KillWait, func() {})
	if errors.Is(err, errLockStillHeld) {
		return false, info, errors.New(text.T("lifecycle.daemon.did_not_exit", info.PID, options.StopTimeout+options.KillWait))
	}
	return err == nil, info, err
}

// waitForRelease polls until nobody holds the lock. It calls notice once
// when the wait passes noticeAfter.
func (daemon Daemon) waitForRelease(timeout, noticeAfter time.Duration, notice func()) error {
	began := time.Now()
	noticed := false
	for {
		_, held, err := instance.Probe(daemon.LockPath)
		if err != nil {
			return err
		}
		if !held {
			return nil
		}
		elapsed := time.Since(began)
		if elapsed >= timeout {
			return errLockStillHeld
		}
		if !noticed && elapsed >= noticeAfter {
			noticed = true
			notice()
		}
		time.Sleep(2 * daemon.Options.PollInterval)
	}
}

func (daemon Daemon) notice(key string, arguments ...any) {
	if daemon.Output != nil {
		fmt.Fprintln(daemon.Output, text.T(key, arguments...))
	}
}

func openLog(path string, limit int64) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if information, err := os.Stat(path); err == nil && information.Size() > limit {
		if err := os.Truncate(path, 0); err != nil {
			return nil, fmt.Errorf("truncate %s: %w", path, err)
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return file, nil
}

// TailLines returns the last count lines of the file at path.
func TailLines(path string, count int) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.Join(lines, "\n"), nil
}
