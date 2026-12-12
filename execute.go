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
func (program *Program) Execute() {
	os.Exit(program.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// Main runs the program with arguments and returns the exit code.
func (program *Program) Main(arguments []string, input io.Reader, output, errorOutput io.Writer) int {
	if err := program.Validate(); err != nil {
		name := "lifecycle"
		if program != nil && program.name != "" {
			name = program.name
		}
		fmt.Fprintf(errorOutput, "%s: %v\n", name, err)
		return 1
	}
	if len(program.catalogs) > 0 {
		text.Register(program.catalogs...)
	}
	text.Use(text.Detect(program.prefix()+LanguageVariable, os.Getenv, text.SystemLocale()))
	root, err := newRoot(program, input, output, errorOutput)
	if err != nil {
		fmt.Fprintf(errorOutput, "%s: %v\n", program.name, err)
		return 1
	}
	root.SetArgs(arguments)
	err = root.ExecuteContext(context.Background())
	if err == nil {
		return 0
	}
	var exit *ExitError
	if errors.As(err, &exit) {
		if exit.Message != "" {
			fmt.Fprintf(errorOutput, "%s: %s\n", program.name, exit.Message)
		}
		return exit.Code
	}
	fmt.Fprintf(errorOutput, "%s: %v\n", program.name, err)
	return 1
}

// Annotations tell the root hook what a command needs.
const (
	annotationContext = "lifecycle.context"
	annotationRoot    = "lifecycle.root"

	// rootService keeps root when a supervisor runs the instance.
	rootService = "service"
	// rootPackageManager keeps root when the package manager or a package
	// service needs it.
	rootPackageManager = "package-manager"
	// rootAgent requires root: the update agent.
	rootAgent = "agent"
)

func newRoot(program *Program, input io.Reader, output, errorOutput io.Writer) (*cobra.Command, error) {
	root := &cobra.Command{
		Use:           program.name,
		Short:         text.T(program.summary),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetIn(input)
	root.SetOut(output)
	root.SetErr(errorOutput)
	root.AddGroup(
		&cobra.Group{ID: GroupRun, Title: text.T("lifecycle.group.run")},
		&cobra.Group{ID: GroupConfigure, Title: text.T("lifecycle.group.configure")},
		&cobra.Group{ID: GroupMaintain, Title: text.T("lifecycle.group.maintain")},
	)
	for _, group := range program.groups {
		root.AddGroup(&cobra.Group{ID: group.id, Title: text.T(group.title)})
	}
	root.SetHelpCommandGroupID(GroupMaintain)
	root.SetCompletionCommandGroupID(GroupMaintain)

	if program.server != nil {
		root.AddCommand(newServeCommand(program))
	}
	if program.hasDaemon() {
		root.AddCommand(newDaemonCommand(program))
	}
	if program.configuration != nil {
		root.AddCommand(newConfigurationCommand(program))
	}
	if program.server != nil {
		root.AddCommand(newStatusCommand(program))
	}
	if program.update != nil {
		root.AddCommand(newUpdateCommand(program))
		if program.hasDaemon() {
			root.AddCommand(newUpdateAgentCommand(program))
		}
	}
	root.AddCommand(newVersionCommand(program))

	for _, extra := range program.commands {
		command := extra.newCommand()
		if extra.group != "" {
			command.GroupID = extra.group
		}
		if extra.preparation != PrepareFull {
			annotatePreparation(command, extra.preparation)
		}
		root.AddCommand(command)
	}

	var customPreRun func(*cobra.Command, []string) error
	if program.root != nil {
		program.root.configure(root)
		firstWord, _, _ := strings.Cut(strings.TrimSpace(root.Use), " ")
		if firstWord != program.name {
			return nil, fmt.Errorf("root command Use %q must start with program name %q", root.Use, program.name)
		}
		root.SilenceUsage = true
		root.SilenceErrors = true
		customPreRun = root.PersistentPreRunE
	}
	root.PersistentPreRunE = func(command *cobra.Command, arguments []string) error {
		if err := prepare(program, command); err != nil {
			return err
		}
		if customPreRun != nil && preparationMode(program, command) != PrepareNone {
			return customPreRun(command, arguments)
		}
		return nil
	}

	localizeBuiltIns(root)
	return root, nil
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

func annotatePreparation(command *cobra.Command, mode Preparation) *cobra.Command {
	return annotate(command, annotationContext, fmt.Sprintf("%d", mode))
}

// preparationMode returns the preparation mode of command. A root command's
// mode applies only when the root command itself runs, never to subcommands.
func preparationMode(program *Program, command *cobra.Command) Preparation {
	root := command.Root()
	if command == root {
		if program.root != nil {
			return program.root.preparation
		}
		return PrepareFull
	}
	for current := command; current != nil && current != root; current = current.Parent() {
		if raw, found := current.Annotations[annotationContext]; found {
			switch raw {
			case "1":
				return PrepareLenient
			case "2":
				return PrepareInstallation
			case "3":
				return PrepareNone
			default:
				return PrepareFull
			}
		}
	}
	return PrepareFull
}

// prepare builds the Context: installation, default layout, then
// configuration file, privilege drop, and migrated values.
func prepare(program *Program, command *cobra.Command) error {
	mode := preparationMode(program, command)
	if mode == PrepareNone {
		return nil
	}
	build := program.resolvedBuild()
	current := &Context{
		Program: program,
		Name:    program.name,
		Build:   build,
		Input:   command.InOrStdin(),
		Output:  command.OutOrStdout(),
		Errors:  command.ErrOrStderr(),
	}
	found, err := installation.Detect(installation.Request{
		Program:      packagemanager.Program{Name: program.name, HomebrewTap: program.homebrewTap()},
		BuildVersion: build.Version,
		Executable:   installedExecutable(command),
	})
	if err != nil {
		return err
	}
	current.Installation = found

	layout, err := defaultLayout(program, found)
	if err != nil {
		return err
	}
	current.layout = layout

	if mode != PrepareInstallation {
		if program.configuration != nil {
			request := configuration.Request{
				Name:       program.name,
				Schema:     program.configuration.schema,
				Migrations: program.configuration.migrations,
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
			request.Lenient = mode == PrepareLenient
			request.Persist = mode != PrepareLenient
			request.Warnings = current.Errors
			resolved, err := configuration.Resolve(request)
			if err != nil {
				return err
			}
			current.Configuration = resolved
			current.layout = resolved.Layout
		} else if annotation(command, annotationRoot) == rootAgent && !privilege.IsRoot() {
			return errors.New(text.T("lifecycle.agent.root"))
		}
	}
	command.SetContext(withContext(command.Context(), current))
	return nil
}

func defaultLayout(program *Program, found installation.Installation) (directories.Layout, error) {
	profile := directories.ProfileProduction
	if found.Kind == installation.KindDevelopment {
		profile = directories.ProfileDevelopment
	}
	if raw := strings.TrimSpace(os.Getenv(program.prefix() + configuration.ProfileVariable)); raw != "" {
		parsed, err := directories.ParseProfile(raw)
		if err != nil {
			return directories.Layout{}, fmt.Errorf("%s%s: %w", program.prefix(), configuration.ProfileVariable, err)
		}
		profile = parsed
	}
	return directories.Layout{
		Name:    program.name,
		Scope:   directories.ScopeUser,
		Profile: profile,
	}, nil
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
		if program.hasDaemon() {
			supervised, err := supervisedSystemInstance(program, probe)
			if err != nil || supervised {
				return err
			}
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
	if !program.hasDaemon() || probe.Scope() != directories.ScopeSystem {
		return false, nil
	}
	found, err := supervisor.Detect(supervisor.Request{Name: program.name})
	var notRunning *supervisor.ManagerNotRunningError
	switch {
	case errors.As(err, &notRunning):
		return false, errors.New(text.T("lifecycle.daemon.manager_down", notRunning.Kind, program.name))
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
			annotatePreparation(command, PrepareNone)
		case "completion":
			command.Short = text.T("lifecycle.completion.short")
			annotatePreparation(command, PrepareNone)
		case cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			annotatePreparation(command, PrepareNone)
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
