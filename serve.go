package lifecycle

import (
	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/process"
	"github.com/TheSlopMachine/lifecycle/text"
)

func newServeCommand(program *Program) *cobra.Command {
	var launchedBy string
	command := &cobra.Command{
		Use:     "serve",
		Short:   text.T("lifecycle.serve.short"),
		Long:    serveLongText(program),
		GroupID: GroupRun,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			mode := instance.ModeForeground
			if launchedBy == packaging.LaunchedByDaemon {
				mode = instance.ModeDaemon
			}
			return serve(ContextOf(command), command, mode)
		},
	}
	command.Flags().StringVar(&launchedBy, packaging.LaunchedByFlag, "", "")
	_ = command.Flags().MarkHidden(packaging.LaunchedByFlag)
	return command
}

func serveLongText(program *Program) string {
	longText := text.T("lifecycle.serve.long")
	if program.configuration != nil {
		longText += "\n\n" + text.T("lifecycle.serve.long.configuration", program.name)
	}
	return longText
}

// serve runs the program server under the instance lock. Stop requests
// count from the start: one during startup ends the server right after it
// starts, never in the middle of a migration.
func serve(current *Context, command *cobra.Command, mode instance.Mode) error {
	ctx, stop, err := process.ShutdownContext(command.Context(), current.Name)
	if err != nil {
		return err
	}
	defer stop()
	if err := process.ContainChildren(); err != nil {
		return err
	}
	lockPath, err := current.LockPath()
	if err != nil {
		return err
	}
	if err := current.Layout().EnsureParentDirectory(lockPath); err != nil {
		return err
	}
	lock, err := instance.Acquire(lockPath, instance.Info{
		Mode:       mode,
		Executable: current.Installation.Executable,
		Version:    current.Build.Version,
	})
	if err != nil {
		return err
	}
	var updater *Updater
	if current.Program.update != nil {
		updater = newUpdater(current, mode)
	}
	serveErr := current.Program.server.run(ctx, Run{
		Context: current,
		Mode:    mode,
		Ready:   lock.MarkReady,
		Updater: updater,
	})
	if releaseErr := lock.Release(); releaseErr != nil && serveErr == nil {
		return releaseErr
	}
	return serveErr
}
