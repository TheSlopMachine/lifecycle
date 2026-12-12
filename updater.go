package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/installation"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/privilege"
	"github.com/TheSlopMachine/lifecycle/process"
	"github.com/TheSlopMachine/lifecycle/release"
	"github.com/TheSlopMachine/lifecycle/text"
	"github.com/TheSlopMachine/lifecycle/version"
)

// UpdateBlock names why a server cannot update itself. Empty means it can.
type UpdateBlock string

const (
	// UpdateBlockContainer: the image owns the binary.
	UpdateBlockContainer UpdateBlock = "container"
	// UpdateBlockDevelopment: the build has no release version.
	UpdateBlockDevelopment UpdateBlock = "development"
	// UpdateBlockNoCommand: the package manager has no upgrade command, as
	// Nix.
	UpdateBlockNoCommand UpdateBlock = "no_command"
	// UpdateBlockUpdaterMissing: the package service runs without its
	// update agent.
	UpdateBlockUpdaterMissing UpdateBlock = "updater_missing"
	// UpdateBlockForeground: the server runs in the foreground, so nothing
	// would start it again.
	UpdateBlockForeground UpdateBlock = "foreground"
	// UpdateBlockNeedsRoot: the upgrade needs rights the server lacks.
	UpdateBlockNeedsRoot UpdateBlock = "needs_root"
)

// ErrUpdateBlocked matches UpdateBlockedError.
var ErrUpdateBlocked = errors.New("the server cannot update itself")

// ErrUpdatePending reports an update that started and has not finished.
var ErrUpdatePending = errors.New("an update is already running")

// UpdateBlockedError reports why Updater.Start refused.
type UpdateBlockedError struct {
	Block UpdateBlock
}

func (err *UpdateBlockedError) Error() string {
	return text.T("lifecycle.update.blocked", string(err.Block))
}

func (err *UpdateBlockedError) Unwrap() error { return ErrUpdateBlocked }

// UpdateOutcome is how a requested update ended.
type UpdateOutcome string

const (
	UpdateOutcomeUpdated UpdateOutcome = "updated"
	// UpdateOutcomeCurrent: the update found no newer version.
	UpdateOutcomeCurrent UpdateOutcome = "current"
	UpdateOutcomeFailed  UpdateOutcome = "failed"
)

// UpdateResult is the record of the last requested update.
type UpdateResult struct {
	Outcome UpdateOutcome `json:"outcome"`
	From    string        `json:"from"`
	// To is the version after the update. Empty when it failed before the
	// new version was known.
	To       string    `json:"to,omitempty"`
	Error    string    `json:"error,omitempty"`
	Finished time.Time `json:"finished"`
}

// UpdateStatus is what Updater.Status reports.
type UpdateStatus struct {
	Current string `json:"current"`
	// Latest is the version of the latest release. Empty when the check
	// failed.
	Latest string `json:"latest"`
	// LatestError is why the check for the latest release failed. The rest
	// of the status stands without it: a server that just updated reports
	// its result offline too.
	LatestError string `json:"latest_error,omitempty"`
	// Available reports a release newer than Current. A package repository
	// may publish it later than the release.
	Available bool `json:"available"`
	// Manager names the package manager of a package install. Empty for
	// any other install.
	Manager string `json:"manager"`
	// Blocked is empty when the server can update itself.
	Blocked UpdateBlock `json:"blocked"`
	// Pending reports an update that this server started and that has not
	// finished.
	Pending bool `json:"pending"`
	// Last is the result of the last requested update. Nil when none is
	// recorded.
	Last *UpdateResult `json:"last,omitempty"`
}

// UpdatePendingLifetime ends a pending update that never recorded its
// result, so the dashboard can start another one. A dashboard waits for a
// result as long.
const UpdatePendingLifetime = 30 * time.Minute

// The waits of the check for the latest release.
const (
	// latestReleaseLifetime keeps the latest release between checks: the
	// GitHub API limits requests without a token.
	latestReleaseLifetime = 10 * time.Minute
	// latestFailureLifetime keeps a failed check, so a dashboard that polls
	// neither waits for a blocked network nor exhausts the rate limit.
	latestFailureLifetime = time.Minute
	// latestCheckTimeout bounds one check.
	latestCheckTimeout = 10 * time.Second
)

// Updater lets a running server update itself. Serve gets it in Run when
// Update is enabled. A package service hands the update to its update
// agent. Any other daemon instance starts `update` in the background,
// which stops the server, updates and starts it again.
type Updater struct {
	current *Context
	mode    instance.Mode

	mutex     sync.Mutex
	requested time.Time

	// check serializes the checks for the latest release and guards their
	// result.
	check       sync.Mutex
	latest      string
	latestError error
	checked     time.Time
}

func newUpdater(current *Context, mode instance.Mode) *Updater {
	return &Updater{current: current, mode: mode}
}

