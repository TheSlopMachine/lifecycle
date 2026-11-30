package configuration

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/TheSlopMachine/lifecycle/directories"
)

// VersionKey is the short name of the reserved key that records the
// version of a configuration file.
const VersionKey = "CONFIGURATION_VERSION"

// Document is one configuration file in dotenv format, edited line by
// line. Comments, blank lines and the order of untouched assignments
// survive every edit.
type Document struct {
	lines  []string
	prefix string
}

// ParseDocument reads dotenv content. prefix is the program prefix that
// AddPrefix and the version key use.
func ParseDocument(content []byte, prefix string) *Document {
	normalized := strings.ReplaceAll(string(content), "\r\n", "\n")
	normalized = strings.TrimSuffix(normalized, "\n")
	document := &Document{prefix: prefix}
	if normalized != "" {
		document.lines = strings.Split(normalized, "\n")
	}
	return document
}

// ReadDocument reads the file at path. A missing file returns an empty
// document and exists false.
func ReadDocument(path, prefix string) (document *Document, exists bool, err error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ParseDocument(nil, prefix), false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read configuration file %s: %w", path, err)
	}
	return ParseDocument(content, prefix), true, nil
}

// Prefix returns the program prefix, for example "LLM_ROUTER_".
func (document *Document) Prefix() string {
	return document.prefix
}

// Bytes renders the document.
func (document *Document) Bytes() []byte {
	content := strings.Join(document.lines, "\n")
	if content != "" {
		content += "\n"
	}
	return []byte(content)
}

// Clone returns an independent copy.
func (document *Document) Clone() *Document {
	return &Document{lines: append([]string(nil), document.lines...), prefix: document.prefix}
}

