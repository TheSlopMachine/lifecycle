// Package process starts a server detached from its terminal, asks it to
// stop, kills it, and gives the server the context that ends on a stop
// request. On Unix the request is SIGTERM. Windows has no SIGTERM: the
// request is a named event that the server creates for its own pid.
package process

import (
	"errors"
	"os"
)

// ErrNoStopEvent reports a Windows process that accepts no stop requests:
// it runs a build or a mode without the stop event.
var ErrNoStopEvent = errors.New("the process accepts no stop requests")

// ErrWaitTimeout reports a process that was still running when the wait
// for its exit ended.
var ErrWaitTimeout = errors.New("the process is still running")

// Kill ends process pid at once: SIGKILL, or TerminateProcess on Windows.
func Kill(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	defer process.Release()
	return process.Kill()
}