// displayVersion writes a build version the way Version.String writes the
// latest one, so "1.1.0" and "1.1" never meet in one report. A development
// build stays as it is.
func displayVersion(build string) string {
	parsed, err := version.Parse(build)
	if err != nil {
		return build
	}
	return parsed.String()
}

// Status reports the versions and whether this server can update itself.
func (updater *Updater) Status(ctx context.Context) (UpdateStatus, error) {
	current := updater.current
	status := UpdateStatus{Current: displayVersion(current.Build.Version)}
	if manager := current.Installation.Manager; manager != nil {
		status.Manager = manager.Name
	}
	blocked, err := updater.block()
	if err != nil {
		return UpdateStatus{}, err
	}
	status.Blocked = blocked
	if latest, err := updater.latestVersion(ctx); err != nil {
		status.LatestError = err.Error()
	} else {
		status.Latest = latest.String()
		if running, err := version.Parse(status.Current); err == nil {
			status.Available = running.Compare(latest) < 0
		}
	}
	if status.Last, err = updater.Last(); err != nil {
		return UpdateStatus{}, err
	}
	updater.mutex.Lock()
	status.Pending = updater.pending(status.Last)
	updater.mutex.Unlock()
	return status, nil
}

// Start starts an update and returns when it was requested. The update
// stops this server: a result newer than that time tells that it ended.
func (updater *Updater) Start() (time.Time, error) {
	updater.mutex.Lock()
	defer updater.mutex.Unlock()
	last, err := updater.Last()
	if err != nil {
		return time.Time{}, err
	}
	if updater.pending(last) {
		return time.Time{}, ErrUpdatePending
	}
	blocked, err := updater.block()
	if err != nil {
		return time.Time{}, err
	}
	if blocked != "" {
		return time.Time{}, &UpdateBlockedError{Block: blocked}
	}
	service, err := updater.current.Supervisor()
	if err != nil {
		return time.Time{}, err
	}
	requested := time.Now().UTC()
	if service != nil {
		err = requestUpdate(updater.current)
	} else {
		err = startUpdateHelper(updater.current, requested)
	}
	if err != nil {
		return time.Time{}, err
	}
	updater.requested = requested
	return requested, nil
}

// Last returns the result of the last requested update, or nil when none
// is recorded.
func (updater *Updater) Last() (*UpdateResult, error) {
	path, err := updateResultPath(updater.current)
	if err != nil {
		return nil, err
	}
	return readUpdateResult(path)
}

// pending reports an update this server started that recorded no result
// yet. The caller holds the mutex.
func (updater *Updater) pending(last *UpdateResult) bool {
	if updater.requested.IsZero() || time.Since(updater.requested) >= UpdatePendingLifetime {
		return false
	}
	return last == nil || last.Finished.Before(updater.requested)
}

// latestVersion returns the version of the latest release. It checks at
// most once per latestReleaseLifetime, or per latestFailureLifetime after a
// failed check. Concurrent callers wait for one check.
func (updater *Updater) latestVersion(ctx context.Context) (version.Version, error) {
	updater.check.Lock()
	defer updater.check.Unlock()
	lifetime := latestReleaseLifetime
	if updater.latestError != nil {
		lifetime = latestFailureLifetime
	}
	if updater.checked.IsZero() || time.Since(updater.checked) >= lifetime {
		// A caller that goes away must not end the check: its result
		// serves every caller until it expires.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), latestCheckTimeout)
		defer cancel()
		found, err := releaseClient(updater.current.Program).Latest(ctx)
		if errors.Is(err, release.ErrNoRelease) {
			err = errors.New(text.T("lifecycle.update.no_release"))
		}
		updater.latest, updater.latestError, updater.checked = found.Tag, err, time.Now()
	}
	if updater.latestError != nil {
		return version.Version{}, updater.latestError
	}
	parsed, err := version.Parse(updater.latest)
	if err != nil {
		return version.Version{}, text.Wrap(err, "lifecycle.update.bad_tag", updater.latest)
	}
	return parsed, nil
}

// block returns why this server cannot update itself, or empty.
func (updater *Updater) block() (UpdateBlock, error) {
	current := updater.current
	if current.Installation.Kind == installation.KindContainer {
		return UpdateBlockContainer, nil
	}
	if _, err := version.Parse(current.Build.Version); err != nil {
		return UpdateBlockDevelopment, nil
	}
	manager := current.Installation.Manager
	if manager != nil && len(manager.Commands) == 0 {
		return UpdateBlockNoCommand, nil
	}
	service, err := current.Supervisor()
	if err != nil {
		return "", err
	}
	if service != nil {
		runs, err := updateAgentRuns(current)
		if err != nil || !runs {
			return UpdateBlockUpdaterMissing, err
		}
		return "", nil
	}
	if !current.Program.hasDaemon() || updater.mode != instance.ModeDaemon {
		return UpdateBlockForeground, nil
	}
	if manager != nil {
		if manager.Privileged && !privilege.IsRoot() {
			return UpdateBlockNeedsRoot, nil
		}
		return "", nil
	}
	writable, err := directoryWritable(filepath.Dir(current.Installation.Executable))
	if err != nil || !writable {
		return UpdateBlockNeedsRoot, err
	}
	return "", nil
}

