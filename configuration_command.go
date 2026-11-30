package lifecycle

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/text"
)

// secretMask replaces a secret value in `config list`.
const secretMask = "********"

func newConfigurationCommand(program *Program) *cobra.Command {
	command := &cobra.Command{
		Use:     "config",
		Short:   text.T("lifecycle.config.short"),
		Long:    text.T("lifecycle.config.long", program.prefix()+configuration.FileVariable),
		GroupID: GroupConfigure,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return configurationMenu(ContextOf(command))
		},
	}
	annotate(command, annotationContext, contextLenient)
	var force, check bool
	initialize := &cobra.Command{
		Use:   "init",
		Short: text.T("lifecycle.config.init.short"),
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return configurationInitialize(ContextOf(command), force)
		},
	}
	initialize.Flags().BoolVar(&force, "force", false, text.T("lifecycle.config.init.force"))
	migrate := &cobra.Command{
		Use:   "migrate",
		Short: text.T("lifecycle.config.migrate.short"),
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return configurationMigrate(ContextOf(command), check)
		},
	}
	migrate.Flags().BoolVar(&check, "check", false, text.T("lifecycle.config.migrate.check"))
	complete := func(_ *cobra.Command, arguments []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(arguments) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var names []string
		for _, definition := range program.Settings.Definitions() {
			names = append(names, program.prefix()+definition.Name())
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
	command.AddCommand(
		initialize,
		&cobra.Command{
			Use:               "get KEY",
			Short:             text.T("lifecycle.config.get.short"),
			Args:              cobra.ExactArgs(1),
			ValidArgsFunction: complete,
			RunE: func(command *cobra.Command, arguments []string) error {
				return configurationGet(ContextOf(command), arguments[0])
			},
		},
		&cobra.Command{
			Use:               "set KEY VALUE",
			Short:             text.T("lifecycle.config.set.short"),
			Args:              cobra.ExactArgs(2),
			ValidArgsFunction: complete,
			RunE: func(command *cobra.Command, arguments []string) error {
				return configurationSet(ContextOf(command), arguments[0], arguments[1])
			},
		},
		&cobra.Command{
			Use:               "unset KEY",
			Short:             text.T("lifecycle.config.unset.short"),
			Args:              cobra.ExactArgs(1),
			ValidArgsFunction: complete,
			RunE: func(command *cobra.Command, arguments []string) error {
				return configurationUnset(ContextOf(command), arguments[0])
			},
		},
		&cobra.Command{
			Use:   "list",
			Short: text.T("lifecycle.config.list.short"),
			Args:  cobra.NoArgs,
			RunE: func(command *cobra.Command, _ []string) error {
				return configurationList(ContextOf(command))
			},
		},
		migrate,
	)
	return command
}

func lookupKey(current *Context, name string) (configuration.Definition, error) {
	definition, found := current.Program.Settings.Lookup(name, current.Program.prefix())
	if !found {
		return nil, errors.New(text.T("lifecycle.config.unknown_key", name, current.Program.Name))
	}
	return definition, nil
}

func setting(current *Context, definition configuration.Definition) configuration.Setting {
	found, _ := current.Values().Lookup(definition.Name())
	return found
}

func configurationInitialize(current *Context, force bool) error {
	resolved := current.Configuration
	if resolved.Exists && !force {
		return errors.New(text.T("lifecycle.config.exists", resolved.Path))
	}
	document, err := configuration.Template(resolved.Layout, current.Program.Settings, resolved.Latest())
	if err != nil {
		return err
	}
	if err := configuration.WriteDocument(resolved.Path, document, resolved.Layout); err != nil {
		return text.Wrap(err, "lifecycle.config.write_default")
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.config.wrote", resolved.Path))
	return nil
}

func configurationGet(current *Context, name string) error {
	definition, err := lookupKey(current, name)
	if err != nil {
		return err
	}
	if definition.Secret() && !isTerminal(current.Output) {
		return errors.New(text.T("lifecycle.config.secret", current.Program.prefix()+definition.Name()))
	}
	fmt.Fprintln(current.Output, setting(current, definition).Value)
	return nil
}

func configurationList(current *Context) error {
	fmt.Fprintln(current.Errors, text.T("lifecycle.config.file", current.Configuration.Path))
	writer := tabwriter.NewWriter(current.Output, 0, 0, 2, ' ', 0)
	for _, found := range current.Values().Settings() {
		value := found.Value
		if found.Definition.Secret() && value != "" {
			value = secretMask
		}
		description := ""
		if key := found.Definition.Description(); key != "" {
			description = text.T(key)
		}
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\n", found.Name, value, text.T("lifecycle.config.source."+string(found.Source)), description)
	}
	return writer.Flush()
}

func configurationSet(current *Context, name, raw string) error {
	definition, err := lookupKey(current, name)
	if err != nil {
		return err
	}
	fullName := current.Program.prefix() + definition.Name()
	if definition.Storage() != configuration.StorageFile {
		return errors.New(text.T("lifecycle.config.environment_only", fullName))
	}
	normalized, err := definition.Normalize(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", fullName, err)
	}
	document, err := current.Configuration.Editable()
	if err != nil {
		return err
	}
	if err := document.Set(fullName, normalized); err != nil {
		return err
	}
	if _, err := current.Configuration.Evaluate(document); err != nil {
		return err
	}
	if err := current.Configuration.Save(document); err != nil {
		return err
	}
	fmt.Fprintf(current.Output, "%s=%s\n", fullName, normalized)
	return reportEffects(current, definition)
}

func configurationUnset(current *Context, name string) error {
	definition, err := lookupKey(current, name)
	if err != nil {
		return err
	}
	fullName := current.Program.prefix() + definition.Name()
	document, err := current.Configuration.Editable()
	if err != nil {
		return err
	}
	if !document.Unset(fullName) {
		fmt.Fprintln(current.Output, text.T("lifecycle.config.not_set", fullName, current.Configuration.Path))
		return nil
	}
	if _, err := current.Configuration.Evaluate(document); err != nil {
		return err
	}
	if err := current.Configuration.Save(document); err != nil {
		return err
	}
	defaultValue, err := definition.Default(current.Layout())
	if err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.config.reset", fullName, defaultValue))
	return reportEffects(current, definition)
}

// reportEffects warns about an environment value that wins over the file
// and about a running server that keeps the old value until restart.
func reportEffects(current *Context, definition configuration.Definition) error {
	if setting(current, definition).Source == configuration.SourceEnvironment {
		fmt.Fprintln(current.Errors, text.T("lifecycle.config.environment_wins", current.Program.prefix()+definition.Name()))
	}
	if _, held, err := current.Instance(); err != nil {
		return err
	} else if held {
		fmt.Fprintln(current.Errors, text.T("lifecycle.config.restart"))
	}
	return nil
}

func configurationMigrate(current *Context, check bool) error {
	resolved := current.Configuration
	report := resolved.Report
	if !resolved.Exists || !report.Changed() {
		fmt.Fprintln(current.Output, text.T("lifecycle.config.migrate.current", resolved.Path, resolved.Latest()))
		return nil
	}
	if check {
		for _, migration := range report.Applied {
			fmt.Fprintln(current.Output, text.T("lifecycle.config.migrate.pending", migration.Version, migration.Summary))
		}
		return nil
	}
	if err := resolved.Save(resolved.Document); err != nil {
		return err
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.configuration.migrated", resolved.Path, report.From, report.To))
	return nil
}

// configurationMenu lists the keys and edits one at a time: pick a number,
// type a value. An empty line leaves the menu.
func configurationMenu(current *Context) error {
	if !isTerminal(current.Input) {
		return errors.New(text.T("lifecycle.config.need_terminal"))
	}
	reader := bufio.NewReader(current.Input)
	for {
		settings := current.Values().Settings()
		fmt.Fprintf(current.Output, "\n%s\n\n", current.Configuration.Path)
		writer := tabwriter.NewWriter(current.Output, 0, 0, 2, ' ', 0)
		for index, found := range settings {
			value := found.Value
			if found.Definition.Secret() && value != "" {
				value = secretMask
			}
			fmt.Fprintf(writer, "%d\t%s\t%s\t%s\n", index+1, found.Name, value, text.T("lifecycle.config.source."+string(found.Source)))
		}
		if err := writer.Flush(); err != nil {
			return err
		}
		fmt.Fprintln(current.Output)
		choice, err := promptLine(current, reader, text.T("lifecycle.config.prompt.number"))
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if choice == "" {
			return nil
		}
		number, err := strconv.Atoi(choice)
		if err != nil || number < 1 || number > len(settings) {
			fmt.Fprintln(current.Output, text.T("lifecycle.config.no_item"))
			continue
		}
		chosen := settings[number-1]
		value, err := promptLine(current, reader, text.T("lifecycle.config.prompt.value", chosen.Name, chosen.Value))
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch value {
		case "":
			continue
		case "-":
			err = configurationUnset(current, chosen.Definition.Name())
		default:
			err = configurationSet(current, chosen.Definition.Name(), value)
		}
		if err != nil {
			fmt.Fprintln(current.Output, text.T("lifecycle.config.error", err))
			continue
		}
		if err := current.Configuration.Refresh(); err != nil {
			return err
		}
	}
}

// promptLine prints a prompt and reads one trimmed line.
func promptLine(current *Context, reader *bufio.Reader, prompt string) (string, error) {
	fmt.Fprint(current.Output, prompt)
	line, err := reader.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			return "", io.EOF
		}
		return "", text.Wrap(err, "lifecycle.prompt.read_input")
	}
	return strings.TrimSpace(line), nil
}

// isTerminal reports whether stream is a terminal.
func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}
