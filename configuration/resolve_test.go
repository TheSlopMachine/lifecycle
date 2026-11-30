package configuration

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TheSlopMachine/lifecycle/directories"
)

type sandbox struct {
	home string
	root string
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	box := sandbox{home: t.TempDir(), root: t.TempDir()}
	t.Setenv("HOME", box.home)
	t.Setenv("USERPROFILE", box.home)
	for _, variable := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME",
		"HELLO_CONFIGURATION_FILE", "HELLO_PROFILE", "HELLO_PORT", "HELLO_HOST", "HELLO_DATA", "HELLO_TOKEN", "PORT"} {
		t.Setenv(variable, "")
	}
	return box
}

func (box sandbox) write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (box sandbox) userFile() string {
	return filepath.Join(box.home, ".config", "hello", ".env")
}

func (box sandbox) systemFile() string {
	return filepath.Join(box.root, "etc", "hello", ".env")
}

type sampleKeys struct {
	schema *Schema
	port   *Key[PortNumber]
	host   *Key[string]
	data   *Key[string]
	token  *Key[string]
}

func newSampleKeys() sampleKeys {
	schema := NewSchema()
	return sampleKeys{
		schema: schema,
		port:   Add(schema, Port("PORT", 8080)),
		host:   Add(schema, Host("HOST", "localhost")),
		data:   Add(schema, Path("DATA", directories.Data, "hello.sqlite3")),
		token:  Add(schema, Text("TOKEN", "", EnvironmentOnly(), Secret(), Optional())),
	}
}

func (box sandbox) request(keys sampleKeys, warnings *bytes.Buffer) Request {
	return Request{
		Name:            "hello",
		Schema:          keys.schema,
		Migrations:      sampleMigrations,
		Persist:         true,
		Warnings:        warnings,
		Root:            box.root,
		OperatingSystem: "linux",
	}
}

func TestResolveSources(t *testing.T) {
	box := newSandbox(t)
	box.write(t, box.userFile(), "HELLO_CONFIGURATION_VERSION=3\nHELLO_PORT=9090\nHELLO_HOST=\n")
	t.Setenv("HELLO_TOKEN", "secret")
	keys := newSampleKeys()
	resolved, err := Resolve(box.request(keys, nil))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Path != box.userFile() || !resolved.Exists || resolved.Scope() != directories.ScopeUser {
		t.Errorf("resolved = %s, %v, %s", resolved.Path, resolved.Exists, resolved.Scope())
	}
	if keys.port.From(resolved.Values) != 9090 || keys.host.From(resolved.Values) != "localhost" || keys.token.From(resolved.Values) != "secret" {
		t.Errorf("values = %+v", resolved.Values.Settings())
	}
	want := filepath.Join(box.home, ".local", "share", "hello", "hello.sqlite3")
	if got := keys.data.From(resolved.Values); got != want {
		t.Errorf("data = %q, want %q", got, want)
	}
	sources := map[string]Source{}
	for _, setting := range resolved.Values.Settings() {
		sources[setting.Name] = setting.Source
	}
	if sources["HELLO_PORT"] != SourceFile || sources["HELLO_HOST"] != SourceDefault || sources["HELLO_TOKEN"] != SourceEnvironment {
		t.Errorf("sources = %v", sources)
	}
}

func TestResolveEnvironmentWinsAndExpandsPaths(t *testing.T) {
	box := newSandbox(t)
	box.write(t, box.userFile(), "HELLO_CONFIGURATION_VERSION=3\nHELLO_PORT=9090\n")
	t.Setenv("HELLO_PORT", "7070")
	t.Setenv("HELLO_DATA", "~/custom.sqlite3")
	keys := newSampleKeys()
	resolved, err := Resolve(box.request(keys, nil))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if keys.port.From(resolved.Values) != 7070 {
		t.Errorf("port = %d", keys.port.From(resolved.Values))
	}
	if got := keys.data.From(resolved.Values); got != filepath.Join(box.home, "custom.sqlite3") {
		t.Errorf("data = %q", got)
	}
}

func TestResolveRejectsInvalidValue(t *testing.T) {
	box := newSandbox(t)
	t.Setenv("HELLO_PORT", "http")
	if _, err := Resolve(box.request(newSampleKeys(), nil)); err == nil || !strings.Contains(err.Error(), "HELLO_PORT") {
		t.Errorf("Resolve = %v, want an error naming HELLO_PORT", err)
	}
}

