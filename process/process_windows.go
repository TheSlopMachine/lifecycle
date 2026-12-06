//go:build windows

package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Replace is not possible on Windows: a process cannot run another
// executable in its place.
func Replace(executable string) error {
	return fmt.Errorf("run %s in this process: %w", executable, errors.ErrUnsupported)
}

// WaitExit blocks until process pid ends. A pid that does not exist counts
// as ended. A process still running after timeout returns ErrWaitTimeout.
func WaitExit(pid int, timeout time.Duration) error {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open process %d: %w", pid, err)
	}
	defer windows.CloseHandle(handle)
	event, err := windows.WaitForSingleObject(handle, uint32(timeout.Milliseconds()))
	switch {
	case err != nil:
		return fmt.Errorf("wait for process %d: %w", pid, err)
	case event == uint32(windows.WAIT_TIMEOUT):
		return ErrWaitTimeout
	}
	return nil
}

// DetachedAttributes gives the child a hidden console of its own in a new
// process group. Closing the terminal or pressing Ctrl+C in it does not
// reach the child. Console programs the child starts open no window.
func DetachedAttributes() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NEW_CONSOLE,
		HideWindow:    true,
	}
}

// stopEventName names the event that asks process pid of program name to
// shut down. The Global namespace lets a stop from another logon session
// reach the process. The default security of the event admits only the
// same user and administrators.
func stopEventName(name string, pid int) (*uint16, error) {
	return windows.UTF16PtrFromString(fmt.Sprintf(`Global\%s-stop-%d`, name, pid))
}

// RequestStop sets the stop event of process pid.
func RequestStop(name string, pid int) error {
	eventName, err := stopEventName(name, pid)
	if err != nil {
		return err
	}
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eventName)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return ErrNoStopEvent
	}
	if err != nil {
		return fmt.Errorf("open stop event: %w", err)
	}
	defer windows.CloseHandle(event)
	if err := windows.SetEvent(event); err != nil {
		return fmt.Errorf("set stop event: %w", err)
	}
	return nil
}

// ShutdownContext ends on Ctrl+C, on SIGTERM (console close, logoff,
// system shutdown) and when RequestStop sets the stop event of this
// process. An existing event of that name fails the call: another process
// could set it.
func ShutdownContext(parent context.Context, name string) (context.Context, context.CancelFunc, error) {
	eventName, err := stopEventName(name, os.Getpid())
	if err != nil {
		return nil, nil, err
	}
	stopEvent, err := windows.CreateEvent(nil, 1, 0, eventName)
	if err != nil {
		if stopEvent != 0 {
			windows.CloseHandle(stopEvent)
		}
		return nil, nil, fmt.Errorf("create stop event: %w", err)
	}
	releaseEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(stopEvent)
		return nil, nil, fmt.Errorf("create release event: %w", err)
	}
	signalContext, stopSignals := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithCancel(signalContext)
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		index, err := windows.WaitForMultipleObjects(
			[]windows.Handle{stopEvent, releaseEvent}, false, windows.INFINITE)
		if err != nil {
			// A server that cannot receive stop requests shuts down.
			fmt.Fprintln(os.Stderr, "wait for stop event:", err)
			cancel()
			return
		}
		if index == windows.WAIT_OBJECT_0 {
			cancel()
		}
	}()
	release := func() {
		cancel()
		stopSignals()
		_ = windows.SetEvent(releaseEvent)
		<-waited
		windows.CloseHandle(stopEvent)
		windows.CloseHandle(releaseEvent)
	}
	return ctx, release, nil
}

// childrenJob is the job object of ContainChildren. It stays open until the
// process exits.
var childrenJob windows.Handle

// ContainChildren puts the process into a job object that kills every
// process in it when the last handle closes. The process holds that handle
// until it exits, so a killed server takes its children along.
func ContainChildren() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create job object: %w", err)
	}
	if err := killOnJobClose(job, true); err != nil {
		windows.CloseHandle(job)
		return err
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		windows.CloseHandle(job)
		return fmt.Errorf("join job object: %w", err)
	}
	childrenJob = job
	return nil
}

// ReleaseChildren lets the children of the process outlive it: the update
// helper stops the server that starts it. Breaking away from the job is no
// option, because a job around the server may forbid breakaway. The
// returned restore puts the kill limit back when the child failed to start.
// Without ContainChildren there is nothing to release.
func ReleaseChildren() (restore func() error, err error) {
	if childrenJob == 0 {
		return func() error { return nil }, nil
	}
	if err := killOnJobClose(childrenJob, false); err != nil {
		return nil, err
	}
	return func() error { return killOnJobClose(childrenJob, true) }, nil
}

// killOnJobClose sets or clears the limit that kills the processes of job
// when its last handle closes.
func killOnJobClose(job windows.Handle, kill bool) error {
	var information windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if kill {
		information.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&information)), uint32(unsafe.Sizeof(information))); err != nil {
		return fmt.Errorf("limit job object: %w", err)
	}
	return nil
}
