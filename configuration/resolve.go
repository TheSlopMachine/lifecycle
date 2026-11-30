package configuration

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/text"
)

// Variable names the framework reads, after the program prefix.
const (
	FileVariable    = "CONFIGURATION_FILE"
	ProfileVariable = "PROFILE"
)

// Request describes one resolution.
type Request struct {
	Name       string
	Schema     *Schema
	Migrations []Migration
	// DefaultProfile applies when <PREFIX>PROFILE is unset.
	DefaultProfile directories.Profile
	// Persist writes a migrated file back when the process may write it.
	Persist bool
	// Lenient keeps invalid values instead of failing, so the config
	// commands can show and fix them. Programs never read lenient values.
	Lenient bool
	// Warnings receives migration notices and legacy variable warnings.
	Warnings io.Writer
	// Root and OperatingSystem select the system directories. Empty means
	// the real ones.
	Root            string
	OperatingSystem string
}

// Resolved is the configuration of one instance.
type Resolved struct {
	// Path is the configuration file, existing or not.
	Path   string
	Exists bool
	Layout directories.Layout
	// Document is the file content after the migrations, in memory.
	Document *Document
	// Report lists the migrations applied to Document.
	Report Report
	// Persisted reports that the migrated Document was written back.
	Persisted bool
	Values    Values

	prefix  string
	schema  *Schema
	latest  int
	lenient bool
}

// Scope returns the scope of the instance.
func (resolved *Resolved) Scope() directories.Scope { return resolved.Layout.Scope }

// Profile returns the profile of the instance.
func (resolved *Resolved) Profile() directories.Profile { return resolved.Layout.Profile }

// Prefix returns the program prefix.
func (resolved *Resolved) Prefix() string { return resolved.prefix }

// Schema returns the schema the values follow.
func (resolved *Resolved) Schema() *Schema { return resolved.schema }

// Editable returns a copy of the document to change and write back: the
// migrated file, or the template when no file exists.
func (resolved *Resolved) Editable() (*Document, error) {
	if resolved.Exists {
		return resolved.Document.Clone(), nil
	}
	return Template(resolved.Layout, resolved.schema, resolved.latest)
}

// Evaluate resolves the values that document would give, with every check.
// The config commands call it before they write a change.
func (resolved *Resolved) Evaluate(document *Document) (Values, error) {
	return resolveValues(resolved.schema, document, resolved.Layout, resolved.prefix, false)
}

// Save writes document as the configuration file. When the file still
// holds an unmigrated version, its old content stays as a backup first.
func (resolved *Resolved) Save(document *Document) error {
	if resolved.Exists && resolved.Report.Changed() && !resolved.Persisted {
		if err := persist(resolved.Path, resolved.Report.From, document, resolved.Layout); err != nil {
			return err
		}
	} else if err := WriteDocument(resolved.Path, document, resolved.Layout); err != nil {
		return err
	}
	resolved.Document = document
	resolved.Exists = true
	resolved.Persisted = resolved.Report.Changed()
	return nil
}

// Latest returns the configuration version of this build.
func (resolved *Resolved) Latest() int { return resolved.latest }

// Refresh resolves the values again from the current document, as leniently
// as the first resolution.
func (resolved *Resolved) Refresh() error {
	values, err := resolveValues(resolved.schema, resolved.Document, resolved.Layout, resolved.prefix, resolved.lenient)
	if err != nil {
		return err
	}
	resolved.Values = values
	return nil
}

// Resolve finds the configuration file, migrates it, and resolves every
// value: process environment, then the file, then the default.
func Resolve(request Request) (*Resolved, error) {
	prefix := Prefix(request.Name)
	profile := request.DefaultProfile
	if profile == "" {
		profile = directories.ProfileProduction
	}
	if raw := strings.TrimSpace(os.Getenv(prefix + ProfileVariable)); raw != "" {
		parsed, err := directories.ParseProfile(raw)
		if err != nil {
			return nil, fmt.Errorf("%s%s: %w", prefix, ProfileVariable, err)
		}
		profile = parsed
	}
	layout := directories.Layout{
		Name:            request.Name,
		Scope:           directories.ScopeUser,
		Profile:         profile,
		Root:            request.Root,
		OperatingSystem: request.OperatingSystem,
	}
	path, scope, err := locate(layout, prefix)
	if err != nil {
		return nil, err
	}
	layout.Scope = scope
	document, exists, err := ReadDocument(path, prefix)
	if err != nil {
		return nil, err
	}
	resolved := &Resolved{
		Path:     path,
		Exists:   exists,
		Layout:   layout,
		Document: document,
		prefix:   prefix,
		schema:   request.Schema,
		latest:   Latest(request.Migrations),
		lenient:  request.Lenient,
	}
	if exists {
		if err := resolved.migrate(request); err != nil {
			return nil, err
		}
	}
	values, err := resolveValues(request.Schema, document, layout, prefix, request.Lenient)
	if err != nil {
		return nil, err
	}
	resolved.Values = values
	warnLegacyVariables(request, prefix)
	return resolved, nil
}

