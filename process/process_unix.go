//go:build !windows

package process

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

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
