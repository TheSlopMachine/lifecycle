package configuration

import (
	"errors"
	"fmt"
	"strings"
)

// Migration carries a configuration file from Version-1 to Version. A
// released migration is frozen: never edited, never reused, never removed.
type Migration struct {
	Version int
	Summary string
	Steps   []Step
}

// Step changes a document. Steps name keys as the file spells them at the
// version they run on.
type Step interface {
	Apply(document *Document) error
}

// renaming is a step that moves values from one name to another. Resolve
// warns about the old names in the process environment.
type renaming interface {
	renames(prefix string, schema *Schema) [][2]string
}

// NewerVersionError reports a file written by a newer build.
type NewerVersionError struct {
	Path    string
	Version int
	Latest  int
}

func (err *NewerVersionError) Error() string {
	return fmt.Sprintf("configuration file %s is version %d, newer than this build (version %d)", err.Path, err.Version, err.Latest)
}

// ErrNewerVersion matches NewerVersionError.
var ErrNewerVersion = errors.New("configuration file is newer than this build")

func (err *NewerVersionError) Unwrap() error { return ErrNewerVersion }

// ValidateMigrations checks that versions start at 1 and grow by 1, and
// that each migration has a summary and steps.
func ValidateMigrations(migrations []Migration) error {
	for position, migration := range migrations {
		if migration.Version != position+1 {
			return fmt.Errorf("migration %d has version %d: versions start at 1 and grow by 1", position+1, migration.Version)
		}
		if strings.TrimSpace(migration.Summary) == "" {
			return fmt.Errorf("migration %d has no summary", migration.Version)
		}
		if len(migration.Steps) == 0 {
			return fmt.Errorf("migration %d has no steps", migration.Version)
		}
	}
	return nil
}

// Latest returns the version that the last migration produces.
func Latest(migrations []Migration) int {
	return len(migrations)
}

// Report lists the migrations that a run applied.
type Report struct {
	From    int
	To      int
	Applied []Migration
}

// Changed reports whether the run applied a migration.
func (report Report) Changed() bool {
	return report.From != report.To
}

// Migrate applies the pending migrations to document and records the new
// version. A failed step returns its error and leaves document unchanged.
func Migrate(document *Document, migrations []Migration) (Report, error) {
	current, err := document.Version()
	if err != nil {
		return Report{}, err
	}
	latest := Latest(migrations)
	report := Report{From: current, To: current}
	if current > latest {
		return report, &NewerVersionError{Version: current, Latest: latest}
	}
	if current == latest {
		return report, nil
	}
	working := document.Clone()
	for _, migration := range migrations[current:] {
		for _, step := range migration.Steps {
			if err := step.Apply(working); err != nil {
				return Report{From: current, To: current}, fmt.Errorf("migration %d (%s): %w", migration.Version, migration.Summary, err)
			}
		}
		report.Applied = append(report.Applied, migration)
	}
	working.setVersion(latest)
	document.lines = working.lines
	report.To = latest
	return report, nil
}

// Rename moves a value from old to new.
func Rename(old, new string) Step {
	return renameStep{old: old, new: new}
}

type renameStep struct{ old, new string }

func (step renameStep) Apply(document *Document) error {
	return document.Rename(step.old, step.new)
}

func (step renameStep) renames(string, *Schema) [][2]string {
	return [][2]string{{step.old, step.new}}
}

// Remove deletes every assignment of name.
func Remove(name string) Step {
	return customStep(func(document *Document) error {
		document.Unset(name)
		return nil
	})
}

// Rewrite replaces the value of name with what change returns.
func Rewrite(name string, change func(string) (string, error)) Step {
	return customStep(func(document *Document) error {
		value, found := document.Lookup(name)
		if !found {
			return nil
		}
		changed, err := change(value)
		if err != nil {
			return fmt.Errorf("rewrite %s=%q: %w", name, value, err)
		}
		return document.Set(name, changed)
	})
}

// AddPrefix gives every assignment without the program prefix that prefix:
// PORT becomes LLM_ROUTER_PORT.
func AddPrefix() Step {
	return addPrefixStep{}
}

type addPrefixStep struct{}

func (addPrefixStep) Apply(document *Document) error {
	for _, name := range document.Names() {
		if strings.HasPrefix(name, document.prefix) {
			continue
		}
		if err := document.Rename(name, document.prefix+name); err != nil {
			return err
		}
	}
	return nil
}

func (addPrefixStep) renames(prefix string, schema *Schema) [][2]string {
	var pairs [][2]string
	for _, definition := range schema.Definitions() {
		pairs = append(pairs, [2]string{definition.Name(), prefix + definition.Name()})
	}
	return pairs
}

// Custom runs change on the document.
func Custom(change func(*Document) error) Step {
	return customStep(change)
}

type customStep func(*Document) error

func (step customStep) Apply(document *Document) error {
	return step(document)
}

// legacyNames maps every name that a migration renamed to the name the
// current build reads.
func legacyNames(migrations []Migration, prefix string, schema *Schema) map[string]string {
	current := map[string]string{}
	for _, migration := range migrations {
		for _, step := range migration.Steps {
			renamer, ok := step.(renaming)
			if !ok {
				continue
			}
			for _, pair := range renamer.renames(prefix, schema) {
				old, new := pair[0], pair[1]
				for legacy, target := range current {
					if target == old {
						current[legacy] = new
					}
				}
				current[old] = new
			}
		}
	}
	return current
}
