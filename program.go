// Package lifecycle is a framework for single-binary Go command-line tools
// and servers. A program starts with New(name) and attaches only the
// features it needs: Build, Summary, Text, Configure, Serve, Daemon, Update,
// Root, Command, and Group. The framework builds the command tree, detects
// how the binary was installed, migrates configuration files, and speaks
// the language of the user.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/daemon"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/text"
	"github.com/TheSlopMachine/lifecycle/version"
)

// Build is the build stamp of the binary, set with -ldflags in main.
type Build struct {
	Version string
	Commit  string
	Time    string
}

// Command groups of the help output.
const (
	GroupRun       = "run"
	GroupConfigure = "configure"
	GroupMaintain  = "maintain"
)

// Preparation controls what the framework prepares before a command runs.
type Preparation int

const (
	// PrepareFull detects the installation, resolves and persists
	// configuration migrations, and drops root to the file owner unless the
	// command needs root. This is the default.
	PrepareFull Preparation = iota
	// PrepareLenient detects the installation and resolves configuration
	// without validation or persisted migrations.
	PrepareLenient
	// PrepareInstallation detects the installation and layout without
	// reading configuration files.
	PrepareInstallation
	// PrepareNone skips framework preparation entirely.
	PrepareNone
)

// Feature is a reusable bundle of program configuration.
type Feature func(*Program)

// Run is what a server function receives.
type Run struct {
	*Context
	// Mode is foreground, or daemon when `daemon start` or a service
	// manager launched the server.
	Mode instance.Mode
	// Ready marks the instance ready and records the address it listens
	// on. `daemon start` returns once it is called.
	Ready func(address string) error
	// Updater reports and starts updates of the running server, or nil
	// when the Update feature is not enabled.
	Updater *Updater
}

// StatusRow is one line of `status`.
type StatusRow struct {
	Label string
	Value string
}

// Action adapts a typed handler to a cobra RunE function.
func Action(handler func(context.Context, *Context, []string) error) func(*cobra.Command, []string) error {
	return func(command *cobra.Command, arguments []string) error {
		return handler(command.Context(), ContextOf(command), arguments)
	}
}

type commandGroup struct {
	id    string
	title string
}

// Program describes a CLI tool or server to the framework. Construct one
// with New and attach features with its methods.
type Program struct {
	name          string
	summary       string
	build         Build
	catalogs      []text.Catalog
	groups        []commandGroup
	root          *RootCommand
	commands      []*Command
	configuration *Configuration
	server        *Server
	update        *Update
	errors        []error
}

// New creates a program with the given binary name (without extension).
// The name is the root of every derived name: directories, environment
// prefix, service names, package marker, and release assets.
func New(name string) *Program {
	return &Program{name: name}
}

// Name returns the program's binary name.
func (program *Program) Name() string {
	return program.name
}

// HasConfiguration reports whether the Configuration feature is enabled.
func (program *Program) HasConfiguration() bool {
	return program.configuration != nil
}

// Migrations returns a copy of the declared configuration migrations.
func (program *Program) Migrations() []configuration.Migration {
	if program.configuration == nil {
		return nil
	}
	return slices.Clone(program.configuration.migrations)
}

// Build sets the binary build stamp.
func (program *Program) Build(build Build) *Program {
	program.build = build
	return program
}

// Summary sets the root command's one-line help text or translation key.
func (program *Program) Summary(textKey string) *Program {
	program.summary = textKey
	return program
}

// Text registers a translation catalog for the program.
func (program *Program) Text(catalog text.Catalog) *Program {
	if catalog != nil {
		program.catalogs = append(program.catalogs, catalog)
	}
	return program
}

// Group registers a custom help group next to GroupRun, GroupConfigure,
// and GroupMaintain. TitleKey may be a translation key or plain text.
func (program *Program) Group(id, titleKey string) *Program {
	program.groups = append(program.groups, commandGroup{id: id, title: titleKey})
	return program
}

// Use applies reusable feature bundles to the program.
func (program *Program) Use(features ...Feature) *Program {
	for _, feature := range features {
		if feature == nil {
			program.errors = append(program.errors, errors.New("program feature must not be nil"))
			continue
		}
		feature(program)
	}
	return program
}

