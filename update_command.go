package lifecycle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/installation"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/packagemanager"
	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/privilege"
	"github.com/TheSlopMachine/lifecycle/process"
	"github.com/TheSlopMachine/lifecycle/release"
	"github.com/TheSlopMachine/lifecycle/supervisor"
	"github.com/TheSlopMachine/lifecycle/text"
	"github.com/TheSlopMachine/lifecycle/version"
)

// stagedCheckTimeout bounds each run of a new binary before it replaces
// the old one, and the migration after it.
const stagedCheckTimeout = 15 * time.Second

// releaseAPIBase is the GitHub API root of update. Tests replace it.
var releaseAPIBase = release.DefaultAPIBase

// The hidden flags of update.
const (
	// requestedFlag records the result for the dashboard: Updater.Start
	// passes it.
	requestedFlag = "requested"
	// beforeUpdateFlag runs only the Before hook and prints its notes.
	// An update that runs as root runs the hook this way, as the owner of
	// the configuration file.
	beforeUpdateFlag = "before-update"
)

// updateOptions are the flags of update.
type updateOptions struct {
	check, force bool
	relocated    handoff
	requested    bool
	beforeUpdate bool
}

// updateReport tells what an update did. To is the version the installed
// binary reports afterwards.
type updateReport struct {
	from      string
	to        string
	changed   bool
	handedOff bool
}

func newUpdateCommand(program *Program) *cobra.Command {
	var options updateOptions
	command := &cobra.Command{
		Use:     "update",
		Short:   text.T("lifecycle.update.short"),
		Long:    updateLongText(program),
		Example: fmt.Sprintf("  %[1]s update --check\n  %[1]s update", program.name),
		GroupID: GroupMaintain,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			current := ContextOf(command)
			if options.beforeUpdate {
				return printBeforeUpdateNotes(command.Context(), current)
			}
			report, err := runUpdate(command.Context(), current, options)
			if !options.requested || report.handedOff {
				return err
			}
			return errors.Join(err, recordUpdate(current, report, err))
		},
	}
	addHandoffFlags(command, &options.relocated)
	annotate(command, annotationRoot, rootPackageManager)
	flags := command.Flags()
	flags.BoolVar(&options.check, "check", false, text.T("lifecycle.update.flag.check"))
	flags.BoolVar(&options.force, "force", false, text.T("lifecycle.update.flag.force"))
	flags.BoolVar(&options.requested, requestedFlag, false, "")
	flags.BoolVar(&options.beforeUpdate, beforeUpdateFlag, false, "")
	_ = flags.MarkHidden(requestedFlag)
	_ = flags.MarkHidden(beforeUpdateFlag)
	return command
}

func updateLongText(program *Program) string {
	var paragraphs []string
	paragraphs = append(paragraphs, text.T("lifecycle.update.long", program.update.repository))
	verify := text.T("lifecycle.update.long.verify", program.name)
	if program.configuration != nil {
		verify += " " + text.T("lifecycle.update.long.configuration")
	}
	paragraphs = append(paragraphs, verify)
	if program.hasDaemon() {
		paragraphs = append(paragraphs, text.T("lifecycle.update.long.daemon"))
	} else if program.server != nil {
		paragraphs = append(paragraphs, text.T("lifecycle.update.long.server"))
	} else {
		paragraphs = append(paragraphs, text.T("lifecycle.update.long.container"))
	}
	manager := text.T("lifecycle.update.long.manager")
	if program.hasDaemon() {
		manager += " " + text.T("lifecycle.update.long.manager_service")
	}
	paragraphs = append(paragraphs, manager)
	return strings.Join(paragraphs, "\n\n")
}

// releaseClient returns the client of the releases of program.
func releaseClient(program *Program) release.Client {
	return release.Client{
		Repository: program.update.repository,
		UserAgent:  program.name + "-updater",
		APIBase:    releaseAPIBase,
	}
}

