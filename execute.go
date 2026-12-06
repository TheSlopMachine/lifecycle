package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/installation"
	"github.com/TheSlopMachine/lifecycle/packagemanager"
	"github.com/TheSlopMachine/lifecycle/privilege"
	"github.com/TheSlopMachine/lifecycle/supervisor"
	"github.com/TheSlopMachine/lifecycle/text"
)

// LanguageVariable names the output language after the program prefix.
const LanguageVariable = "LANGUAGE"

// ExitError ends the process with Code. An empty Message prints nothing:
// the command already reported the result.
type ExitError struct {
	Code    int
	Message string
}

func (err *ExitError) Error() string { return err.Message }

// notRunningExitCode is the exit code of `status` for a stopped server,
// as LSB init scripts use it.
const notRunningExitCode = 3

// Execute runs the program with the process arguments and exits.
func Execute(program Program) {
	os.Exit(Main(program, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// Main runs the program with arguments and returns the exit code.
func Main(program Program, arguments []string, input io.Reader, output, errorOutput io.Writer) int {
	if err := program.Validate(); err != nil {
		fmt.Fprintf(errorOutput, "%s: %v\n", program.Name, err)
		return 1
	}
	if program.Text != nil {
		text.Register(program.Text)
	}
	text.Use(text.Detect(program.prefix()+LanguageVariable, os.Getenv, text.SystemLocale()))
	root := newRoot(&program, input, output, errorOutput)
	root.SetArgs(arguments)
	err := root.ExecuteContext(context.Background())
	if err == nil {
		return 0
	}
	var exit *ExitError
	if errors.As(err, &exit) {
		if exit.Message != "" {
			fmt.Fprintf(errorOutput, "%s: %s\n", program.Name, exit.Message)
		}
		return exit.Code
	}
	fmt.Fprintf(errorOutput, "%s: %v\n", program.Name, err)
	return 1
}

// Annotations tell the root hook what a command needs.
const (
	annotationContext = "lifecycle.context"
	annotationRoot    = "lifecycle.root"

	// contextNone reads nothing: help and completion.
	contextNone = "none"
	// contextInstallation detects the installation only: version.
	contextInstallation = "installation"
	// contextLenient resolves the configuration without validation or
	// persisted migrations: the config commands, which show and fix it.
	contextLenient = "lenient"

	// rootService keeps root when a supervisor runs the instance.
	rootService = "service"
	// rootPackageManager keeps root when the package manager or a package
	// service needs it.
	rootPackageManager = "package-manager"
	// rootAgent requires root: the update agent.
	rootAgent = "agent"
)

func newRoot(program *Program, input io.Reader, output, errorOutput io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           program.Name,
		Short:         text.T(program.Summary),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(command *cobra.Command, _ []string) error {
			return prepare(program, command)
		},
	}
	root.SetIn(input)
	root.SetOut(output)
	root.SetErr(errorOutput)
	root.AddGroup(
		&cobra.Group{ID: GroupRun, Title: text.T("lifecycle.group.run")},
		&cobra.Group{ID: GroupConfigure, Title: text.T("lifecycle.group.configure")},
		&cobra.Group{ID: GroupMaintain, Title: text.T("lifecycle.group.maintain")},
	)
	root.SetHelpCommandGroupID(GroupMaintain)
	root.SetCompletionCommandGroupID(GroupMaintain)
	root.AddCommand(
		newServeCommand(program),
		newDaemonCommand(program),
		newConfigurationCommand(program),
		newStatusCommand(program),
		newUpdateCommand(program),
		newUpdateAgentCommand(program),
		newVersionCommand(program),
	)
	for _, extra := range program.Commands {
		command := extra.New()
		command.GroupID = extra.Group
		root.AddCommand(command)
	}
	localizeBuiltIns(root)
	return root
}

// annotation returns the annotation of command or of its nearest parent.
func annotation(command *cobra.Command, key string) string {
	for current := command; current != nil; current = current.Parent() {
		if value, found := current.Annotations[key]; found {
			return value
		}
	}
	return ""
}

func annotate(command *cobra.Command, key, value string) *cobra.Command {
	if command.Annotations == nil {
		command.Annotations = map[string]string{}
	}
	command.Annotations[key] = value
	return command
}

// prepare builds the Context: installation, then the configuration file,
// then the privilege of the command, then the migrated values.
func prepare(program *Program, command *cobra.Command) error {
	mode := annotation(command, annotationContext)
	if mode == contextNone {
		return nil
	}
	current := &Context{
		Program: program,
		Input:   command.InOrStdin(),
		Output:  command.OutOrStdout(),
		Errors:  command.ErrOrStderr(),
	}
	found, err := installation.Detect(installation.Request{
		Program:      packagemanager.Program{Name: program.Name, HomebrewTap: program.HomebrewTap},
		BuildVersion: program.Build.Version,
		Executable:   installedExecutable(command),
	})
	if err != nil {
		return err
	}
	current.Installation = found
	if mode != contextInstallation {
		request := configuration.Request{
			Name:       program.Name,
			Schema:     program.Settings,
			Migrations: program.Migrations,
		}
		if found.Kind == installation.KindDevelopment {
			request.DefaultProfile = directories.ProfileDevelopment
		}
		located := request
		located.Lenient = true
		probe, err := configuration.Resolve(located)
		if err != nil {
			return err
		}
		if err := dropPrivilege(program, command, current, probe); err != nil {
			return err
		}
		request.Lenient = mode == contextLenient
		request.Persist = mode != contextLenient
		request.Warnings = current.Errors
		resolved, err := configuration.Resolve(request)
		if err != nil {
			return err
		}
		current.Configuration = resolved
	}
	command.SetContext(withContext(command.Context(), current))
	return nil
}

// dropPrivilege makes root act as the owner of the configuration file, so
// the files root creates belong to the service user. A command that needs
// root for a supervisor or a package manager keeps it.
func dropPrivilege(program *Program, command *cobra.Command, current *Context, probe *configuration.Resolved) error {
	switch annotation(command, annotationRoot) {
	case rootService:
		supervised, err := supervisedSystemInstance(program, probe)
		if err != nil || supervised {
			return err
		}
	case rootPackageManager:
		if manager := current.Installation.Manager; manager != nil && manager.Privileged {
			return nil
		}
		// The update stops and starts a package service through its
		// supervisor. A container refuses the update later.
		if current.Installation.Kind == installation.KindContainer {
			break
		}
		supervised, err := supervisedSystemInstance(program, probe)
		if err != nil || supervised {
			return err
		}
	case rootAgent:
		if !privilege.IsRoot() {
			return errors.New(text.T("lifecycle.agent.root"))
		}
		return nil
	}
	return privilege.RunAsOwner(probe.Path)
}

// supervisedSystemInstance reports whether a supervisor runs the instance
// of a system configuration file.
func supervisedSystemInstance(program *Program, probe *configuration.Resolved) (bool, error) {
	if probe.Scope() != directories.ScopeSystem {
		return false, nil
	}
	found, err := supervisor.Detect(supervisor.Request{Name: program.Name})
	var notRunning *supervisor.ManagerNotRunningError
	switch {
	case errors.As(err, &notRunning):
		return false, errors.New(text.T("lifecycle.daemon.manager_down", notRunning.Kind, program.Name))
	case errors.Is(err, supervisor.ErrNoService):
		return false, nil
	case err != nil:
		return false, err
	}
	return found != nil, nil
}

// localizeBuiltIns translates what cobra creates itself: the help and
// completion commands, the -h flag of every command and the usage headers.
// Cobra's own error messages stay English.
func localizeBuiltIns(root *cobra.Command) {
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, command := range root.Commands() {
		switch command.Name() {
		case "help":
			command.Short = text.T("lifecycle.help.short")
			annotate(command, annotationContext, contextNone)
		case "completion":
			command.Short = text.T("lifecycle.completion.short")
			annotate(command, annotationContext, contextNone)
		case cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			annotate(command, annotationContext, contextNone)
		}
	}
	var visit func(command *cobra.Command)
	visit = func(command *cobra.Command) {
		command.InitDefaultHelpFlag()
		if flag := command.Flags().Lookup("help"); flag != nil {
			flag.Usage = text.T("lifecycle.flag.help", command.Name())
		}
		for _, child := range command.Commands() {
			visit(child)
		}
	}
	visit(root)
	root.SetUsageTemplate(strings.NewReplacer(
		`Use "{{.CommandPath}} [command] --help" for more information about a command.`, text.T("lifecycle.usage.more"),
		"Usage:", text.T("lifecycle.usage.usage"),
		"Aliases:", text.T("lifecycle.usage.aliases"),
		"Examples:", text.T("lifecycle.usage.examples"),
		"Available Commands:", text.T("lifecycle.usage.commands"),
		"Additional Commands:", text.T("lifecycle.usage.additional"),
		"Global Flags:", text.T("lifecycle.usage.global_flags"),
		"Flags:", text.T("lifecycle.usage.flags"),
		"Additional help topics:", text.T("lifecycle.usage.topics"),
		"[command]", text.T("lifecycle.usage.subcommand"),
	).Replace(root.UsageTemplate()))
}