// locate picks the configuration file. <PREFIX>CONFIGURATION_FILE wins.
// Without it the user's own file wins over the system file of a package.
// The system file belongs to the package service, so it applies only to
// users who may read it: root, the service user and its group.
func locate(layout directories.Layout, prefix string) (string, directories.Scope, error) {
	systemPath, systemErr := layout.With(directories.ScopeSystem).ConfigurationFile()
	if systemErr != nil && !errors.Is(systemErr, directories.ErrNoSystemDirectories) {
		return "", "", systemErr
	}
	if raw := strings.TrimSpace(os.Getenv(prefix + FileVariable)); raw != "" {
		path, err := directories.ExpandPath(raw)
		if err != nil {
			return "", "", fmt.Errorf("%s%s: %w", prefix, FileVariable, err)
		}
		if systemErr == nil && path == systemPath {
			return path, directories.ScopeSystem, nil
		}
		return path, directories.ScopeUser, nil
	}
	userPath, err := layout.ConfigurationFile()
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(userPath); err == nil {
		return userPath, directories.ScopeUser, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("inspect configuration file %s: %w", userPath, err)
	}
	if systemErr != nil {
		return userPath, directories.ScopeUser, nil
	}
	file, err := os.Open(systemPath)
	switch {
	case err == nil:
		if closeErr := file.Close(); closeErr != nil {
			return "", "", fmt.Errorf("close configuration file %s: %w", systemPath, closeErr)
		}
		return systemPath, directories.ScopeSystem, nil
	case errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission):
		return userPath, directories.ScopeUser, nil
	}
	return "", "", fmt.Errorf("open configuration file %s: %w", systemPath, err)
}

// migrate applies pending migrations in memory and writes the file back
// when the request persists and the process may write it.
func (resolved *Resolved) migrate(request Request) error {
	original := resolved.Document.Clone()
	report, err := Migrate(resolved.Document, request.Migrations)
	var newer *NewerVersionError
	if errors.As(err, &newer) {
		newer.Path = resolved.Path
		return newer
	}
	if err != nil {
		return fmt.Errorf("migrate %s: %w", resolved.Path, err)
	}
	resolved.Report = report
	if !report.Changed() || !request.Persist {
		return nil
	}
	if err := persist(resolved.Path, report.From, resolved.Document, resolved.Layout); err != nil {
		if !writeDenied(err) {
			return err
		}
		// A file that only lacks the version line, as a NixOS module writes
		// it, needs no update: its values are current.
		if !original.sameAssignments(resolved.Document) {
			warn(request.Warnings, text.T("lifecycle.configuration.read_only", resolved.Path, report.From, report.To, request.Name))
		}
		return nil
	}
	resolved.Persisted = true
	warn(request.Warnings, text.T("lifecycle.configuration.migrated", resolved.Path, report.From, report.To))
	return nil
}

// persist keeps the old content as <path>.v<from>.bak, then writes the
// migrated document.
func persist(path string, from int, document *Document, layout directories.Layout) error {
	original, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read configuration file %s: %w", path, err)
	}
	backup := path + ".v" + strconv.Itoa(from) + ".bak"
	if err := writeFileAtomically(backup, original); err != nil {
		return err
	}
	return WriteDocument(path, document, layout)
}

// writeDenied reports a write that failed for lack of rights or on a
// read-only file system: the file stays as it is and the values still
// resolve from memory.
func writeDenied(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS)
}

func resolveValues(schema *Schema, document *Document, layout directories.Layout, prefix string, lenient bool) (Values, error) {
	settings := make([]Setting, 0, len(schema.definitions))
	for _, definition := range schema.definitions {
		name := prefix + definition.Name()
		setting := Setting{Definition: definition, Name: name}
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			setting.Value, setting.Source = value, SourceEnvironment
		} else if value, found := document.Lookup(name); found && strings.TrimSpace(value) != "" {
			setting.Value, setting.Source = strings.TrimSpace(value), SourceFile
		} else {
			defaultValue, err := definition.Default(layout)
			if err != nil {
				return Values{}, fmt.Errorf("default of %s: %w", name, err)
			}
			setting.Value, setting.Source = defaultValue, SourceDefault
		}
		settings = append(settings, setting)
		if lenient {
			continue
		}
		if setting.Value != "" {
			if _, err := definition.Normalize(setting.Value); err != nil {
				return Values{}, fmt.Errorf("%s: %w", text.T("lifecycle.configuration.invalid_value", name, setting.Source), err)
			}
		} else if !definition.Optional() {
			return Values{}, errors.New(text.T("lifecycle.configuration.required", name))
		}
	}
	values := newValues(settings)
	if lenient {
		return values, nil
	}
	for _, check := range schema.checks {
		if err := check(values); err != nil {
			return Values{}, err
		}
	}
	return values, nil
}

// warnLegacyVariables names every process variable that a migration
// renamed while the new name stays unset. It does not fail: plain names
// like PORT are often set by other tools.
func warnLegacyVariables(request Request, prefix string) {
	legacy := legacyNames(request.Migrations, prefix, request.Schema)
	names := make([]string, 0, len(legacy))
	for name := range legacy {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, old := range names {
		current := legacy[old]
		if _, isKey := request.Schema.Lookup(current, prefix); !isKey || !strings.HasPrefix(current, prefix) {
			continue
		}
		if strings.TrimSpace(os.Getenv(old)) != "" && strings.TrimSpace(os.Getenv(current)) == "" {
			warn(request.Warnings, text.T("lifecycle.configuration.legacy_variable", old, current))
		}
	}
}

func warn(writer io.Writer, message string) {
	if writer != nil {
		fmt.Fprintln(writer, message)
	}
}

// Template returns a new configuration file: a header, the current version
// and every file key as a comment with its default.
func Template(layout directories.Layout, schema *Schema, latest int) (*Document, error) {
	prefix := Prefix(layout.Name)
	document := ParseDocument([]byte("# "+layout.Name+" configuration\n"), prefix)
	document.setVersion(latest)
	for _, definition := range schema.definitions {
		if definition.Storage() != StorageFile {
			continue
		}
		defaultValue, err := definition.Default(layout)
		if err != nil {
			return nil, fmt.Errorf("default of %s%s: %w", prefix, definition.Name(), err)
		}
		document.lines = append(document.lines, "# "+prefix+definition.Name()+"="+defaultValue)
	}
	return document, nil
}