// Names returns the names of all assignments in file order, each once.
func (document *Document) Names() []string {
	seen := map[string]bool{}
	var names []string
	for _, line := range document.lines {
		if name, _, ok := parseAssignment(line); ok && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

// Lookup returns the last assignment of name.
func (document *Document) Lookup(name string) (string, bool) {
	for index := len(document.lines) - 1; index >= 0; index-- {
		if assignmentName(document.lines[index]) == name {
			_, value, _ := parseAssignment(document.lines[index])
			return value, true
		}
	}
	return "", false
}

// Set replaces the last assignment of name or appends one.
func (document *Document) Set(name, value string) error {
	assignment, err := formatAssignment(name, value)
	if err != nil {
		return err
	}
	for index := len(document.lines) - 1; index >= 0; index-- {
		if assignmentName(document.lines[index]) == name {
			document.lines[index] = assignment
			return nil
		}
	}
	document.lines = append(document.lines, assignment)
	return nil
}

// Unset removes every assignment of name and reports whether one existed.
func (document *Document) Unset(name string) bool {
	kept := document.lines[:0:0]
	removed := false
	for _, line := range document.lines {
		if assignmentName(line) == name {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	document.lines = kept
	return removed
}

// Rename moves every assignment of old to new. A missing old changes
// nothing. When new exists too, equal values drop old and different values
// return *ConflictError.
func (document *Document) Rename(old, new string) error {
	oldValue, found := document.Lookup(old)
	if !found {
		return nil
	}
	if newValue, exists := document.Lookup(new); exists {
		if newValue != oldValue {
			return &ConflictError{Old: old, New: new, OldValue: oldValue, NewValue: newValue}
		}
		document.Unset(old)
		return nil
	}
	for index, line := range document.lines {
		if assignmentName(line) == old {
			document.lines[index] = renameAssignment(line, old, new)
		}
	}
	return nil
}

// Version returns the recorded file version. A file without one is
// version 0.
func (document *Document) Version() (int, error) {
	raw, found := document.Lookup(document.prefix + VersionKey)
	if !found {
		return 0, nil
	}
	version, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || version < 0 {
		return 0, fmt.Errorf("%s%s=%q is not a version", document.prefix, VersionKey, raw)
	}
	return version, nil
}

// setVersion records version. A new version line goes first, after the
// leading comments.
func (document *Document) setVersion(version int) {
	name := document.prefix + VersionKey
	if _, found := document.Lookup(name); found {
		_ = document.Set(name, strconv.Itoa(version))
		return
	}
	position := 0
	for position < len(document.lines) && strings.HasPrefix(strings.TrimSpace(document.lines[position]), "#") {
		position++
	}
	line := name + "=" + strconv.Itoa(version)
	document.lines = append(document.lines[:position], append([]string{line}, document.lines[position:]...)...)
}

// sameAssignments reports whether both documents assign the same values,
// ignoring the version key.
func (document *Document) sameAssignments(other *Document) bool {
	versionName := document.prefix + VersionKey
	collect := func(source *Document) map[string]string {
		values := map[string]string{}
		for _, name := range source.Names() {
			if name != versionName {
				values[name], _ = source.Lookup(name)
			}
		}
		return values
	}
	first, second := collect(document), collect(other)
	if len(first) != len(second) {
		return false
	}
	for name, value := range first {
		if otherValue, found := second[name]; !found || otherValue != value {
			return false
		}
	}
	return true
}

// ConflictError reports a rename whose target already holds another value.
type ConflictError struct {
	Old      string
	New      string
	OldValue string
	NewValue string
}

func (err *ConflictError) Error() string {
	return fmt.Sprintf("%s=%q and %s=%q both exist: keep one", err.Old, err.OldValue, err.New, err.NewValue)
}

// WriteDocument replaces the file at path through a temporary sibling, so a
// crash never leaves a half-written file. Symbolic links are resolved. An
// existing file keeps its mode and owner. A missing parent is created only
// inside the program's directories.
func WriteDocument(path string, document *Document, layout directories.Layout) error {
	if err := layout.EnsureParentDirectory(path); err != nil {
		return err
	}
	return writeFileAtomically(path, document.Bytes())
}

func writeFileAtomically(path string, content []byte) error {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	}
	mode := os.FileMode(0o600)
	existing, statErr := os.Stat(target)
	if statErr == nil {
		mode = existing.Mode().Perm()
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("inspect %s: %w", target, statErr)
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+"-*")
	if err != nil {
		return fmt.Errorf("create temporary file next to %s: %w", target, err)
	}
	temporaryPath := temporary.Name()
	fail := func(err error) error {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
		return err
	}
	if _, err := temporary.Write(content); err != nil {
		return fail(fmt.Errorf("write %s: %w", temporaryPath, err))
	}
	if err := temporary.Close(); err != nil {
		return fail(fmt.Errorf("close %s: %w", temporaryPath, err))
	}
	if err := os.Chmod(temporaryPath, mode); err != nil {
		return fail(fmt.Errorf("chmod %s: %w", temporaryPath, err))
	}
	if statErr == nil {
		if err := copyOwner(existing, temporaryPath); err != nil {
			return fail(err)
		}
	}
	if err := os.Rename(temporaryPath, target); err != nil {
		return fail(fmt.Errorf("replace %s: %w", target, err))
	}
	return nil
}

func assignmentName(line string) string {
	name, _, ok := parseAssignment(line)
	if !ok {
		return ""
	}
	return name
}

// parseAssignment splits one dotenv line. Comments, blank lines and lines
// without a name before "=" are not assignments.
func parseAssignment(line string) (name, value string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	trimmed = strings.TrimPrefix(trimmed, "export ")
	separator := strings.Index(trimmed, "=")
	if separator <= 0 {
		return "", "", false
	}
	name = strings.TrimSpace(trimmed[:separator])
	if name == "" || strings.ContainsAny(name, " \t") {
		return "", "", false
	}
	return name, unquoteValue(strings.TrimSpace(trimmed[separator+1:])), true
}

// renameAssignment replaces the name of an assignment line and keeps its
// indentation, export keyword and value text.
func renameAssignment(line, old, new string) string {
	start := len(line) - len(strings.TrimLeft(line, " \t"))
	rest := line[start:]
	if strings.HasPrefix(rest, "export ") {
		start += len("export ")
		rest = line[start:]
	}
	return line[:start] + new + strings.TrimPrefix(rest, old)
}

func unquoteValue(raw string) string {
	if raw == "" {
		return ""
	}
	switch raw[0] {
	case '\'':
		if end := strings.Index(raw[1:], "'"); end >= 0 {
			return raw[1 : 1+end]
		}
	case '"':
		var builder strings.Builder
		for index := 1; index < len(raw); index++ {
			character := raw[index]
			if character == '\\' && index+1 < len(raw) {
				index++
				switch raw[index] {
				case 'n':
					builder.WriteByte('\n')
				default:
					builder.WriteByte(raw[index])
				}
				continue
			}
			if character == '"' {
				return builder.String()
			}
			builder.WriteByte(character)
		}
	}
	if comment := strings.Index(raw, " #"); comment >= 0 {
		raw = raw[:comment]
	}
	return strings.TrimSpace(raw)
}

func formatAssignment(name, value string) (string, error) {
	if strings.ContainsAny(value, "'\n\r") {
		return "", fmt.Errorf("value for %s must not contain quotes or line breaks", name)
	}
	if strings.ContainsAny(value, " \t#\"\\") {
		value = "'" + value + "'"
	}
	return name + "=" + value, nil
}
