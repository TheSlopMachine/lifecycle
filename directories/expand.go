package directories

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Sentinel errors for path expansion. Match with errors.Is.
var (
	ErrHomeDirectoryUnresolvable = errors.New("home directory unresolvable")
	ErrUnsupportedTilde          = errors.New("unsupported tilde expression")
)

// ExpandPath resolves a leading tilde, Windows %NAME% references and POSIX
// $VAR/${VAR} references in path, then cleans the result.
//
// Tilde expansion applies only at position zero: "~" alone returns the home
// directory, "~/" and "~\" join the home directory with the remainder.
// "~other/..." returns ErrUnsupportedTilde. A tilde elsewhere stays
// literal. Values that variables introduce never gain tilde treatment.
//
// Percent and dollar expansion run on every OS. "%NAME%" with
// NAME=[A-Za-z0-9_]+ resolves through the process environment (missing
// resolves to empty, "%%" resolves to "%", a lone "%" stays literal).
// "$VAR" and "${VAR}" resolve through os.ExpandEnv.
//
// Empty input returns empty without error.
func ExpandPath(path string) (string, error) {
	trimmedPath := strings.TrimSpace(path)
	if trimmedPath == "" {
		return "", nil
	}
	if strings.HasPrefix(trimmedPath, "~") {
		return expandTildePath(trimmedPath)
	}
	expandedValue := expandVariables(trimmedPath)
	if strings.TrimSpace(expandedValue) == "" {
		return "", nil
	}
	return filepath.Clean(expandedValue), nil
}

func expandTildePath(trimmedPath string) (string, error) {
	homeDirectory, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(homeDirectory) == "" {
		return "", fmt.Errorf("expand path %q: %w", trimmedPath, ErrHomeDirectoryUnresolvable)
	}
	if len(trimmedPath) == 1 {
		return filepath.Clean(homeDirectory), nil
	}
	separator := trimmedPath[1]
	if separator != '/' && separator != '\\' {
		return "", fmt.Errorf("expand path %q: %w", trimmedPath, ErrUnsupportedTilde)
	}
	remainder := trimmedPath[2:]
	if strings.TrimSpace(remainder) == "" {
		return filepath.Clean(homeDirectory), nil
	}
	expandedRemainder := expandVariables(remainder)
	if strings.TrimSpace(expandedRemainder) == "" {
		return filepath.Clean(homeDirectory), nil
	}
	// Backslash splits the remainder on every OS in the "~\" form.
	normalizedRemainder := strings.ReplaceAll(expandedRemainder, `\`, "/")
	return filepath.Join(homeDirectory, normalizedRemainder), nil
}

func expandVariables(value string) string {
	return os.ExpandEnv(expandPercentVariables(value))
}

func expandPercentVariables(value string) string {
	var builder strings.Builder
	position := 0
	for position < len(value) {
		relativePercent := strings.IndexByte(value[position:], '%')
		if relativePercent < 0 {
			builder.WriteString(value[position:])
			break
		}
		percentPosition := position + relativePercent
		builder.WriteString(value[position:percentPosition])
		relativeClosing := strings.IndexByte(value[percentPosition+1:], '%')
		if relativeClosing < 0 {
			builder.WriteString(value[percentPosition:])
			break
		}
		closingPosition := percentPosition + 1 + relativeClosing
		variableName := value[percentPosition+1 : closingPosition]
		switch {
		case variableName == "":
			builder.WriteByte('%')
		case !isVariableName(variableName):
			builder.WriteString(value[percentPosition : closingPosition+1])
		default:
			builder.WriteString(os.Getenv(variableName))
		}
		position = closingPosition + 1
	}
	return builder.String()
}

func isVariableName(name string) bool {
	if name == "" {
		return false
	}
	for _, character := range name {
		switch {
		case character >= 'A' && character <= 'Z':
		case character >= 'a' && character <= 'z':
		case character >= '0' && character <= '9':
		case character == '_':
		default:
			return false
		}
	}
	return true
}
