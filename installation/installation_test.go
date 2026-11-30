package installation

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheSlopMachine/lifecycle/packagemanager"
	"github.com/TheSlopMachine/lifecycle/packaging"
)

var hello = packagemanager.Program{Name: "hello", HomebrewTap: "theslopmachine/packages"}

func touch(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name      string
		version   string
		marker    string
		container bool
		kind      Kind
		manager   string
		conflict  bool
	}{
		{name: "standalone", version: "1.2.3", kind: KindStandalone},
		{name: "development", version: "dev", kind: KindDevelopment},
		{name: "package", version: "1.2.3", marker: "APK", kind: KindPackage, manager: "APK"},
		{name: "container", version: "1.2.3", container: true, kind: KindContainer},
		{name: "container ignores marker", version: "1.2.3", marker: "APT", container: true, kind: KindContainer},
		{name: "package with a development build", version: "dev", marker: "APT", conflict: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			executable := filepath.Join(root, "usr", "bin", "hello")
			touch(t, executable, "")
			if testCase.marker != "" {
				touch(t, packaging.MarkerPath(executable, "hello"), testCase.marker+"\n")
			}
			if testCase.container {
				touch(t, filepath.Join(root, ".dockerenv"), "")
			}
			found, err := Detect(Request{Program: hello, BuildVersion: testCase.version, Executable: executable, Root: root})
			if testCase.conflict {
				if !errors.Is(err, ErrConflict) {
					t.Fatalf("Detect = %+v, %v, want ErrConflict", found, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			if found.Kind != testCase.kind {
				t.Errorf("kind = %s, want %s", found.Kind, testCase.kind)
			}
			if testCase.manager != "" && (found.Manager == nil || found.Manager.Name != testCase.manager) {
				t.Errorf("manager = %+v, want %s", found.Manager, testCase.manager)
			}
			if testCase.manager == "" && found.Manager != nil {
				t.Errorf("manager = %+v, want none", found.Manager)
			}
		})
	}
}

func TestDetectUsesRunningBinary(t *testing.T) {
	found, err := Detect(Request{Program: hello, BuildVersion: "dev", Root: t.TempDir()})
	if err != nil || found.Executable == "" || found.Kind != KindDevelopment {
		t.Errorf("Detect = %+v, %v", found, err)
	}
}
