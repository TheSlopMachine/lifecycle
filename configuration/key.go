package configuration

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TheSlopMachine/lifecycle/directories"
)

// Storage says where a key may be written.
type Storage int

const (
	// StorageFile keys are in the template, `config list` and `config set`.
	StorageFile Storage = iota
	// StorageEnvironment keys come from the process environment or from a
	// line written by hand. `config set` refuses them and the template
	// leaves them out.
	StorageEnvironment
)

// Definition is the untyped view of a key that the schema and the config
// commands work with.
type Definition interface {
	// Name is the short name, without the program prefix.
	Name() string
	// Description is the text key of the meaning, or empty.
	Description() string
	Storage() Storage
	Secret() bool
	// Optional keys may resolve to an empty value.
	Optional() bool
	// Choices returns the allowed values for a fixed-choice or boolean key,
	// or nil when any value of the key's type is accepted.
	Choices() []string
	// Default returns the value used when nothing sets the key.
	Default(layout directories.Layout) (string, error)
	// Normalize validates raw and returns the text stored in the file.
	Normalize(raw string) (string, error)
}

type properties struct {
	name        string
	description string
	storage     Storage
	secret      bool
	optional    bool
	choices     []string
}

func (properties *properties) Name() string        { return properties.name }
func (properties *properties) Description() string { return properties.description }
func (properties *properties) Storage() Storage    { return properties.storage }
func (properties *properties) Secret() bool        { return properties.secret }
func (properties *properties) Optional() bool      { return properties.optional }
func (properties *properties) Choices() []string   { return slices.Clone(properties.choices) }

// Option changes a key at declaration.
type Option func(*properties)

// Description names the text key that explains the key in `config list`.
func Description(textKey string) Option {
	return func(properties *properties) { properties.description = textKey }
}

// EnvironmentOnly keeps the key out of the template and `config set`.
func EnvironmentOnly() Option {
	return func(properties *properties) { properties.storage = StorageEnvironment }
}

// Secret masks the value in `config list`.
func Secret() Option {
	return func(properties *properties) { properties.secret = true }
}

// Optional lets the key resolve to an empty value: its default is empty
// and From returns the zero value.
func Optional() Option {
	return func(properties *properties) { properties.optional = true }
}

// Key is a typed setting. Programs hold keys and read values with From.
type Key[T any] struct {
	properties
	defaultText func(directories.Layout) (string, error)
	parse       func(string) (T, error)
	normalize   func(string) (string, error)
}

// Default returns the text used when nothing sets the key.
func (key *Key[T]) Default(layout directories.Layout) (string, error) {
	if key.optional {
		return "", nil
	}
	return key.defaultText(layout)
}

// Normalize validates raw and returns its canonical text.
func (key *Key[T]) Normalize(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("value must not be empty: unset the key to restore its default")
	}
	return key.normalize(trimmed)
}

// From returns the resolved value. Resolve validated it, so From cannot
// fail. A key from another schema is a programming error and panics.
func (key *Key[T]) From(values Values) T {
	setting, found := values.Lookup(key.name)
	if !found {
		panic(fmt.Sprintf("configuration key %s is not in the schema of these values", key.name))
	}
	var zero T
	if setting.Value == "" {
		return zero
	}
	value, err := key.parse(setting.Value)
	if err != nil {
		panic(fmt.Sprintf("configuration key %s holds %q, which Resolve accepted: %v", key.name, setting.Value, err))
	}
	return value
}

// New declares a key of any type. format renders a parsed value as the
// canonical text stored in the file.
func New[T any](name string, defaultValue T, parse func(string) (T, error), format func(T) string, options ...Option) *Key[T] {
	key := &Key[T]{
		defaultText: func(directories.Layout) (string, error) { return format(defaultValue), nil },
		parse:       parse,
	}
	key.normalize = func(raw string) (string, error) {
		value, err := parse(raw)
		if err != nil {
			return "", err
		}
		return format(value), nil
	}
	key.name = name
	for _, option := range options {
		option(&key.properties)
	}
	return key
}

