package configuration

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/TheSlopMachine/lifecycle/directories"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		name       string
		definition Definition
		raw        string
		want       string
		fails      bool
	}{
		{"port", Port("PORT", 8080), " 9090 ", "9090", false},
		{"port range", Port("PORT", 8080), "70000", "", true},
		{"port text", Port("PORT", 8080), "http", "", true},
		{"host", Host("HOST", "localhost"), "0.0.0.0", "0.0.0.0", false},
		{"host with slash", Host("HOST", "localhost"), "a/b", "", true},
		{"integer", Integer("DAYS", 3, 1, 365), "30", "30", false},
		{"integer below", Integer("DAYS", 3, 1, 365), "0", "", true},
		{"choice", Choice("LEVEL", "info", []string{"debug", "info"}), "DEBUG", "debug", false},
		{"choice unknown", Choice("LEVEL", "info", []string{"debug", "info"}), "trace", "", true},
		{"boolean", Boolean("FLAG", false), "TRUE", "true", false},
		{"duration", Duration("WAIT", time.Second), "90s", "1m30s", false},
		{"path keeps text", Path("DATA", directories.Data, "a.db"), "~/x.db", "~/x.db", false},
		{"path with quote", Path("DATA", directories.Data, "a.db"), "it's", "", true},
		{"empty", Text("NAME", "x"), "  ", "", true},
	}
	for _, testCase := range cases {
		got, err := testCase.definition.Normalize(testCase.raw)
		if testCase.fails {
			if err == nil {
				t.Errorf("%s: Normalize(%q) = %q, want an error", testCase.name, testCase.raw, got)
			}
			continue
		}
		if err != nil || got != testCase.want {
			t.Errorf("%s: Normalize(%q) = %q, %v, want %q", testCase.name, testCase.raw, got, err, testCase.want)
		}
	}
}

func TestDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_DATA_HOME", "")
	layout := directories.Layout{Name: "hello", Scope: directories.ScopeUser, Profile: directories.ProfileDevelopment}
	path := Path("DATA", directories.Data, "hello.sqlite3")
	if got, err := path.Default(layout); err != nil || got != filepath.Join(home, ".local", "share", "hello", "hello.dev.sqlite3") {
		t.Errorf("path default = %q, %v", got, err)
	}
	if got, _ := Port("PORT", 8080).Default(layout); got != "8080" {
		t.Errorf("port default = %q", got)
	}
	if got, _ := Port("ADMIN_PORT", 1, Optional()).Default(layout); got != "" {
		t.Errorf("optional default = %q, want empty", got)
	}
}

func TestOptions(t *testing.T) {
	key := Text("TOKEN", "", Description("hello.key.token"), EnvironmentOnly(), Secret(), Optional())
	if key.Description() != "hello.key.token" || key.Storage() != StorageEnvironment || !key.Secret() || !key.Optional() {
		t.Errorf("options = %+v", key.properties)
	}
	plain := Text("NAME", "x")
	if plain.Storage() != StorageFile || plain.Secret() || plain.Optional() || plain.Choices() != nil {
		t.Errorf("defaults = %+v", plain.properties)
	}
}

func TestChoices(t *testing.T) {
	choice := Choice("LEVEL", "info", []string{"debug", "info"})
	got := choice.Choices()
	if !slices.Equal(got, []string{"debug", "info"}) {
		t.Fatalf("Choice.Choices() = %v", got)
	}
	got[0] = "mutated"
	if !slices.Equal(choice.Choices(), []string{"debug", "info"}) {
		t.Errorf("Choice.Choices() mutated internal slice: %v", choice.Choices())
	}
	flag := Boolean("FLAG", false)
	if !slices.Equal(flag.Choices(), []string{"true", "false"}) {
		t.Errorf("Boolean.Choices() = %v", flag.Choices())
	}
}