func runUpdate(ctx context.Context, current *Context, options updateOptions) (updateReport, error) {
	build := current.Build.Version
	report := updateReport{from: build}
	if current.Installation.Kind == installation.KindContainer {
		return report, errors.New(text.T("lifecycle.update.container"))
	}
	currentVersion, currentErr := version.Parse(build)
	if currentErr != nil && !options.force && !options.check {
		return report, errors.New(text.T("lifecycle.update.development_build", build))
	}
	if current.Installation.Manager != nil && !options.check {
		return updateWithManager(ctx, current, options)
	}
	client := releaseClient(current.Program)
	latest, err := client.Latest(ctx)
	if errors.Is(err, release.ErrNoRelease) {
		return report, errors.New(text.T("lifecycle.update.no_release"))
	}
	if err != nil {
		return report, err
	}
	latestVersion, err := version.Parse(latest.Tag)
	if err != nil {
		return report, text.Wrap(err, "lifecycle.update.bad_tag", latest.Tag)
	}
	order := -1
	if currentErr == nil {
		order = currentVersion.Compare(latestVersion)
	}
	output := current.Output
	if options.check {
		switch {
		case currentErr != nil:
			fmt.Fprintln(output, text.T("lifecycle.update.latest_development", latestVersion, build))
		case order < 0:
			fmt.Fprintln(output, text.T("lifecycle.update.available", build, latestVersion))
		case order == 0:
			fmt.Fprintln(output, text.T("lifecycle.update.up_to_date", build))
		default:
			fmt.Fprintln(output, text.T("lifecycle.update.newer", build, latestVersion))
		}
		return report, nil
	}
	if order >= 0 && !options.force {
		if order == 0 {
			fmt.Fprintln(output, text.T("lifecycle.update.up_to_date", build))
		} else {
			fmt.Fprintln(output, text.T("lifecycle.update.newer_force", build, latestVersion))
		}
		report.to = displayVersion(build)
		return report, nil
	}
	return updateFromRelease(ctx, current, client, latest, latestVersion)
}

