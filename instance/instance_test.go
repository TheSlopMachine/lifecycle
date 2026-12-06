package instance

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func lockPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "hello.lock")
}

func TestAcquireBlocksSecondHolder(t *testing.T) {
	path := lockPath(t)
	first, err := Acquire(path, Info{Mode: ModeDaemon, Version: "1.2"})
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	_, err = Acquire(path, Info{Mode: ModeForeground})
	var held *HeldError
	if !errors.As(err, &held) || !errors.Is(err, ErrHeld) {
		t.Fatalf("second Acquire error = %v, want *HeldError", err)
	}
	if held.Info.PID != os.Getpid() || held.Info.Mode != ModeDaemon || held.Info.Version != "1.2" {
		t.Errorf("holder = %+v", held.Info)
	}
	if held.Info.Started.IsZero() {
		t.Error("holder start time is zero")
	}
	if err := first.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	second, err := Acquire(path, Info{Mode: ModeForeground})
	if err != nil {
		t.Fatalf("Acquire after Release: %v", err)
	}
	_ = second.Release()
}

func TestProbe(t *testing.T) {
	path := lockPath(t)
	if _, held, err := Probe(path); err != nil || held {
		t.Fatalf("Probe on missing file = held %v, err %v", held, err)
	}
	lock, err := Acquire(path, Info{Mode: ModeForeground})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	info, held, err := Probe(path)
	if err != nil || !held || info.PID != os.Getpid() || info.Mode != ModeForeground {
		t.Fatalf("Probe while held = %+v, %v, %v", info, held, err)
	}
	if err := lock.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if _, held, err := Probe(path); err != nil || held {
		t.Fatalf("Probe after Release = held %v, err %v", held, err)
	}
}

// TestProbeReadsAReadOnlyFile probes a lock the prober may only read, as a
// service user probes the lock of the root update agent.
func TestProbeReadsAReadOnlyFile(t *testing.T) {
	path := lockPath(t)
	lock, err := Acquire(path, Info{Mode: ModeUpdateAgent})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lock.Release()
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	// Windows cannot delete a read-only file.
	defer os.Chmod(path, 0o600)
	info, held, err := Probe(path)
	if err != nil || !held || info.Mode != ModeUpdateAgent {
		t.Fatalf("Probe of a read-only lock = %+v, held %v, err %v", info, held, err)
	}
}

func TestProbeDoesNotBlockAcquire(t *testing.T) {
	path := lockPath(t)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, held, err := Probe(path); err != nil || held {
		t.Fatalf("Probe on unlocked file = held %v, err %v", held, err)
	}
	lock, err := Acquire(path, Info{})
	if err != nil {
		t.Fatalf("Acquire after Probe: %v", err)
	}
	_ = lock.Release()
}

func TestReleaseTwiceIsSafe(t *testing.T) {
	lock, err := Acquire(lockPath(t), Info{})
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Errorf("second Release = %v, want nil", err)
	}
	var missing *Lock
	if err := missing.Release(); err != nil {
		t.Errorf("nil Release = %v, want nil", err)
	}
}

func TestMarkReadyRecordsAddress(t *testing.T) {
	path := lockPath(t)
	lock, err := Acquire(path, Info{Mode: ModeDaemon, Version: "1.2"})
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lock.Release()
	if info, held, err := Probe(path); err != nil || !held || info.Ready {
		t.Fatalf("Probe before MarkReady = %+v, held %v, err %v", info, held, err)
	}
	if err := lock.MarkReady("localhost:8080"); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}
	info, held, err := Probe(path)
	if err != nil || !held {
		t.Fatalf("Probe after MarkReady: held %v, err %v", held, err)
	}
	if !info.Ready || info.Mode != ModeDaemon || info.Address != "localhost:8080" || info.Version != "1.2" || info.PID != os.Getpid() {
		t.Errorf("record after MarkReady = %+v", info)
	}
}

func TestMarkReadyAfterReleaseFails(t *testing.T) {
	lock, err := Acquire(lockPath(t), Info{})
	if err != nil {
		t.Fatal(err)
	}
	_ = lock.Release()
	if err := lock.MarkReady("localhost:1"); err == nil {
		t.Error("MarkReady after Release succeeded")
	}
}