// Root configures the root cobra command after language selection.
func (program *Program) Root(configure func(*cobra.Command)) *RootCommand {
	if program.root != nil {
		program.errors = append(program.errors, errors.New("Root configured more than once"))
		return program.root
	}
	root := &RootCommand{configure: configure}
	program.root = root
	return root
}

// Command adds a subcommand to the program. New runs after the language is
// chosen, so its help text can be translated.
func (program *Program) Command(newCommand func() *cobra.Command) *Command {
	command := &Command{newCommand: newCommand}
	program.commands = append(program.commands, command)
	return command
}

// Configure enables the configuration feature: typed dotenv settings,
// interactive `config` menu, `config init|get|set|unset|list|migrate`,
// user/system scope detection, and configuration-owner privilege dropping.
func (program *Program) Configure(schema *configuration.Schema) *Configuration {
	if program.configuration != nil {
		program.errors = append(program.errors, errors.New("Configure enabled more than once"))
		return program.configuration
	}
	feature := &Configuration{schema: schema}
	program.configuration = feature
	return feature
}

// Serve enables the server feature: `serve`, `status`, graceful shutdown
// signals, Windows child containment, and instance locking.
func (program *Program) Serve(run func(context.Context, Run) error) *Server {
	if program.server != nil {
		program.errors = append(program.errors, errors.New("Serve enabled more than once"))
		return program.server
	}
	feature := &Server{run: run}
	program.server = feature
	return feature
}

// Update enables self-updating from GitHub releases and package manager
// upgrades via `update`.
func (program *Program) Update(repository string) *Update {
	if program.update != nil {
		program.errors = append(program.errors, errors.New("Update enabled more than once"))
		return program.update
	}
	feature := &Update{repository: repository}
	program.update = feature
	return feature
}

// RootCommand configures the root command.
type RootCommand struct {
	configure   func(*cobra.Command)
	preparation Preparation
}

// Preparation sets what the framework prepares before the root command runs.
func (root *RootCommand) Preparation(mode Preparation) *RootCommand {
	root.preparation = mode
	return root
}

// Command configures a program subcommand.
type Command struct {
	newCommand  func() *cobra.Command
	group       string
	preparation Preparation
}

// Group assigns the command to a help group. Empty places it under
// Cobra's additional commands.
func (command *Command) Group(id string) *Command {
	command.group = id
	return command
}

// Preparation sets what the framework prepares before this command runs.
func (command *Command) Preparation(mode Preparation) *Command {
	command.preparation = mode
	return command
}

// Configuration configures the settings and migration feature.
type Configuration struct {
	schema     *configuration.Schema
	migrations []configuration.Migration
}

// Migrations registers configuration file migrations in version order.
func (feature *Configuration) Migrations(migrations ...configuration.Migration) *Configuration {
	feature.migrations = append(feature.migrations, migrations...)
	return feature
}

// Server configures the foreground server feature and optionally enables
// daemon management.
type Server struct {
	run           func(context.Context, Run) error
	daemon        bool
	daemonOptions daemon.Options
	hasOptions    bool
	lockPath      func(*Context) (string, error)
	status        func(context.Context, *Context, instance.Info) []StatusRow
}

// Daemon enables background execution (`daemon start|stop|restart|status|enable|disable`),
// service supervisors (systemd, OpenRC, rc.d, NixOS), and `update-agent`
// when Update is also enabled.
func (feature *Server) Daemon() *Server {
	feature.daemon = true
	return feature
}

// DaemonOptions sets custom timeouts for daemon start and stop and enables
// daemon mode.
func (feature *Server) DaemonOptions(options daemon.Options) *Server {
	feature.daemon = true
	feature.daemonOptions = options
	feature.hasOptions = true
	return feature
}

// Lock overrides the instance lock file path. Default: `<state>/<name>.lock`.
func (feature *Server) Lock(hook func(*Context) (string, error)) *Server {
	feature.lockPath = hook
	return feature
}

// Status adds custom rows to `status` while the server runs.
func (feature *Server) Status(hook func(context.Context, *Context, instance.Info) []StatusRow) *Server {
	feature.status = hook
	return feature
}

