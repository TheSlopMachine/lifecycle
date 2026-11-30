// Package configuration owns the settings of a program: typed keys, the
// dotenv file that stores them, the migrations that carry old files to the
// current shape, and the resolution of every value from the environment,
// the file and the defaults.
package configuration

import (
	"fmt"
	"strings"
)

// Prefix returns the environment prefix of a program: its name in upper
// case, "-" as "_", and a trailing "_". "llm-router" gives "LLM_ROUTER_".
func Prefix(programName string) string {
	return strings.ToUpper(strings.ReplaceAll(programName, "-", "_")) + "_"
}

// Schema lists the keys of a program.
type Schema struct {
	definitions []Definition
	checks      []func(Values) error
}

// NewSchema returns an empty schema.
func NewSchema() *Schema {
	return &Schema{}
}

// Add declares key in schema and returns it.
func Add[T any](schema *Schema, key *Key[T]) *Key[T] {
	schema.definitions = append(schema.definitions, key)
	return key
}

// Check adds a rule over the resolved values: two paths that must differ,
// a port that must not match another.
func (schema *Schema) Check(check func(Values) error) {
	schema.checks = append(schema.checks, check)
}

// Definitions returns the keys in declaration order.
func (schema *Schema) Definitions() []Definition {
	return append([]Definition(nil), schema.definitions...)
}

// Lookup finds a key by its short or its prefixed name, ignoring case.
func (schema *Schema) Lookup(name, prefix string) (Definition, bool) {
	trimmed := strings.TrimSpace(name)
	for _, definition := range schema.definitions {
		if strings.EqualFold(trimmed, definition.Name()) || strings.EqualFold(trimmed, prefix+definition.Name()) {
			return definition, true
		}
	}
	return nil, false
}

// Validate rejects empty and duplicate names, names that are not
// upper-case words and the reserved version key.
func (schema *Schema) Validate() error {
	seen := map[string]bool{}
	for _, definition := range schema.definitions {
		name := definition.Name()
		if name == "" {
			return fmt.Errorf("a configuration key has no name")
		}
		for _, character := range name {
			if !(character >= 'A' && character <= 'Z') && !(character >= '0' && character <= '9') && character != '_' {
				return fmt.Errorf("configuration key %q must hold only A-Z, 0-9 and _", name)
			}
		}
		if name == VersionKey {
			return fmt.Errorf("configuration key %s is reserved", VersionKey)
		}
		if seen[name] {
			return fmt.Errorf("configuration key %s is declared twice", name)
		}
		seen[name] = true
	}
	return nil
}