func TestResolveMigratesAndPersists(t *testing.T) {
	box := newSandbox(t)
	box.write(t, box.userFile(), "PORT=9090\nWEB_PORT=1\n")
	var warnings bytes.Buffer
	keys := newSampleKeys()
	resolved, err := Resolve(box.request(keys, &warnings))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !resolved.Persisted || resolved.Report.From != 0 || resolved.Report.To != 3 {
		t.Errorf("report = %+v, persisted %v", resolved.Report, resolved.Persisted)
	}
	if keys.port.From(resolved.Values) != 9090 {
		t.Errorf("port = %d", keys.port.From(resolved.Values))
	}
	content, _ := os.ReadFile(box.userFile())
	if string(content) != "HELLO_CONFIGURATION_VERSION=3\nHELLO_PORT=9090\n" {
		t.Errorf("file = %q", content)
	}
	backup, _ := os.ReadFile(box.userFile() + ".v0.bak")
	if string(backup) != "PORT=9090\nWEB_PORT=1\n" {
		t.Errorf("backup = %q", backup)
	}
	if !strings.Contains(warnings.String(), box.userFile()) {
		t.Errorf("warnings = %q, want the migrated file", warnings.String())
	}
}

func TestResolveWithoutPersistKeepsFile(t *testing.T) {
	box := newSandbox(t)
	box.write(t, box.userFile(), "PORT=9090\n")
	keys := newSampleKeys()
	request := box.request(keys, nil)
	request.Persist = false
	resolved, err := Resolve(request)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Persisted || !resolved.Report.Changed() || keys.port.From(resolved.Values) != 9090 {
		t.Errorf("resolved = %+v", resolved.Report)
	}
	if content, _ := os.ReadFile(box.userFile()); string(content) != "PORT=9090\n" {
		t.Errorf("file = %q, want it unchanged", content)
	}
}

func TestResolveReadOnlyFileMigratesInMemory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory permissions do not deny writes on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes read-only directories")
	}
	box := newSandbox(t)
	box.write(t, box.userFile(), "PORT=9090\n")
	directory := filepath.Dir(box.userFile())
	if err := os.Chmod(directory, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(directory, 0o755) })
	var warnings bytes.Buffer
	keys := newSampleKeys()
	resolved, err := Resolve(box.request(keys, &warnings))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Persisted || keys.port.From(resolved.Values) != 9090 {
		t.Errorf("persisted %v, port %d", resolved.Persisted, keys.port.From(resolved.Values))
	}
	if !strings.Contains(warnings.String(), "version 0") {
		t.Errorf("warnings = %q, want the read-only notice", warnings.String())
	}
}

func TestResolveReadOnlyCurrentFileStaysQuiet(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory permissions do not deny writes on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes read-only directories")
	}
	box := newSandbox(t)
	box.write(t, box.userFile(), "# written by NixOS\nHELLO_PORT=9090\n")
	directory := filepath.Dir(box.userFile())
	if err := os.Chmod(directory, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(directory, 0o755) })
	var warnings bytes.Buffer
	keys := newSampleKeys()
	resolved, err := Resolve(box.request(keys, &warnings))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if keys.port.From(resolved.Values) != 9090 || warnings.Len() != 0 {
		t.Errorf("port %d, warnings %q, want 9090 and none", keys.port.From(resolved.Values), warnings.String())
	}
}

func TestSameAssignmentsIgnoresVersion(t *testing.T) {
	if !parse("PORT=1\n").sameAssignments(parse("HELLO_CONFIGURATION_VERSION=2\nPORT=1\n")) {
		t.Error("a version line counts as a change")
	}
	if parse("PORT=1\n").sameAssignments(parse("PORT=2\n")) {
		t.Error("a changed value counts as equal")
	}
	if parse("PORT=1\n").sameAssignments(parse("HELLO_PORT=1\n")) {
		t.Error("a renamed key counts as equal")
	}
}

func TestResolveRefusesNewerFile(t *testing.T) {
	box := newSandbox(t)
	box.write(t, box.userFile(), "HELLO_CONFIGURATION_VERSION=9\n")
	_, err := Resolve(box.request(newSampleKeys(), nil))
	var newer *NewerVersionError
	if !errors.As(err, &newer) || newer.Path != box.userFile() || newer.Latest != 3 {
		t.Errorf("Resolve = %v, want *NewerVersionError for the file", err)
	}
}

func TestResolveSystemScope(t *testing.T) {
	box := newSandbox(t)
	box.write(t, box.systemFile(), "HELLO_CONFIGURATION_VERSION=3\n")
	keys := newSampleKeys()
	resolved, err := Resolve(box.request(keys, nil))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Path != box.systemFile() || resolved.Scope() != directories.ScopeSystem {
		t.Fatalf("resolved = %s, %s", resolved.Path, resolved.Scope())
	}
	if got := keys.data.From(resolved.Values); got != filepath.Join(box.root, "var", "lib", "hello", "hello.sqlite3") {
		t.Errorf("system data = %q", got)
	}
	box.write(t, box.userFile(), "HELLO_CONFIGURATION_VERSION=3\n")
	resolved, err = Resolve(box.request(keys, nil))
	if err != nil || resolved.Path != box.userFile() {
		t.Errorf("with a user file = %v, %v, want the user file", resolved, err)
	}
}

