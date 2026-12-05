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
	"github.com/TheSlopMachine/lifecycle/text"
	"github.com/TheSlopMachine/lifecycle/version"
)

// stagedCheckTimeout bounds each run of a new binary before it replaces
// the old one.
const stagedCheckTimeout = 15 * time.Second

// releaseAPIBase is the GitHub API root of update. Tests replace it.
var releaseAPIBase = release.DefaultAPIBase

func newUpdateCommand(program *Program) *cobra.Command {
	var check, force bool
	var relocated handoff
	command := &cobra.Command{
		Use:     "update",
		Short:   text.T("lifecycle.update.short"),
		Long:    text.T("lifecycle.update.long", program.Repository, program.Name),
		Example: fmt.Sprintf("  %[1]s update --check\n  %[1]s update", program.Name),
		GroupID: GroupMaintain,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return runUpdate(command.Context(), ContextOf(command), check, force, relocated)
		},
	}
	addHandoffFlags(command, &relocated)
	annotate(command, annotationRoot, rootPackageManager)
	command.Flags().BoolVar(&check, "check", false, text.T("lifecycle.update.flag.check"))
	command.Flags().BoolVar(&force, "force", false, text.T("lifecycle.update.flag.force"))
	return command
}

func runUpdate(ctx context.Context, current *Context, check, force bool, relocated handoff) error {
	if current.Installation.Kind == installation.KindContainer {
		return errors.New(text.T("lifecycle.update.container"))
	}
	build := current.Program.Build.Version
	currentVersion, currentErr := version.Parse(build)
	if currentErr != nil && !force && !check {
		return errors.New(text.T("lifecycle.update.development_build", build))
	}
	if current.Installation.Manager != nil && !check {
		return updateWithManager(ctx, current, build, relocated)
	}
	client := release.Client{
		Repository: current.Program.Repository,
		UserAgent:  current.Program.Name + "-updater",
		APIBase:    releaseAPIBase,
	}
	latest, err := client.Latest(ctx)
	if errors.Is(err, release.ErrNoRelease) {
		return errors.New(text.T("lifecycle.update.no_release"))
	}
	if err != nil {
		return err
	}
	latestVersion, err := version.Parse(latest.Tag)
	if err != nil {
		return text.Wrap(err, "lifecycle.update.bad_tag", latest.Tag)
	}
	order := -1
	if currentErr == nil {
		order = currentVersion.Compare(latestVersion)
	}
	output := current.Output
	if check {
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
		return nil
	}
	if order >= 0 && !force {
		if order == 0 {
			fmt.Fprintln(output, text.T("lifecycle.update.up_to_date", build))
		} else {
			fmt.Fprintln(output, text.T("lifecycle.update.newer_force", build, latestVersion))
		}
		return nil
	}
	return updateFromRelease(ctx, current, client, latest, latestVersion)
}

