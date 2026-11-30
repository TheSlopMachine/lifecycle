package configuration

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/TheSlopMachine/lifecycle/directories"
)

func parse(content string) *Document {
	return ParseDocument([]byte(content), "HELLO_")
}

func TestDocumentSetKeepsCommentsAndOrder(t *testing.T) {
	document := parse("# header\nHOST=localhost\n\n# port\nPORT=8080\nLOG_LEVEL=info\n")
	if err := document.Set("PORT", "9090"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got, want := string(document.Bytes()), "# header\nHOST=localhost\n\n# port\nPORT=9090\nLOG_LEVEL=info\n"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestDocumentSetAppendsMissingKey(t *testing.T) {
	document := parse("HOST=localhost\n")
	if err := document.Set("PORT", "9090"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got, want := string(document.Bytes()), "HOST=localhost\nPORT=9090\n"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestDocumentQuotesValuesWithSpaces(t *testing.T) {
	document := parse("")
	if err := document.Set("DB_PATH", "/data/my dir/x.sqlite3"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := string(document.Bytes()); got != "DB_PATH='/data/my dir/x.sqlite3'\n" {
		t.Errorf("content = %q", got)
	}
	if value, found := document.Lookup("DB_PATH"); !found || value != "/data/my dir/x.sqlite3" {
		t.Errorf("Lookup = %q, %v", value, found)
	}
	if err := document.Set("DB_PATH", "it's"); err == nil {
		t.Error("a value with a quote was accepted")
	}
}

func TestDocumentUnset(t *testing.T) {
	document := parse("# c\nPORT=1\nHOST=h\nPORT=2\n")
	if !document.Unset("PORT") {
		t.Fatal("Unset found nothing")
	}
	if got, want := string(document.Bytes()), "# c\nHOST=h\n"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	if document.Unset("PORT") {
		t.Error("second Unset removed something")
	}
}

func TestDocumentLookupParsesForms(t *testing.T) {
	document := parse("A=plain # comment\nexport B=\"quoted \\\"x\\\"\"\nC='single # kept'\nD=\n#E=hidden\n")
	cases := map[string]struct {
		value string
		found bool
	}{
		"A": {"plain", true},
		"B": {"quoted \"x\"", true},
		"C": {"single # kept", true},
		"D": {"", true},
		"E": {"", false},
	}
	for name, want := range cases {
		if value, found := document.Lookup(name); found != want.found || value != want.value {
			t.Errorf("Lookup(%s) = %q, %v, want %q, %v", name, value, found, want.value, want.found)
		}
	}
}

func TestDocumentRename(t *testing.T) {
	document := parse("  export PORT='80 80' # note\nHOST=h\n")
	if err := document.Rename("PORT", "HELLO_PORT"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if got, want := string(document.Bytes()), "  export HELLO_PORT='80 80' # note\nHOST=h\n"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	if err := document.Rename("ABSENT", "HELLO_ABSENT"); err != nil {
		t.Errorf("Rename of a missing key = %v", err)
	}
}

func TestDocumentRenameConflict(t *testing.T) {
	same := parse("PORT=1\nHELLO_PORT=1\n")
	if err := same.Rename("PORT", "HELLO_PORT"); err != nil {
		t.Fatalf("Rename with equal values: %v", err)
	}
	if got := string(same.Bytes()); got != "HELLO_PORT=1\n" {
		t.Errorf("content = %q, want the old line dropped", got)
	}
	different := parse("PORT=1\nHELLO_PORT=2\n")
	var conflict *ConflictError
	if err := different.Rename("PORT", "HELLO_PORT"); !errors.As(err, &conflict) {
		t.Fatalf("Rename with different values = %v, want *ConflictError", err)
	}
	if conflict.OldValue != "1" || conflict.NewValue != "2" {
		t.Errorf("conflict = %+v", conflict)
	}
}

func TestDocumentVersion(t *testing.T) {
	if version, err := parse("PORT=1\n").Version(); err != nil || version != 0 {
		t.Errorf("unversioned = %d, %v, want 0", version, err)
	}
	if version, err := parse("HELLO_CONFIGURATION_VERSION=3\n").Version(); err != nil || version != 3 {
		t.Errorf("versioned = %d, %v, want 3", version, err)
	}
	if _, err := parse("HELLO_CONFIGURATION_VERSION=x\n").Version(); err == nil {
		t.Error("a broken version was accepted")
	}
	document := parse("# header\n# more\nPORT=1\n")
	document.setVersion(2)
	if got, want := string(document.Bytes()), "# header\n# more\nHELLO_CONFIGURATION_VERSION=2\nPORT=1\n"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	document.setVersion(3)
	if version, _ := document.Version(); version != 3 {
		t.Errorf("version after update = %d", version)
	}
}

func TestWriteDocumentKeepsMode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("PORT=1\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := WriteDocument(path, parse("PORT=2\n"), directories.Layout{Name: "hello"}); err != nil {
		t.Fatalf("WriteDocument: %v", err)
	}
	content, _ := os.ReadFile(path)
	if string(content) != "PORT=2\n" {
		t.Errorf("content = %q", content)
	}
	information, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	want := os.FileMode(0o640)
	if runtime.GOOS == "windows" {
		want = 0o666
	}
	if information.Mode().Perm() != want {
		t.Errorf("mode = %v, want %v", information.Mode().Perm(), want)
	}
}

func TestReadDocumentMissing(t *testing.T) {
	document, exists, err := ReadDocument(filepath.Join(t.TempDir(), "absent"), "HELLO_")
	if err != nil || exists || len(document.Names()) != 0 {
		t.Errorf("ReadDocument = %v, %v, %v", document.Names(), exists, err)
	}
}
