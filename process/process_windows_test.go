//go:build windows

package process

import (
	"context"
	"errors"
	"os"
	"testing"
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
