// Package version parses, prints and orders release versions.
package version

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a release version.
type Version struct {
	Major int
	Minor int
	Fix   int
}

// Parse builds a Version from "X.Y[.Z]" with an optional "v" prefix. "X.Y"
// reads as Fix 0. Whitespace around components is allowed.
func Parse(text string) (Version, error) {
	trimmed := strings.TrimSpace(text)
	trimmed = strings.TrimPrefix(trimmed, "v")
	trimmed = strings.TrimPrefix(trimmed, "V")
	parts := strings.Split(trimmed, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return Version{}, fmt.Errorf("expected MAJOR.MINOR[.FIX], got %q", text)
	}
	numbers := make([]int, 3)
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return Version{}, fmt.Errorf("invalid empty component in %q", text)
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return Version{}, fmt.Errorf("invalid numeric component %q in %q", part, text)
		}
		numbers[i] = number
	}
	return Version{Major: numbers[0], Minor: numbers[1], Fix: numbers[2]}, nil
}

// String renders "X.Y" when Fix is 0, otherwise "X.Y.Z".
func (version Version) String() string {
	if version.Fix == 0 {
		return fmt.Sprintf("%d.%d", version.Major, version.Minor)
	}
	return fmt.Sprintf("%d.%d.%d", version.Major, version.Minor, version.Fix)
}

// Compare orders two versions: negative when version is older than other,
// zero when equal, positive when newer.
func (version Version) Compare(other Version) int {
	for _, pair := range [][2]int{{version.Major, other.Major}, {version.Minor, other.Minor}, {version.Fix, other.Fix}} {
		if pair[0] != pair[1] {
			if pair[0] < pair[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}
