package lifecycle

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/text"
)

func newVersionCommand(program *Program) *cobra.Command {
	command := &cobra.Command{
		Use:     "version",
		Short:   text.T("lifecycle.version.short"),
		GroupID: GroupMaintain,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			current := ContextOf(command)
			output := current.Output
			// The first line is a contract: update reads the version of a new
			// binary from it.
			fmt.Fprintln(output, packaging.VersionLinePrefix(program.Name)+program.Build.Version)
			fmt.Fprintf(output, "  %s %s\n", text.T("lifecycle.version.commit"), program.Build.Commit)
			fmt.Fprintf(output, "  %s %s\n", text.T("lifecycle.version.built"), program.Build.Time)
			fmt.Fprintf(output, "  %s %s\n", text.T("lifecycle.version.installed"), installationLabel(current.Installation))
			return nil
		},
	}
	return annotate(command, annotationContext, contextInstallation)
}