// updateFromRelease replaces the binary with the one of a GitHub release.
func updateFromRelease(ctx context.Context, current *Context, client release.Client, latest release.Release, latestVersion version.Version) error {
	name := current.Program.Name
	executable := current.Installation.Executable
	assetName := packaging.AssetName(name, runtime.GOOS, runtime.GOARCH)
	assetURL, found := latest.Assets[assetName]
	if !found {
		return errors.New(text.T("lifecycle.update.no_asset", latest.Tag, assetName))
	}
	checksumsURL, found := latest.Assets[packaging.ChecksumsAssetName]
	if !found {
		return errors.New(text.T("lifecycle.update.no_checksums", latest.Tag, packaging.ChecksumsAssetName))
	}
	restartServer, err := backgroundServerRuns(current)
	if err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.update.downloading", latest.Tag))
	archive, err := client.Download(ctx, assetURL, release.MaxArchiveBytes)
	if err != nil {
		return err
	}
	checksums, err := client.Download(ctx, checksumsURL, release.MaxChecksumBytes)
	if err != nil {
		return err
	}
	if err := release.VerifyChecksum(checksums, assetName, archive); err != nil {
		return err
	}
	binary, err := release.ExtractBinary(archive, packaging.BinaryName(name, runtime.GOOS))
	if err != nil {
		return err
	}
	staging, err := release.Stage(executable, binary)
	if err != nil {
		return err
	}
	discard := func(cause error) error {
		return errors.Join(cause, release.Discard(staging))
	}
	if err := verifyStagedBinary(ctx, current, staging, latestVersion); err != nil {
		return discard(err)
	}
	// The swap waits for the server to exit: a server that does not stop
	// leaves the old binary in place.
	if restartServer {
		if _, err := stopBackground(current); err != nil {
			return discard(text.Wrap(err, "lifecycle.update.not_applied"))
		}
	}
	restore := func(cause error) error {
		return resumeServer(current, executable, restartServer, discard(cause))
	}
	notes, err := beforeUpdate(ctx, current)
	if err != nil {
		return restore(err)
	}
	previous, err := release.Swap(executable, staging)
	if err != nil {
		return restore(err)
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.update.done", current.Program.Build.Version, latestVersion))
	if previous != "" {
		fmt.Fprintln(current.Output, text.T("lifecycle.update.previous", previous))
	}
	return finishUpdate(ctx, current, executable, notes, restartServer)
}

// updateWithManager upgrades the package with the package manager that
// installed it. The repository of the package decides which version is the
// latest. A manager that cannot replace a running program gets the update
// from a copy of the binary: the first call hands off, the copy upgrades.
func updateWithManager(ctx context.Context, current *Context, build string, relocated handoff) error {
	manager := current.Installation.Manager
	switch {
	case len(manager.Commands) == 0:
		return errors.New(text.T("lifecycle.update.packaged", manager.Name))
	case !manager.ReplacesRunning && relocated.parent == 0:
		return handOff(current)
	case relocated.parent != 0:
		if err := process.WaitExit(relocated.parent, handoffExitTimeout); err != nil {
			return text.Wrap(err, "lifecycle.update.handoff_wait", relocated.parent)
		}
	}
	// The package scripts restart an installed service themselves.
	service, err := current.Supervisor()
	if err != nil {
		return err
	}
	restartServer := false
	if service == nil {
		if restartServer, err = backgroundServerRuns(current); err != nil {
			return err
		}
	}
	executable := current.Installation.Executable
	if restartServer {
		if _, err := stopBackground(current); err != nil {
			return text.Wrap(err, "lifecycle.update.not_applied")
		}
	}
	notes, err := beforeUpdate(ctx, current)
	if err != nil {
		return resumeServer(current, executable, restartServer, err)
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.update.via_manager", manager.Name, manager.CommandLine()))
	upgradeErr := manager.Upgrade(ctx, packagemanager.Terminal{Input: current.Input, Output: current.Output, Errors: current.Errors})
	// Root returns to the owner of the configuration before the server
	// starts again.
	upgradeErr = errors.Join(upgradeErr, privilege.RunAsOwner(current.Configuration.Path))
	if upgradeErr != nil {
		return resumeServer(current, executable, restartServer, upgradeErr)
	}
	// A manager can move the binary: Homebrew and Nix keep one directory per
	// version, behind a link in PATH.
	binary, err := exec.LookPath(packaging.BinaryName(current.Program.Name, runtime.GOOS))
	if err != nil {
		return resumeServer(current, executable, restartServer, text.Wrap(err, "lifecycle.update.not_in_path", current.Program.Name))
	}
	reported, err := reportedVersion(ctx, current, binary)
	if err != nil {
		return resumeServer(current, binary, restartServer, err)
	}
	if previous, err := version.Parse(build); err == nil && previous == reported {
		fmt.Fprintln(current.Output, text.T("lifecycle.update.no_new_package", build, manager.Name))
	} else {
		fmt.Fprintln(current.Output, text.T("lifecycle.update.done", build, reported))
	}
	return finishUpdate(ctx, current, binary, notes, restartServer)
}

// finishUpdate prints the hook notes, migrates the configuration with the
// new binary and starts the server again.
func finishUpdate(ctx context.Context, current *Context, binary string, notes []string, restartServer bool) error {
	for _, note := range notes {
		fmt.Fprintln(current.Output, note)
	}
	if _, err := runBinary(ctx, current, binary, "config", "migrate"); err != nil {
		return text.Wrap(err, "lifecycle.update.migration_failed")
	}
	if !restartServer {
		return nil
	}
	if err := startBackground(current, binary); err != nil {
		return text.Wrap(err, "lifecycle.update.restart_failed")
	}
	return nil
}

func beforeUpdate(ctx context.Context, current *Context) ([]string, error) {
	if hook := current.Program.Hooks.BeforeUpdate; hook != nil {
		return hook(ctx, current)
	}
	return nil, nil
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

// resumeServer starts the background server that the update stopped, on
// executable, after a failed step. It returns cause, joined with the start
// failure.
func resumeServer(current *Context, executable string, restart bool, cause error) error {
	if !restart {
		return cause
	}
	if err := startBackground(current, executable); err != nil {
		return errors.Join(cause, text.Wrap(err, "lifecycle.update.restore_failed"))
	}
	return cause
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
	if output, err := runBinary(ctx, current, staging, "config", "migrate", "--check"); err != nil {
		return errors.New(text.T("lifecycle.update.configuration_check", strings.TrimSpace(output)))
	}
	return nil
}

// reportedVersion runs "binary version" and returns the version it prints.
func reportedVersion(ctx context.Context, current *Context, binary string) (version.Version, error) {
	output, err := runBinary(ctx, current, binary, "version")
	if err != nil {
		return version.Version{}, text.Wrap(err, "lifecycle.update.binary_no_run")
	}
	line, _, _ := strings.Cut(output, "\n")
	line = strings.TrimSpace(line)
	reported, err := version.Parse(strings.TrimPrefix(line, packaging.VersionLinePrefix(current.Program.Name)))
	if err != nil {
		return version.Version{}, text.Wrap(err, "lifecycle.update.binary_report", line)
	}
	return reported, nil
}

// runBinary runs another build of the program and returns its combined
// output. It sees the same environment, so it resolves the same instance.
func runBinary(ctx context.Context, current *Context, binary string, arguments ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, stagedCheckTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, binary, arguments...)
	command.Env = os.Environ()
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Run(); err != nil {
		return output.String(), fmt.Errorf("%s %s: %w: %s", binary, strings.Join(arguments, " "), err, strings.TrimSpace(output.String()))
	}
	return output.String(), nil
}
