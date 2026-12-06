//go:build windows

package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestShutdownContextRefusesExistingStopEvent(t *testing.T) {
	_, release, err := ShutdownContext(context.Background(), "lifecycle-test")
	if err != nil {
		t.Fatalf("ShutdownContext: %v", err)
	}
	defer release()
	if _, _, err := ShutdownContext(context.Background(), "lifecycle-test"); err == nil {
		t.Fatal("second ShutdownContext succeeded with the stop event in place")
	}
}

func TestRequestStopEndsContext(t *testing.T) {
	ctx, release, err := ShutdownContext(context.Background(), "lifecycle-test")
	if err != nil {
		t.Fatalf("ShutdownContext: %v", err)
	}
	defer release()
	if err := RequestStop("lifecycle-test", os.Getpid()); err != nil {
		t.Fatalf("RequestStop: %v", err)
	}
	<-ctx.Done()
}

// TestReleasedChildrenOutliveTheJob closes a job of ContainChildren with a
// child in it, once as is and once after ReleaseChildren.
func TestReleasedChildrenOutliveTheJob(t *testing.T) {
	defer func() { childrenJob = 0 }()
	// survives reports whether a child in the job runs on after the last
	// handle of the job closes.
	survives := func(release bool) bool {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			t.Fatalf("create job object: %v", err)
		}
		if err := killOnJobClose(job, true); err != nil {
			t.Fatal(err)
		}
		child := exec.Command("ping", "-n", "30", "127.0.0.1")
		child.SysProcAttr = DetachedAttributes()
		if err := child.Start(); err != nil {
			t.Fatalf("start: %v", err)
		}
		defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
		handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(child.Process.Pid))
		if err != nil {
			t.Fatalf("open process: %v", err)
		}
		defer windows.CloseHandle(handle)
		if err := windows.AssignProcessToJobObject(job, handle); err != nil {
			t.Fatalf("join job object: %v", err)
		}
		childrenJob = job
		if release {
			if _, err := ReleaseChildren(); err != nil {
				t.Fatalf("ReleaseChildren: %v", err)
			}
		}
		windows.CloseHandle(job)
		childrenJob = 0
		event, err := windows.WaitForSingleObject(handle, 1000)
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
		return event == uint32(windows.WAIT_TIMEOUT)
	}
	if survives(false) {
		t.Error("a child outlived its kill job")
	}
	if !survives(true) {
		t.Error("a released child died with the job")
	}
}

func TestShutdownContextReleaseRemovesStopEvent(t *testing.T) {
	ctx, release, err := ShutdownContext(context.Background(), "lifecycle-test")
	if err != nil {
		t.Fatalf("ShutdownContext: %v", err)
	}
	release()
	if ctx.Err() == nil {
		t.Error("release did not end the context")
	}
	if err := RequestStop("lifecycle-test", os.Getpid()); !errors.Is(err, ErrNoStopEvent) {
		t.Errorf("RequestStop after release = %v, want ErrNoStopEvent", err)
	}
}
