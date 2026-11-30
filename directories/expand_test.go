package directories

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestExpandPath(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("LIFECYCLE_EXPAND_TEST_VALUE", "hello")
	os.Unsetenv("LIFECYCLE_EXPAND_TEST_MISSING")

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "", ""},
		{"blank", "   ", ""},
		{"relative", "relative/db.sqlite3", filepath.Clean("relative/db.sqlite3")},
		{"dot", "a/./b", filepath.Clean("a/b")},
		{"tilde", "~", filepath.Clean(home)},
		{"tildeSlash", "~/data/db.sqlite3", filepath.Join(home, "data/db.sqlite3")},
		{"tildeBackslash", `~\data\db.sqlite3`, filepath.Join(home, "data/db.sqlite3")},
		{"tildeDollarRemainder", "~/$LIFECYCLE_EXPAND_TEST_VALUE/db.sqlite3", filepath.Join(home, "hello/db.sqlite3")},
		{"tildePercentRemainder", "~/%LIFECYCLE_EXPAND_TEST_VALUE%/db.sqlite3", filepath.Join(home, "hello/db.sqlite3")},
		{"absoluteTildeStays", "/test/~", filepath.Clean("/test/~")},
		{"dollar", "$LIFECYCLE_EXPAND_TEST_VALUE/world", filepath.Clean("hello/world")},
		{"braced", "${LIFECYCLE_EXPAND_TEST_VALUE}/world", filepath.Clean("hello/world")},
		{"missingDollar", "$LIFECYCLE_EXPAND_TEST_MISSING/world", filepath.Clean("/world")},
		{"percent", "%LIFECYCLE_EXPAND_TEST_VALUE%/world", filepath.Clean("hello/world")},
		{"missingPercent", "%LIFECYCLE_EXPAND_TEST_MISSING%/world", filepath.Clean("/world")},
		{"escapedPercent", "%%", "%"},
		{"lonePercent", "100%", filepath.Clean("100%")},
		{"invalidPercentStays", "%HOME DIR%/x", filepath.Clean("%HOME DIR%/x")},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			expanded, err := ExpandPath(testCase.input)
			if err != nil {
				t.Fatalf("ExpandPath(%q): %v", testCase.input, err)
			}
			if expanded != testCase.want {
				t.Fatalf("ExpandPath(%q) = %q, want %q", testCase.input, expanded, testCase.want)
			}
		})
	}
}

func TestExpandPathRejectsTildeUser(t *testing.T) {
	setHome(t, t.TempDir())
	for _, input := range []string{"~other/db.sqlite3", "~foo"} {
		if _, err := ExpandPath(input); !errors.Is(err, ErrUnsupportedTilde) {
			t.Fatalf("ExpandPath(%q) error = %v, want ErrUnsupportedTilde", input, err)
		}
	}
}
