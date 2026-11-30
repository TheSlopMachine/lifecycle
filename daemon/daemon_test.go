package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/process"
)

// Child modes make the test binary act as a server that holds the lock at
// the given path and exits on a stop request.
const (
	childLockVariable = "LIFECYCLE_TEST_CHILD_LOCK"
	childModeVariable = "LIFECYCLE_TEST_CHILD_MODE"
	childName         = "lifecycle-daemon-test"
)

func TestMain(m *testing.M) {
	if lockPath := os.Getenv(childLockVariable); lockPath != "" {
		os.Exit(runChild(lockPath, os.Getenv(childModeVariable)))
	}
	os.Exit(m.Run())
}

func runChild(lockPath, mode string) int {
	if mode == "crash" {
		fmt.Println("child fails to start")
		return 3
	}
	ctx, stop, err := process.ShutdownContext(context.Background(), childName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer stop()
	lock, err := instance.Acquire(lockPath, instance.Info{Mode: instance.ModeDaemon})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer lock.Release()
	if mode == "ready" {
		if err := lock.MarkReady("127.0.0.1:1"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
	}
	<-ctx.Done()
	return 0
}

func testDaemon(t *testing.T, mode string) Daemon {
	t.Helper()
	directory := t.TempDir()
	lockPath := filepath.Join(directory, "hello.lock")
	t.Setenv(childLockVariable, lockPath)
	t.Setenv(childModeVariable, mode)
	options := DefaultOptions()
	options.LockTimeout = 20 * time.Second
	options.StopTimeout = 20 * time.Second
	return Daemon{
		Name:       childName,
		Executable: os.Args[0],
		LockPath:   lockPath,
		LogPath:    LogPath(directory, lockPath),
		Output:     io.Discard,
		Options:    options,
	}
}

func TestStartAndStop(t *testing.T) {
	daemon := testDaemon(t, "ready")
	started, err := daemon.Start()
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !started.Ready || started.Info.PID == 0 || started.Info.Address != "127.0.0.1:1" {
		t.Errorf("started = %+v", started)
	}
	if _, err := daemon.Start(); !errors.Is(err, instance.ErrHeld) {
		t.Errorf("second Start = %v, want ErrHeld", err)
	}
	stopped, info, err := daemon.Stop()
	if err != nil || !stopped || info.PID != started.Info.PID {
		t.Fatalf("Stop = %v, %+v, %v", stopped, info, err)
	}
	if _, held, err := instance.Probe(daemon.LockPath); err != nil || held {
		t.Errorf("lock after Stop: held %v, %v", held, err)
	}
	if stopped, _, err := daemon.Stop(); err != nil || stopped {
		t.Errorf("Stop without a server = %v, %v", stopped, err)
	}
}

func TestStartReportsCrashWithLogTail(t *testing.T) {
	daemon := testDaemon(t, "crash")
	_, err := daemon.Start()
	if err == nil || !strings.Contains(err.Error(), "child fails to start") {
		t.Errorf("Start = %v, want the log tail", err)
	}
}

func TestAwaitStartStopsChildOnInterrupt(t *testing.T) {
	daemon := testDaemon(t, "starting")
	child := exec.Command(os.Args[0])
	child.Env = os.Environ()
	if err := child.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	interrupts := make(chan os.Signal, 1)
	result := make(chan error, 1)
	go func() {
		_, err := daemon.awaitStart(child.Process, exited, interrupts)
		result <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		info, held, err := instance.Probe(daemon.LockPath)
		if err != nil {
			t.Fatalf("Probe: %v", err)
		}
		if held && info.PID == child.Process.Pid {
			break
		}
		if time.Now().After(deadline) {
			_ = child.Process.Kill()
			t.Fatal("child did not take the lock")
		}
		time.Sleep(daemon.Options.PollInterval)
	}
	interrupts <- os.Interrupt
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("awaitStart succeeded after an interrupt")
		}
	case <-time.After(30 * time.Second):
		_ = child.Process.Kill()
		t.Fatal("awaitStart did not return after an interrupt")
	}
	if !child.ProcessState.Success() {
		t.Errorf("child state = %v, want a clean exit after the stop request", child.ProcessState)
	}
	if _, held, err := instance.Probe(daemon.LockPath); err != nil || held {
		t.Errorf("lock held = %v, error = %v after abort", held, err)
	}
}

func TestStopRefusesMaintenance(t *testing.T) {
	daemon := testDaemon(t, "")
	lock, err := instance.Acquire(daemon.LockPath, instance.Info{Mode: instance.ModeMaintenance})
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, _, err := daemon.Stop(); !errors.Is(err, ErrMaintenance) {
		t.Errorf("Stop = %v, want ErrMaintenance", err)
	}
}

func TestWaitForReleaseWaitsPastNotice(t *testing.T) {
	daemon := testDaemon(t, "")
	lock, err := instance.Acquire(daemon.LockPath, instance.Info{Mode: instance.ModeDaemon})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	go func() {
		time.Sleep(600 * time.Millisecond)
		_ = lock.Release()
	}()
	notices := 0
	if err := daemon.waitForRelease(5*time.Second, 100*time.Millisecond, func() { notices++ }); err != nil {
		t.Fatalf("waitForRelease: %v", err)
	}
	if notices != 1 {
		t.Errorf("notices = %d, want 1", notices)
	}
}

func TestWaitForReleaseReportsHeldLock(t *testing.T) {
	daemon := testDaemon(t, "")
	lock, err := instance.Acquire(daemon.LockPath, instance.Info{Mode: instance.ModeDaemon})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lock.Release()
	if err := daemon.waitForRelease(300*time.Millisecond, time.Hour, func() {}); !errors.Is(err, errLockStillHeld) {
		t.Errorf("waitForRelease error = %v, want errLockStillHeld", err)
	}
}

func TestLogPath(t *testing.T) {
	state := filepath.Join("state", "hello")
	if got, want := LogPath(state, filepath.Join("data", "hello.sqlite3.lock")), filepath.Join(state, "hello.sqlite3.daemon.log"); got != want {
		t.Errorf("LogPath = %q, want %q", got, want)
	}
}

func TestTailLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(path, []byte("1\n2\n3\n4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tail, err := TailLines(path, 2); err != nil || tail != "3\n4" {
		t.Errorf("TailLines = %q, %v", tail, err)
	}
	if tail, err := TailLines(path, 10); err != nil || tail != "1\n2\n3\n4" {
		t.Errorf("TailLines = %q, %v", tail, err)
	}
}
