package lifecycle

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/installation"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/packagemanager"
	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/privilege"
	"github.com/TheSlopMachine/lifecycle/release"
)

// testContext returns the context of the sample program in the sandbox,
// installed at executable.
func testContext(t *testing.T, build string, found installation.Installation) *Context {
	t.Helper()
	program := sampleProgram(build)
	resolved, err := configuration.Resolve(configuration.Request{Name: program.Name(), Schema: program.configuration.schema, Migrations: program.Migrations()})
	if err != nil {
		t.Fatal(err)
	}
	return &Context{
		Program:       program,
		Name:          program.Name(),
		Build:         program.resolvedBuild(),
		Installation:  found,
		Configuration: resolved,
		layout:        resolved.Layout,
		Output:        os.Stdout,
		Errors:        os.Stderr,
	}
}

func TestUpdateBlocks(t *testing.T) {
	newSandbox(t)
	standalone := installation.Installation{Kind: installation.KindStandalone, Executable: filepath.Join(t.TempDir(), sampleName)}
	nix, err := packagemanager.Named(packaging.ManagerNix, packagemanager.Program{Name: sampleName}, exec.LookPath)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		build string
		found installation.Installation
		mode  instance.Mode
		want  UpdateBlock
	}{
		{"container", "1.0.0", installation.Installation{Kind: installation.KindContainer}, instance.ModeDaemon, UpdateBlockContainer},
		{"development", "dev", installation.Installation{Kind: installation.KindDevelopment}, instance.ModeDaemon, UpdateBlockDevelopment},
		{"nix", "1.0.0", installation.Installation{Kind: installation.KindPackage, Manager: nix}, instance.ModeDaemon, UpdateBlockNoCommand},
		{"foreground", "1.0.0", standalone, instance.ModeForeground, UpdateBlockForeground},
		{"daemon", "1.0.0", standalone, instance.ModeDaemon, ""},
	}
	for _, testCase := range cases {
		updater := newUpdater(testContext(t, testCase.build, testCase.found), testCase.mode)
		if got, err := updater.block(); err != nil || got != testCase.want {
			t.Errorf("%s: block = %q, %v, want %q", testCase.name, got, err, testCase.want)
		}
	}
}

func TestUpdateBlockNeedsRoot(t *testing.T) {
	if privilege.IsRoot() || runtime.GOOS == "windows" {
		t.Skip("needs an unprivileged Unix user")
	}
	newSandbox(t)
	apt, err := packagemanager.Named(packaging.ManagerAPT, packagemanager.Program{Name: sampleName}, exec.LookPath)
	if err != nil {
		t.Fatal(err)
	}
	packaged := installation.Installation{Kind: installation.KindPackage, Executable: "/usr/bin/" + sampleName, Manager: apt}
	if got, err := newUpdater(testContext(t, "1.0.0", packaged), instance.ModeDaemon).block(); err != nil || got != UpdateBlockNeedsRoot {
		t.Errorf("APT as a user: block = %q, %v", got, err)
	}
	readOnly := t.TempDir()
	if err := os.Chmod(readOnly, 0o555); err != nil {
		t.Fatal(err)
	}
	standalone := installation.Installation{Kind: installation.KindStandalone, Executable: filepath.Join(readOnly, sampleName)}
	if got, err := newUpdater(testContext(t, "1.0.0", standalone), instance.ModeDaemon).block(); err != nil || got != UpdateBlockNeedsRoot {
		t.Errorf("read-only directory: block = %q, %v", got, err)
	}
}

func TestUpdatePending(t *testing.T) {
	updater := &Updater{}
	if updater.pending(nil) {
		t.Error("pending without a request")
	}
	updater.requested = time.Now()
	if !updater.pending(nil) {
		t.Error("not pending after a request without a result")
	}
	if !updater.pending(&UpdateResult{Finished: updater.requested.Add(-time.Minute)}) {
		t.Error("not pending with an older result")
	}
	if updater.pending(&UpdateResult{Finished: updater.requested.Add(time.Second)}) {
		t.Error("pending with a newer result")
	}
	updater.requested = time.Now().Add(-UpdatePendingLifetime)
	if updater.pending(nil) {
		t.Error("pending past its lifetime")
	}
}

func TestUpdateResultRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.json")
	if result, err := readUpdateResult(path); err != nil || result != nil {
		t.Fatalf("missing result = %+v, %v", result, err)
	}
	cases := []struct {
		report updateReport
		cause  error
		want   UpdateOutcome
	}{
		{updateReport{from: "1.0.0", to: "1.1.0", changed: true}, nil, UpdateOutcomeUpdated},
		{updateReport{from: "1.0.0", to: "1.0.0"}, nil, UpdateOutcomeCurrent},
		{updateReport{from: "1.0.0"}, errors.New("apt-get update: exit status 100"), UpdateOutcomeFailed},
	}
	for _, testCase := range cases {
		if err := writeUpdateResult(path, testCase.report, testCase.cause); err != nil {
			t.Fatal(err)
		}
		result, err := readUpdateResult(path)
		if err != nil || result.Outcome != testCase.want || result.From != testCase.report.from || result.To != testCase.report.to || result.Finished.IsZero() {
			t.Errorf("result = %+v, %v, want outcome %s", result, err, testCase.want)
		}
		if testCase.cause != nil && result.Error != testCase.cause.Error() {
			t.Errorf("error = %q", result.Error)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("temporary files remain: %v", entries)
	}
}

func TestAwaitUpdateRequest(t *testing.T) {
	request := filepath.Join(t.TempDir(), "hello.update-request")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	kept := func() (bool, error) { return false, nil }
	called := false
	if restart, err := awaitUpdateRequest(ctx, request, time.Millisecond, kept, func() error { called = true; return nil }); err != nil || restart || called {
		t.Fatalf("without a request = %v, %v, called %v", restart, err, called)
	}
	replaced := func() (bool, error) { return true, nil }
	if restart, err := awaitUpdateRequest(context.Background(), request, time.Millisecond, replaced, func() error { called = true; return nil }); err != nil || !restart || called {
		t.Fatalf("with a replaced binary = %v, %v, called %v", restart, err, called)
	}
	if err := os.WriteFile(request, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("update failed")
	_, err := awaitUpdateRequest(context.Background(), request, time.Millisecond, replaced, func() error {
		if _, err := os.Stat(request); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the request remains while update runs: %v", err)
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Errorf("with a request = %v, want the update error", err)
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = os.WriteFile(request, nil, 0o600)
	}()
	if restart, err := awaitUpdateRequest(context.Background(), request, time.Millisecond, kept, func() error { return nil }); err != nil || !restart {
		t.Errorf("late request = %v, %v", restart, err)
	}
}

func TestBinaryReplaced(t *testing.T) {
	directory := t.TempDir()
	executable := filepath.Join(directory, sampleName)
	if err := os.WriteFile(executable, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	replaced, err := binaryReplaced(executable)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := replaced(); err != nil || changed {
		t.Errorf("unchanged binary = %v, %v", changed, err)
	}
	if err := os.Rename(executable, executable+".old"); err != nil {
		t.Fatal(err)
	}
	if changed, err := replaced(); err != nil || changed {
		t.Errorf("missing binary = %v, %v", changed, err)
	}
	staged := filepath.Join(directory, "staged")
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, executable); err != nil {
		t.Fatal(err)
	}
	if changed, err := replaced(); err != nil || !changed {
		t.Errorf("replaced binary = %v, %v", changed, err)
	}
}

func TestBeforeUpdatePrintsNotes(t *testing.T) {
	newSandbox(t)
	got := run("1.0.0", "update", "--"+beforeUpdateFlag)
	if got.code != 0 || got.output != "sample backup kept\nsecond note\n" {
		t.Errorf("update --before-update = %+v", got)
	}
}

func TestUpdateAgentNeedsRoot(t *testing.T) {
	if privilege.IsRoot() {
		t.Skip("runs as root")
	}
	newSandbox(t)
	got := run("1.0.0", "update-agent")
	if got.code == 0 || !strings.Contains(got.errors, "runs as root") {
		t.Errorf("update-agent = %+v", got)
	}
}

// TestRequestedUpdateRestartsTheDaemon runs what Updater.Start starts for a
// background server: update --requested stops the server, replaces the
// binary, starts the server again and records the result.
func TestRequestedUpdateRestartsTheDaemon(t *testing.T) {
	box := newSandbox(t)
	executable := installTestBinary(t)
	server := releasesServer(t)
	if err := os.MkdirAll(filepath.Dir(box.configurationFile()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(box.configurationFile(), []byte("PORT="+freePort(t)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	environment := append(os.Environ(),
		programVariable+"=1",
		versionVariable+"=1.0.0",
		stagedVersionVariable+"=1.1.0",
		releasesVariable+"="+server.URL,
	)
	start := func(arguments ...string) *exec.Cmd {
		child := exec.Command(executable, arguments...)
		child.Env = environment
		return child
	}
	command := func(arguments ...string) string {
		t.Helper()
		output, err := start(arguments...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", arguments, err, output)
		}
		return string(output)
	}
	command("daemon", "start")
	defer start("daemon", "stop").Run()
	output := command("update", "--"+requestedFlag)
	for _, want := range []string{"stopped (pid", "sample backup kept", "updated 1.0 -> 1.1\n", "started (pid"} {
		if !strings.Contains(output, want) {
			t.Errorf("update output lacks %q:\n%s", want, output)
		}
	}
	result, err := readUpdateResult(filepath.Join(box.home, ".local", "state", sampleName, sampleName+".update-result.json"))
	if err != nil || result == nil || result.Outcome != UpdateOutcomeUpdated || result.From != "1.0" || result.To != "1.1" {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if status := command("status"); !strings.Contains(status, "daemon") {
		t.Errorf("status after update:\n%s", status)
	}
}

// TestUpdaterStartRunsTheUpdateInTheBackground starts an update the way a
// server does and waits for its result.
func TestUpdaterStartRunsTheUpdateInTheBackground(t *testing.T) {
	box := newSandbox(t)
	executable := installTestBinary(t)
	server := releasesServer(t)
	t.Setenv(programVariable, "1")
	t.Setenv(versionVariable, "1.0.0")
	t.Setenv(stagedVersionVariable, "1.1.0")
	t.Setenv(releasesVariable, server.URL)
	releaseAPIBase = server.URL
	defer func() { releaseAPIBase = release.DefaultAPIBase }()
	updater := newUpdater(testContext(t, "1.0.0", installation.Installation{Kind: installation.KindStandalone, Executable: executable}), instance.ModeDaemon)
	status, err := updater.Status(context.Background())
	if err != nil || !status.Available || status.Current != "1.0" || status.Latest != "1.1" || status.LatestError != "" || status.Blocked != "" || status.Pending {
		t.Fatalf("status before = %+v, %v", status, err)
	}
	requested, err := updater.Start()
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := updater.Start(); !errors.Is(err, ErrUpdatePending) {
		t.Errorf("second Start = %v, want ErrUpdatePending", err)
	}
	var last *UpdateResult
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if last, err = updater.Last(); err != nil || (last != nil && !last.Finished.Before(requested)) {
			break
		}
	}
	if err != nil || last == nil || last.Outcome != UpdateOutcomeUpdated {
		log, _ := os.ReadFile(filepath.Join(box.home, ".local", "state", sampleName, sampleName+".update.log"))
		t.Fatalf("last = %+v, %v\nlog:\n%s", last, err, log)
	}
	if status, err := updater.Status(context.Background()); err != nil || status.Pending || status.Last == nil {
		t.Errorf("status after = %+v, %v", status, err)
	}
	// Offline, the status still carries the result.
	server.Close()
	updater.checked = time.Time{}
	if status, err := updater.Status(context.Background()); err != nil || status.LatestError == "" || status.Available || status.Last == nil {
		t.Errorf("status offline = %+v, %v", status, err)
	}
}

// TestLatestVersionKeepsAFailedCheck checks once for callers that poll
// while the release API fails, and again after the failure expires.
func TestLatestVersionKeepsAFailedCheck(t *testing.T) {
	newSandbox(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(writer, "rate limited", http.StatusForbidden)
	}))
	defer server.Close()
	releaseAPIBase = server.URL
	defer func() { releaseAPIBase = release.DefaultAPIBase }()
	updater := newUpdater(testContext(t, "1.0.0", installation.Installation{Kind: installation.KindStandalone}), instance.ModeDaemon)
	for range 3 {
		if _, err := updater.latestVersion(context.Background()); err == nil {
			t.Fatal("latestVersion succeeded against a failing API")
		}
	}
	if count := requests.Load(); count != 1 {
		t.Errorf("requests within the failure lifetime = %d, want 1", count)
	}
	updater.checked = time.Now().Add(-latestFailureLifetime)
	if _, err := updater.latestVersion(context.Background()); err == nil || requests.Load() != 2 {
		t.Errorf("after the failure lifetime: %v, requests %d, want 2", err, requests.Load())
	}
	// A caller that is gone does not end the check.
	updater.checked = time.Time{}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := updater.latestVersion(cancelled); errors.Is(err, context.Canceled) {
		t.Errorf("check ended with its caller: %v", err)
	}
}