// updateFromRelease replaces the binary with the one of a GitHub release.
func updateFromRelease(ctx context.Context, current *Context, client release.Client, latest release.Release, latestVersion version.Version) (updateReport, error) {
	report := updateReport{from: displayVersion(current.Build.Version)}
	name := current.Name
	executable := current.Installation.Executable
	assetName := packaging.AssetName(name, runtime.GOOS, runtime.GOARCH)
	assetURL, found := latest.Assets[assetName]
	if !found {
		return report, errors.New(text.T("lifecycle.update.no_asset", latest.Tag, assetName))
	}
	checksumsURL, found := latest.Assets[packaging.ChecksumsAssetName]
	if !found {
		return report, errors.New(text.T("lifecycle.update.no_checksums", latest.Tag, packaging.ChecksumsAssetName))
	}
	server, err := serverControlFor(current)
	if err != nil {
		return report, err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.update.downloading", latest.Tag))
	archive, err := client.Download(ctx, assetURL, release.MaxArchiveBytes)
	if err != nil {
		return report, err
	}
	checksums, err := client.Download(ctx, checksumsURL, release.MaxChecksumBytes)
	if err != nil {
		return report, err
	}
	if err := release.VerifyChecksum(checksums, assetName, archive); err != nil {
		return report, err
	}
	binary, err := release.ExtractBinary(archive, packaging.BinaryName(name, runtime.GOOS))
	if err != nil {
		return report, err
	}
	staging, err := release.Stage(executable, binary)
	if err != nil {
		return report, err
	}
	discard := func(cause error) error {
		return errors.Join(cause, release.Discard(staging))
	}
	if err := verifyStagedBinary(ctx, current, staging, latestVersion); err != nil {
		return report, discard(err)
	}
	// The swap waits for the server to exit: a server that does not stop
	// leaves the old binary in place.
	if err := server.stop(); err != nil {
		return report, discard(text.Wrap(err, "lifecycle.update.not_applied"))
	}
	restore := func(cause error) error {
		return server.resume(executable, discard(cause))
	}
	notes, err := beforeUpdate(ctx, current)
	if err != nil {
		return report, restore(err)
	}
	previous, err := release.Swap(executable, staging)
	if err != nil {
		return report, restore(err)
	}
	report.to, report.changed = latestVersion.String(), true
	fmt.Fprintln(current.Output, text.T("lifecycle.update.done", report.from, latestVersion))
	if previous != "" {
		fmt.Fprintln(current.Output, text.T("lifecycle.update.previous", previous))
	}
	return report, finishUpdate(ctx, current, executable, notes, server)
}

// updateWithManager upgrades the package with the package manager that
// installed it. The repository of the package decides which version is the
// latest. A manager that cannot replace a running program gets the update
// from a copy of the binary: the first call hands off, the copy upgrades.
func updateWithManager(ctx context.Context, current *Context, options updateOptions) (updateReport, error) {
	build := current.Build.Version
	report := updateReport{from: displayVersion(build)}
	manager := current.Installation.Manager
	switch {
	case len(manager.Commands) == 0:
		return report, errors.New(text.T("lifecycle.update.packaged", manager.Name))
	case !manager.ReplacesRunning && options.relocated.parent == 0:
		if err := handOff(current, options.requested); err != nil {
			return report, err
		}
		report.handedOff = true
		return report, nil
	case options.relocated.parent != 0:
		if err := process.WaitExit(options.relocated.parent, handoffExitTimeout); err != nil {
			return report, text.Wrap(err, "lifecycle.update.handoff_wait", options.relocated.parent)
		}
	}
	server, err := serverControlFor(current)
	if err != nil {
		return report, err
	}
	executable := current.Installation.Executable
	if err := server.stop(); err != nil {
		return report, text.Wrap(err, "lifecycle.update.not_applied")
	}
	notes, err := beforeUpdate(ctx, current)
	if err != nil {
		return report, server.resume(executable, err)
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.update.via_manager", manager.Name, manager.CommandLine()))
	upgradeErr := manager.Upgrade(ctx, packagemanager.Terminal{Input: current.Input, Output: current.Output, Errors: current.Errors})
	if server.service == nil && current.Configuration != nil {
		// Root returns to the owner of the configuration before the server
		// starts again. A supervisor needs root to start the service.
		upgradeErr = errors.Join(upgradeErr, privilege.RunAsOwner(current.Configuration.Path))
	}
	if upgradeErr != nil {
		return report, server.resume(executable, upgradeErr)
	}
	binary, err := installedBinary(current)
	if err != nil {
		return report, server.resume(executable, err)
	}
	reported, err := reportedVersion(ctx, current, binary)
	if err != nil {
		return report, server.resume(binary, err)
	}
	report.to = reported.String()
	if previous, err := version.Parse(build); err == nil && previous == reported {
		fmt.Fprintln(current.Output, text.T("lifecycle.update.no_new_package", build, manager.Name))
	} else {
		report.changed = true
		fmt.Fprintln(current.Output, text.T("lifecycle.update.done", build, reported))
	}
	return report, finishUpdate(ctx, current, binary, notes, server)
}

// installedBinary returns the binary after an upgrade. A manager that moves
// the binary leaves the new one behind a link or a shim in PATH; the other
// managers replace the file in place.
func installedBinary(current *Context) (string, error) {
	manager := current.Installation.Manager
	if manager == nil || !manager.MovesBinary {
		return current.Installation.Executable, nil
	}
	binary, err := exec.LookPath(packaging.BinaryName(current.Name, runtime.GOOS))
	if err != nil {
		return "", text.Wrap(err, "lifecycle.update.not_in_path", current.Name)
	}
	return binary, nil
}

// finishUpdate prints the hook notes, migrates the configuration with the
// new binary as the owner of the file and starts the server again.
func finishUpdate(ctx context.Context, current *Context, binary string, notes []string, server serverControl) error {
	for _, note := range notes {
		fmt.Fprintln(current.Output, note)
	}
	if current.Program.configuration != nil {
		if _, err := runBinary(ctx, current, binary, binaryRun{asOwner: true, timeout: stagedCheckTimeout}, "config", "migrate"); err != nil {
			return text.Wrap(err, "lifecycle.update.migration_failed")
		}
	}
	if err := server.start(binary); err != nil {
		return text.Wrap(err, "lifecycle.update.restart_failed")
	}
	return nil
}

// beforeUpdate runs the Before hook. Root runs it in a child process as
// the owner of the configuration file when Configuration is enabled: the
// hook writes files of the instance, and their owner controls the
// directories they sit in.
func beforeUpdate(ctx context.Context, current *Context) ([]string, error) {
	hook := current.Program.update.before
	if hook == nil {
		return nil, nil
	}
	if !privilege.IsRoot() || current.Configuration == nil {
		return hook(ctx, current)
	}
	output, err := runBinary(ctx, current, current.Installation.Executable, binaryRun{asOwner: true}, "update", "--"+beforeUpdateFlag)
	if err != nil {
		return nil, err
	}
	if output.errors != "" {
		fmt.Fprint(current.Errors, output.errors)
	}
	return strings.FieldsFunc(output.standard, func(character rune) bool { return character == '\n' }), nil
}

// printBeforeUpdateNotes runs the Before hook for beforeUpdate and prints
// one note per line.
func printBeforeUpdateNotes(ctx context.Context, current *Context) error {
	hook := current.Program.update.before
	if hook == nil {
		return nil
	}
	notes, err := hook(ctx, current)
	if err != nil {
		return err
	}
	for _, note := range notes {
		fmt.Fprintln(current.Output, strings.ReplaceAll(note, "\n", " "))
	}
	return nil
}

// serverControl stops the server of the instance for an update and starts
// it again: through the supervisor of a package service, else as a
// background server. Running is false when no server runs: the update
// starts none.
type serverControl struct {
	current *Context
	service supervisor.Supervisor
	running bool
}

// serverControlFor inspects the server. A server in the foreground blocks
// the update. A package service needs root to stop and start.
func serverControlFor(current *Context) (serverControl, error) {
	control := serverControl{current: current}
	if current.Program.server == nil {
		return control, nil
	}
	if !current.Program.hasDaemon() {
		holder, held, err := current.Instance()
		if err != nil {
			return serverControl{}, err
		}
		if held {
			return serverControl{}, errors.New(text.T("lifecycle.update.running", holder.Mode, holder.PID))
		}
		return control, nil
	}
	service, err := current.Supervisor()
	if err != nil {
		return serverControl{}, err
	}
	control.service = service
	if service == nil {
		control.running, err = backgroundServerRuns(current)
		return control, err
	}
	if !privilege.IsRoot() {
		return serverControl{}, errors.New(text.T("lifecycle.update.service_root", current.Name))
	}
	if control.running, err = service.Active(); err != nil || control.running {
		return control, err
	}
	// A server outside the stopped service still holds the instance.
	holder, held, err := current.Instance()
	if err != nil {
		return serverControl{}, err
	}
	if held {
		return serverControl{}, errors.New(text.T("lifecycle.update.running", holder.Mode, holder.PID))
	}
	return control, nil
}

func (control serverControl) stop() error {
	if !control.running {
		return nil
	}
	if control.service == nil {
		_, err := stopBackground(control.current)
		return err
	}
	if err := control.service.Stop(); err != nil {
		return err
	}
	fmt.Fprintln(control.current.Output, text.T("lifecycle.daemon.service_stopped", control.service.Kind()))
	return nil
}

// start starts the server that stop stopped, from binary.
func (control serverControl) start(binary string) error {
	if !control.running {
		return nil
	}
	if control.service == nil {
		return startBackground(control.current, binary)
	}
	return runServiceAction(control.current, control.service, control.service.Start)
}

// resume starts the server again after a failed step. It returns cause,
// joined with the start failure.
func (control serverControl) resume(binary string, cause error) error {
	if err := control.start(binary); err != nil {
		return errors.Join(cause, text.Wrap(err, "lifecycle.update.restore_failed"))
	}
	return cause
}

// backgroundServerRuns reports whether a background server holds the
// instance lock. A server in the foreground blocks the update.
func backgroundServerRuns(current *Context) (bool, error) {
	holder, held, err := current.Instance()
	if err != nil {
		return false, err
	}
	if held && holder.Mode != instance.ModeDaemon {
		return false, errors.New(text.T("lifecycle.update.running", holder.Mode, holder.PID))
	}
	return held, nil
}

// verifyStagedBinary runs the new binary before anything is replaced: it
// must report the release version and accept the configuration file. A
// wrong platform, a corrupt file or a configuration it cannot migrate
// fails here.
func verifyStagedBinary(ctx context.Context, current *Context, staging string, expected version.Version) error {
	reported, err := reportedVersion(ctx, current, staging)
	if err != nil {
		return err
	}
	if reported != expected {
		return errors.New(text.T("lifecycle.update.binary_version", reported, expected))
	}
	if current.Program.configuration != nil {
		if output, err := runBinary(ctx, current, staging, binaryRun{timeout: stagedCheckTimeout}, "config", "migrate", "--check"); err != nil {
			return errors.New(text.T("lifecycle.update.configuration_check", output.combined()))
		}
	}
	return nil
}

// reportedVersion runs "binary version" and returns the version it prints.
func reportedVersion(ctx context.Context, current *Context, binary string) (version.Version, error) {
	output, err := runBinary(ctx, current, binary, binaryRun{timeout: stagedCheckTimeout}, "version")
	if err != nil {
		return version.Version{}, text.Wrap(err, "lifecycle.update.binary_no_run")
	}
	line, _, _ := strings.Cut(output.standard, "\n")
	line = strings.TrimSpace(line)
	reported, err := version.Parse(strings.TrimPrefix(line, packaging.VersionLinePrefix(current.Name)))
	if err != nil {
		return version.Version{}, text.Wrap(err, "lifecycle.update.binary_report", line)
	}
	return reported, nil
}

// binaryRun says how runBinary runs another build of the program.
type binaryRun struct {
	// asOwner runs it as the owner of the configuration file when the
	// process is root.
	asOwner bool
	// timeout bounds the run. Zero leaves it to the context.
	timeout time.Duration
}

// binaryOutput is what another build of the program printed.
type binaryOutput struct {
	standard string
	errors   string
}

func (output binaryOutput) combined() string {
	return strings.TrimSpace(output.standard + output.errors)
}

// runBinary runs another build of the program. It sees the same
// environment, so it resolves the same instance.
func runBinary(ctx context.Context, current *Context, binary string, how binaryRun, arguments ...string) (binaryOutput, error) {
	if how.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, how.timeout)
		defer cancel()
	}
	command := exec.CommandContext(ctx, binary, arguments...)
	command.Env = os.Environ()
	if how.asOwner && current.Configuration != nil {
		if err := privilege.CommandAsOwner(command, current.Configuration.Path); err != nil {
			return binaryOutput{}, err
		}
	}
	var standard, errorOutput bytes.Buffer
	command.Stdout = &standard
	command.Stderr = &errorOutput
	err := command.Run()
	output := binaryOutput{standard: standard.String(), errors: errorOutput.String()}
	if err != nil {
		return output, fmt.Errorf("%s %s: %w: %s", binary, strings.Join(arguments, " "), err, output.combined())
	}
	return output, nil
}