func TestResolveFileVariable(t *testing.T) {
	box := newSandbox(t)
	custom := filepath.Join(t.TempDir(), "custom.env")
	t.Setenv("HELLO_CONFIGURATION_FILE", custom)
	resolved, err := Resolve(box.request(newSampleKeys(), nil))
	if err != nil || resolved.Path != custom || resolved.Exists || resolved.Scope() != directories.ScopeUser {
		t.Errorf("Resolve = %+v, %v", resolved, err)
	}
	t.Setenv("HELLO_CONFIGURATION_FILE", box.systemFile())
	resolved, err = Resolve(box.request(newSampleKeys(), nil))
	if err != nil || resolved.Scope() != directories.ScopeSystem {
		t.Errorf("system file through the variable = %+v, %v", resolved, err)
	}
}

func TestResolveDevelopmentProfile(t *testing.T) {
	box := newSandbox(t)
	keys := newSampleKeys()
	request := box.request(keys, nil)
	request.DefaultProfile = directories.ProfileDevelopment
	resolved, err := Resolve(request)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Path != filepath.Join(box.home, ".config", "hello", ".env.dev") {
		t.Errorf("path = %q", resolved.Path)
	}
	if got := keys.data.From(resolved.Values); !strings.HasSuffix(got, "hello.dev.sqlite3") {
		t.Errorf("data = %q", got)
	}
	t.Setenv("HELLO_PROFILE", "production")
	resolved, err = Resolve(request)
	if err != nil || resolved.Profile() != directories.ProfileProduction {
		t.Errorf("variable override = %v, %v", resolved, err)
	}
	t.Setenv("HELLO_PROFILE", "staging")
	if _, err := Resolve(request); err == nil {
		t.Error("an unknown profile was accepted")
	}
}

func TestResolveWarnsAboutLegacyVariables(t *testing.T) {
	box := newSandbox(t)
	t.Setenv("PORT", "3000")
	var warnings bytes.Buffer
	if _, err := Resolve(box.request(newSampleKeys(), &warnings)); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !strings.Contains(warnings.String(), "PORT") || !strings.Contains(warnings.String(), "HELLO_PORT") {
		t.Errorf("warnings = %q, want PORT and HELLO_PORT", warnings.String())
	}
}

func TestResolveRunsChecks(t *testing.T) {
	box := newSandbox(t)
	keys := newSampleKeys()
	keys.schema.Check(func(values Values) error {
		if keys.port.From(values) == 8080 {
			return errors.New("port 8080 is taken")
		}
		return nil
	})
	if _, err := Resolve(box.request(keys, nil)); err == nil || err.Error() != "port 8080 is taken" {
		t.Errorf("Resolve = %v, want the check error", err)
	}
}

func TestTemplate(t *testing.T) {
	box := newSandbox(t)
	keys := newSampleKeys()
	layout := directories.Layout{Name: "hello", Scope: directories.ScopeUser}
	document, err := Template(layout, keys.schema, 3)
	if err != nil {
		t.Fatalf("Template: %v", err)
	}
	want := "# hello configuration\nHELLO_CONFIGURATION_VERSION=3\n# HELLO_PORT=8080\n# HELLO_HOST=localhost\n# HELLO_DATA=" +
		filepath.Join(box.home, ".local", "share", "hello", "hello.sqlite3") + "\n"
	if got := string(document.Bytes()); got != want {
		t.Errorf("template = %q, want %q", got, want)
	}
}

func TestSchemaValidate(t *testing.T) {
	if err := newSampleKeys().schema.Validate(); err != nil {
		t.Errorf("valid schema: %v", err)
	}
	for _, names := range [][]string{{"PORT", "PORT"}, {"port"}, {"CONFIGURATION_VERSION"}, {""}} {
		schema := NewSchema()
		for _, name := range names {
			Add(schema, Text(name, "x"))
		}
		if err := schema.Validate(); err == nil {
			t.Errorf("schema %v validated", names)
		}
	}
}

func TestSchemaLookup(t *testing.T) {
	schema := newSampleKeys().schema
	for _, name := range []string{"PORT", "port", "HELLO_PORT", "hello_port"} {
		if definition, found := schema.Lookup(name, "HELLO_"); !found || definition.Name() != "PORT" {
			t.Errorf("Lookup(%q) = %v, %v", name, definition, found)
		}
	}
	if _, found := schema.Lookup("MISSING", "HELLO_"); found {
		t.Error("Lookup(MISSING) found a key")
	}
}
