package process

import (
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestWaitExitReturnsWhenTheProcessEnds(t *testing.T) {
	child := exec.Command(os.Args[0], "-test.run=^$")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = child.Wait() }()
	if err := WaitExit(child.Process.Pid, 30*time.Second); err != nil {
		t.Errorf("WaitExit of an ended process = %v", err)
	}
}

func TestWaitExitTimesOutOnARunningProcess(t *testing.T) {
	if err := WaitExit(os.Getpid(), 50*time.Millisecond); !errors.Is(err, ErrWaitTimeout) {
		t.Errorf("WaitExit of this process = %v, want ErrWaitTimeout", err)
	}
}
