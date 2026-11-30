package directories

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func setHome(t *testing.T, directory string) {
	t.Helper()
	t.Setenv("HOME", directory)
	t.Setenv("USERPROFILE", directory)
	for _, variable := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, "")
	}
}

func TestUserDirectories(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	layout := Layout{Name: "hello", Scope: ScopeUser, Profile: ProfileProduction}
	cases := map[Base]string{
		Configuration: filepath.Join(home, ".config", "hello"),
		Data:          filepath.Join(home, ".local", "share", "hello"),
		State:         filepath.Join(home, ".local", "state", "hello"),
		Cache:         filepath.Join(home, ".cache", "hello"),
	}
	for base, want := range cases {
		if got, err := layout.Directory(base); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", base, got, err, want)
		}
	}
}

func TestUserDirectoriesHonorXDG(t *testing.T) {
	setHome(t, t.TempDir())
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "data"))
	layout := Layout{Name: "hello", Scope: ScopeUser}
	if got, _ := layout.Directory(Configuration); got != filepath.Join(base, "config", "hello") {
		t.Errorf("configuration = %q", got)
	}
	if got, _ := layout.Directory(Data); got != filepath.Join(base, "data", "hello") {
		t.Errorf("data = %q", got)
	}
}

func TestSystemDirectories(t *testing.T) {
	root := t.TempDir()
	layout := Layout{Name: "hello", Scope: ScopeSystem, Root: root, OperatingSystem: "linux"}
	cases := map[Base]string{
		Configuration: filepath.Join(root, "etc", "hello"),
		Data:          filepath.Join(root, "var", "lib", "hello"),
		State:         filepath.Join(root, "var", "lib", "hello"),
		Cache:         filepath.Join(root, "var", "cache", "hello"),
	}
	for base, want := range cases {
		if got, err := layout.Directory(base); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", base, got, err, want)
		}
	}
	layout.OperatingSystem = "windows"
	if _, err := layout.Directory(Data); !errors.Is(err, ErrNoSystemDirectories) {
		t.Errorf("windows system directory error = %v, want ErrNoSystemDirectories", err)
	}
}

func TestDevelopmentFiles(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	layout := Layout{Name: "hello", Scope: ScopeUser, Profile: ProfileDevelopment}
	cases := []struct {
		base Base
		name string
		want string
	}{
		{Data, "hello.sqlite3", filepath.Join(home, ".local", "share", "hello", "hello.dev.sqlite3")},
		{Cache, "hello.cache.sqlite3", filepath.Join(home, ".cache", "hello", "hello.cache.dev.sqlite3")},
		{State, "journal", filepath.Join(home, ".local", "state", "hello", "journal.dev")},
		{Configuration, "credentials.key", filepath.Join(home, ".config", "hello", "credentials.key")},
	}
	for _, testCase := range cases {
		if got, err := layout.File(testCase.base, testCase.name); err != nil || got != testCase.want {
			t.Errorf("File(%s, %s) = %q, %v, want %q", testCase.base, testCase.name, got, err, testCase.want)
		}
	}
	if got, _ := layout.ConfigurationFile(); got != filepath.Join(home, ".config", "hello", ".env.dev") {
		t.Errorf("development configuration file = %q", got)
	}
	layout.Profile = ProfileProduction
	if got, _ := layout.ConfigurationFile(); got != filepath.Join(home, ".config", "hello", ".env") {
		t.Errorf("production configuration file = %q", got)
	}
	if got, _ := layout.File(Data, "hello.sqlite3"); got != filepath.Join(home, ".local", "share", "hello", "hello.sqlite3") {
		t.Errorf("production data file = %q", got)
	}
}

func TestParseProfile(t *testing.T) {
	if profile, err := ParseProfile(" Development "); err != nil || profile != ProfileDevelopment {
		t.Errorf("ParseProfile = %q, %v", profile, err)
	}
	if _, err := ParseProfile("staging"); err == nil {
		t.Error("ParseProfile(staging) succeeded")
	}
}

func TestManaged(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	layout := Layout{Name: "hello", Scope: ScopeUser}
	if !layout.Managed(filepath.Join(home, ".local", "share", "hello", "hello.sqlite3")) {
		t.Error("data file is not managed")
	}
	if layout.Managed(filepath.Join(t.TempDir(), "custom", "hello.sqlite3")) {
		t.Error("custom path is managed")
	}
	if layout.Managed(".") {
		t.Error(". is managed")
	}
}

func TestEnsureParentDirectory(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	layout := Layout{Name: "hello", Scope: ScopeUser}
	target := filepath.Join(home, ".local", "share", "hello", "hello.sqlite3")
	if err := layout.EnsureParentDirectory(target); err != nil {
		t.Fatalf("EnsureParentDirectory: %v", err)
	}
	if information, err := os.Stat(filepath.Dir(target)); err != nil || !information.IsDir() {
		t.Fatalf("managed directory missing: %v", err)
	}
	custom := filepath.Join(t.TempDir(), "absent", "hello.sqlite3")
	if err := layout.EnsureParentDirectory(custom); !errors.Is(err, ErrParentMissing) {
		t.Errorf("custom error = %v, want ErrParentMissing", err)
	}
}