func (feature *Server) daemonOptionsOrDefault() daemon.Options {
	if feature.hasOptions {
		return feature.daemonOptions
	}
	return daemon.DefaultOptions()
}

// Update configures self-update behavior.
type Update struct {
	repository  string
	homebrewTap string
	before      func(context.Context, *Context) ([]string, error)
}

// HomebrewTap sets the Homebrew tap (`owner/name`) for `brew upgrade`.
func (feature *Update) HomebrewTap(tap string) *Update {
	feature.homebrewTap = tap
	return feature
}

// Before runs after a server stops and before the binary or package
// changes. Returned lines are printed after a successful update.
func (feature *Update) Before(hook func(context.Context, *Context) ([]string, error)) *Update {
	feature.before = hook
	return feature
}

// Validate rejects a program the framework cannot run.
func (program *Program) Validate() error {
	if program == nil {
		return errors.New("program must not be nil")
	}
	if len(program.errors) > 0 {
		return errors.Join(program.errors...)
	}
	if program.name == "" || strings.ContainsAny(program.name, `/\ .`) {
		return fmt.Errorf("program name %q must be a plain binary name", program.name)
	}
	for _, catalog := range program.catalogs {
		if err := text.Verify(catalog); err != nil {
			return err
		}
	}
	validGroups := map[string]bool{
		GroupRun:       true,
		GroupConfigure: true,
		GroupMaintain:  true,
	}
	for _, group := range program.groups {
		if group.id == "" {
			return errors.New("program group id must not be empty")
		}
		if validGroups[group.id] {
			return fmt.Errorf("program group %q is already defined", group.id)
		}
		validGroups[group.id] = true
	}
	if program.configuration != nil {
		if program.configuration.schema == nil {
			return errors.New("program configuration has no schema: use configuration.NewSchema()")
		}
		if err := program.configuration.schema.Validate(); err != nil {
			return err
		}
		if err := configuration.ValidateMigrations(program.configuration.migrations); err != nil {
			return err
		}
	}
	if program.server != nil {
		if program.server.run == nil {
			return errors.New("program server has no run function")
		}
		if program.server.hasOptions {
			options := program.server.daemonOptions
			if options.ReadyTimeout < 0 || options.NoticeDelay < 0 || options.StopTimeout < 0 {
				return errors.New("daemon options timeouts must not be negative")
			}
		}
	}
	if program.update != nil {
		repository := program.update.repository
		if owner, name, found := strings.Cut(repository, "/"); !found || owner == "" || name == "" || strings.Contains(name, "/") {
			return fmt.Errorf("program repository %q must be owner/name", repository)
		}
	}
	if program.root != nil {
		if program.root.configure == nil {
			return errors.New("program Root has no configure function")
		}
		if err := validatePreparation(program.root.preparation); err != nil {
			return err
		}
	}
	for _, command := range program.commands {
		if command.newCommand == nil {
			return errors.New("a program command has no constructor function")
		}
		if command.group != "" && !validGroups[command.group] {
			return fmt.Errorf("program command group %q is not registered", command.group)
		}
		if err := validatePreparation(command.preparation); err != nil {
			return err
		}
	}
	return nil
}

func validatePreparation(mode Preparation) error {
	switch mode {
	case PrepareFull, PrepareLenient, PrepareInstallation, PrepareNone:
		return nil
	default:
		return fmt.Errorf("unknown preparation mode %d", mode)
	}
}

func (program *Program) prefix() string {
	return configuration.Prefix(program.name)
}

func (program *Program) hasDaemon() bool {
	return program.server != nil && program.server.daemon
}

func (program *Program) homebrewTap() string {
	if program.update != nil {
		return program.update.homebrewTap
	}
	return ""
}

func (program *Program) resolvedBuild() Build {
	resolved := program.build
	if strings.TrimSpace(resolved.Version) == "" {
		resolved.Version = "dev"
	} else if parsed, err := version.Parse(resolved.Version); err == nil {
		resolved.Version = parsed.String()
	}
	if strings.TrimSpace(resolved.Commit) == "" {
		resolved.Commit = "unknown"
	}
	if strings.TrimSpace(resolved.Time) == "" {
		resolved.Time = "unknown"
	}
	return resolved
}
