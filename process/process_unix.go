//go:build !windows

package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// waitPollInterval paces the check of WaitExit.
const waitPollInterval = 100 * time.Millisecond

// WaitExit blocks until process pid ends. A pid that does not exist counts
// as ended. A process still running after timeout returns ErrWaitTimeout.
func WaitExit(pid int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if time.Now().After(deadline) {
			return ErrWaitTimeout
		}
		time.Sleep(waitPollInterval)
	}
}

// DetachedAttributes puts the child in its own session so it survives the
// terminal that started it.
func DetachedAttributes() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

// RequestStop sends SIGTERM to process pid. The name matters on Windows
// only.
func RequestStop(name string, pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

// ShutdownContext ends on SIGINT or SIGTERM. The name matters on Windows
// only.
func ShutdownContext(parent context.Context, name string) (context.Context, context.CancelFunc, error) {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	return ctx, stop, nil
}

// ContainChildren has nothing to do outside Windows: a server that is
// killed leaves its children to their own stop paths.
func ContainChildren() error {
	return nil
}

// Replace runs executable in this process with the arguments and the
// environment of this process. It returns only when that fails. The
// process keeps its pid, so a supervisor keeps tracking it.
func Replace(executable string) error {
	if err := syscall.Exec(executable, os.Args, os.Environ()); err != nil {
		return fmt.Errorf("run %s: %w", executable, err)
	}
	return nil
}

// ReleaseChildren has nothing to release outside Windows.
func ReleaseChildren() (restore func() error, err error) {
	return func() error { return nil }, nil
}
