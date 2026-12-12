package lifecycle

import (
	"errors"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/installation"
	"github.com/TheSlopMachine/lifecycle/supervisor"
	"github.com/TheSlopMachine/lifecycle/text"
)

func newStatusCommand(_ *Program) *cobra.Command {
	return &cobra.Command{
		Use:     "status",
		Short:   text.T("lifecycle.status.short"),
		Long:    text.T("lifecycle.status.long"),
		GroupID: GroupMaintain,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return runStatus(command, ContextOf(command), true)
		},
	}
}

// runStatus prints the installation, the service and the lock holder. Full
// status adds the rows of the program hook. A stopped server exits with 3.
func runStatus(command *cobra.Command, current *Context, full bool) error {
	info, held, err := current.Instance()
	if err != nil {
		return err
	}
	service, supervised, err := serviceStatus(current)
	if err != nil {
		return err
	}
	writer := tabwriter.NewWriter(current.Output, 0, 0, 2, ' ', 0)
	row := func(labelKey, value string) {
		fmt.Fprintf(writer, "%s\t%s\n", text.T(labelKey), value)
	}
	row("lifecycle.status.label.installed", installationLabel(current.Installation))
	if service != "" {
		row("lifecycle.status.label.service", service)
	}
	if supervised && current.Program.update != nil {
		agentRuns, err := updateAgentRuns(current)
		if err != nil {
			return err
		}
		agent := text.T("lifecycle.status.value.stopped")
		if agentRuns {
			agent = text.T("lifecycle.status.value.running")
		}
		row("lifecycle.status.label.updater", agent)
	}
	if !held {
		row("lifecycle.status.label.status", text.T("lifecycle.status.value.stopped"))
		if err := writer.Flush(); err != nil {
			return err
		}
		return &ExitError{Code: notRunningExitCode}
	}
	state := text.T("lifecycle.status.value.running")
	if !info.Ready {
		state = text.T("lifecycle.status.value.starting")
	}
	row("lifecycle.status.label.status", state)
	row("lifecycle.status.label.mode", string(info.Mode))
	row("lifecycle.status.label.pid", fmt.Sprint(info.PID))
	if !info.Started.IsZero() {
		row("lifecycle.status.label.uptime", FormatDuration(time.Since(info.Started)))
	}
	if info.Address != "" {
		row("lifecycle.status.label.listen", info.Address)
	}
	if info.Version != "" {
		row("lifecycle.status.label.version", info.Version)
	}
	if full && current.Program.server.status != nil {
		for _, extra := range current.Program.server.status(command.Context(), current, info) {
			fmt.Fprintf(writer, "%s\t%s\n", extra.Label, extra.Value)
		}
	}
	return writer.Flush()
}

// installationLabel renders how the binary arrived.
func installationLabel(found installation.Installation) string {
	label := text.T("lifecycle.installation." + string(found.Kind))
	if found.Manager != nil {
		return label + " (" + found.Manager.Name + ")"
	}
	return label
}

// serviceStatus returns the status line of the package service, or empty
// when the instance has no service. Supervised reports a running service
// manager, which also runs the update agent.
func serviceStatus(current *Context) (line string, supervised bool, err error) {
	service, err := current.Supervisor()
	var notRunning *supervisor.ManagerNotRunningError
	switch {
	case errors.As(err, &notRunning):
		return text.T("lifecycle.status.value.manager_down", notRunning.Kind), false, nil
	case err != nil:
		return "", false, err
	case service == nil:
		return "", false, nil
	}
	enabled, err := service.Enabled()
	if err != nil {
		return "", false, err
	}
	if enabled {
		return text.T("lifecycle.status.value.service_enabled", service.Kind()), true, nil
	}
	return text.T("lifecycle.status.value.service_disabled", service.Kind()), true, nil
}

// FormatDuration renders an uptime in the two largest units: 3d4h, 2h13m,
// 5m10s, 45s.
func FormatDuration(duration time.Duration) string {
	if duration < 0 {
		duration = 0
	}
	duration = duration.Round(time.Second)
	days := int(duration / (24 * time.Hour))
	hours := int(duration/time.Hour) % 24
	minutes := int(duration/time.Minute) % 60
	seconds := int(duration/time.Second) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd%dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh%dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm%ds", minutes, seconds)
	}
	return fmt.Sprintf("%ds", seconds)
}