// directoryWritable reports whether the process may create files in
// directory, as a release swap does next to the binary.
func directoryWritable(directory string) (bool, error) {
	probe, err := os.CreateTemp(directory, ".update-check-*")
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check %s: %w", directory, err)
	}
	name := probe.Name()
	return true, errors.Join(probe.Close(), os.Remove(name))
}

// startUpdateHelper starts `update --requested` in the background. The
// helper stops the server, so the server first releases its children.
func startUpdateHelper(current *Context, requested time.Time) error {
	logPath, err := updateLogPath(current)
	if err != nil {
		return err
	}
	if err := current.Layout().EnsureParentDirectory(logPath); err != nil {
		return err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", logPath, err)
	}
	defer logFile.Close()
	executable := current.Installation.Executable
	child := exec.Command(executable, "update", "--"+requestedFlag)
	child.Stdout = logFile
	child.Stderr = logFile
	child.SysProcAttr = process.DetachedAttributes()
	restore, err := process.ReleaseChildren()
	if err != nil {
		return err
	}
	if err := child.Start(); err != nil {
		return errors.Join(text.Wrap(err, "lifecycle.update.handoff_start", executable), restore())
	}
	go func() {
		// The helper records its own outcome, so its exit status adds nothing.
		_ = child.Wait()
		// A copy of a hand-off may run the update after the helper exits. A
		// result while the server still runs means the update left it alone:
		// its children get their limit back.
		awaitUpdateResult(current, requested)
		if err := restore(); err != nil {
			fmt.Fprintf(current.Errors, "restore the limits of the server's children: %v\n", err)
		}
	}()
	return nil
}

// awaitUpdateResult returns when the update requested at requested records
// its result, or when the request expires.
func awaitUpdateResult(current *Context, requested time.Time) {
	path, err := updateResultPath(current)
	if err != nil {
		fmt.Fprintf(current.Errors, "wait for the update result: %v\n", err)
		return
	}
	for time.Since(requested) < UpdatePendingLifetime {
		result, err := readUpdateResult(path)
		if err != nil {
			fmt.Fprintf(current.Errors, "wait for the update result: %v\n", err)
		}
		if result != nil && !result.Finished.Before(requested) {
			return
		}
		time.Sleep(updateRequestInterval)
	}
}

// updateResultPath returns the record of the last requested update. The
// update agent of a package service runs as root and writes it to its
// runtime directory; any other update writes it to the state directory.
func updateResultPath(current *Context) (string, error) {
	service, err := current.Supervisor()
	if err != nil {
		return "", err
	}
	if service != nil {
		directory, err := updateRuntimeDirectory(current.Name)
		if err != nil {
			return "", err
		}
		return filepath.Join(directory, updateResultFile), nil
	}
	return current.Layout().File(directories.State, current.Name+".update-result.json")
}

// recordUpdate writes the result of a requested update.
func recordUpdate(current *Context, report updateReport, cause error) error {
	path, err := updateResultPath(current)
	if err != nil {
		return err
	}
	return writeUpdateResult(path, report, cause)
}

func writeUpdateResult(path string, report updateReport, cause error) error {
	result := UpdateResult{Outcome: UpdateOutcomeCurrent, From: report.from, To: report.to, Finished: time.Now().UTC()}
	switch {
	case cause != nil:
		result.Outcome, result.Error = UpdateOutcomeFailed, cause.Error()
	case report.changed:
		result.Outcome = UpdateOutcomeUpdated
	}
	content, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode the update result: %w", err)
	}
	// A new file renamed into place: a reader never sees half a record.
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write the update result: %w", err)
	}
	_, writeErr := file.Write(content)
	if err := errors.Join(writeErr, file.Chmod(0o644), file.Close()); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", file.Name(), err), os.Remove(file.Name()))
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", path, err), os.Remove(file.Name()))
	}
	return nil
}

func readUpdateResult(path string) (*UpdateResult, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var result UpdateResult
	if err := json.Unmarshal(content, &result); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return &result, nil
}

// updateRuntimeDirectory holds the lock and the result of the update agent.
// Root owns it; the service user reads it. The system clears it at boot.
func updateRuntimeDirectory(name string) (string, error) {
	switch runtime.GOOS {
	case "linux":
		return "/run/" + name + "-update", nil
	case "freebsd":
		return "/var/run/" + name + "-update", nil
	}
	return "", fmt.Errorf("%s: no update agent on this operating system", runtime.GOOS)
}