// Text declares a free text key.
func Text(name, defaultValue string, options ...Option) *Key[string] {
	return New(name, defaultValue, func(raw string) (string, error) { return strings.TrimSpace(raw), nil }, identity, options...)
}

// Host declares a host name or address.
func Host(name, defaultValue string, options ...Option) *Key[string] {
	return New(name, defaultValue, parseHost, identity, options...)
}

func parseHost(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if strings.ContainsAny(value, " \t/") {
		return "", errors.New("must be a host name or an address")
	}
	return value, nil
}

// PortNumber is a TCP port, 1 to 65535.
type PortNumber uint16

func (port PortNumber) String() string { return strconv.Itoa(int(port)) }

// Port declares a TCP port.
func Port(name string, defaultValue PortNumber, options ...Option) *Key[PortNumber] {
	return New(name, defaultValue, ParsePort, PortNumber.String, options...)
}

// ParsePort reads a TCP port, 1 to 65535.
func ParsePort(raw string) (PortNumber, error) {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("%q is not a port between 1 and 65535", raw)
	}
	return PortNumber(port), nil
}

// JoinHostPort joins a host and a port into a listen address.
func JoinHostPort(host string, port PortNumber) string {
	return net.JoinHostPort(host, port.String())
}

// Integer declares a whole number between minimum and maximum.
func Integer(name string, defaultValue, minimum, maximum int, options ...Option) *Key[int] {
	parse := func(raw string) (int, error) {
		number, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || number < minimum || number > maximum {
			return 0, fmt.Errorf("%q is not a whole number between %d and %d", raw, minimum, maximum)
		}
		return number, nil
	}
	return New(name, defaultValue, parse, strconv.Itoa, options...)
}

// Choice declares one of a fixed set of words. Case does not matter; the
// stored text is the option as declared.
func Choice(name, defaultValue string, choices []string, options ...Option) *Key[string] {
	parse := func(raw string) (string, error) {
		for _, choice := range choices {
			if strings.EqualFold(strings.TrimSpace(raw), choice) {
				return choice, nil
			}
		}
		return "", fmt.Errorf("%q is not one of %s", raw, strings.Join(choices, ", "))
	}
	key := New(name, defaultValue, parse, identity, options...)
	key.choices = slices.Clone(choices)
	return key
}

// Boolean declares true or false.
func Boolean(name string, defaultValue bool, options ...Option) *Key[bool] {
	parse := func(raw string) (bool, error) {
		value, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return false, fmt.Errorf("%q is not true or false", raw)
		}
		return value, nil
	}
	key := New(name, defaultValue, parse, strconv.FormatBool, options...)
	key.choices = []string{"true", "false"}
	return key
}

// Duration declares a Go duration such as 30s or 5m.
func Duration(name string, defaultValue time.Duration, options ...Option) *Key[time.Duration] {
	parse := func(raw string) (time.Duration, error) {
		value, err := time.ParseDuration(strings.TrimSpace(raw))
		if err != nil {
			return 0, fmt.Errorf("%q is not a duration like 30s or 5m", raw)
		}
		return value, nil
	}
	return New(name, defaultValue, parse, time.Duration.String, options...)
}

// Path declares a file path. Its default is file in the base directory of
// the instance layout: the user's XDG directory, the system directory of a
// package, with the development marker in the development profile. From
// returns the expanded path. The file keeps the text as written, so "~"
// stays portable.
func Path(name string, base directories.Base, file string, options ...Option) *Key[string] {
	key := &Key[string]{
		defaultText: func(layout directories.Layout) (string, error) { return layout.File(base, file) },
		parse:       parsePath,
		normalize: func(raw string) (string, error) {
			if _, err := parsePath(raw); err != nil {
				return "", err
			}
			return strings.TrimSpace(raw), nil
		},
	}
	key.name = name
	for _, option := range options {
		option(&key.properties)
	}
	return key
}

func parsePath(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if strings.ContainsAny(value, "'\n\r") {
		return "", errors.New("path must not contain quotes or line breaks")
	}
	expanded, err := directories.ExpandPath(value)
	if err != nil {
		return "", err
	}
	if expanded == "" {
		return "", errors.New("path must not be empty")
	}
	return expanded, nil
}

func identity(value string) string { return value }
