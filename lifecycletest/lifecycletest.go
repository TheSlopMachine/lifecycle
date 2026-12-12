// Package lifecycletest tests programs built on lifecycle: an isolated
// home, in-process command runs and configuration migration fixtures.
package lifecycletest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/TheSlopMachine/lifecycle"
	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/directories"
)

// Sandbox is an isolated home for one test.
type Sandbox struct {
	// Home is the home directory of the test.
	Home string
}

// NewSandbox points HOME at a temporary directory, clears the XDG
// variables and every variable with the program prefix, and selects
// English output. The test environment restores everything afterwards.
func NewSandbox(t testing.TB, programName string) Sandbox {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, variable := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, "")
	}
	prefix := configuration.Prefix(programName)
	for _, entry := range os.Environ() {
		if name, _, found := strings.Cut(entry, "="); found && strings.HasPrefix(name, prefix) {
			t.Setenv(name, "")
		}
	}
	t.Setenv(prefix+lifecycle.LanguageVariable, "en")
	return Sandbox{Home: home}
}

// ConfigurationFile returns the user configuration file of profile. A
// build without a release version uses the development profile.
func (sandbox Sandbox) ConfigurationFile(programName string, profile directories.Profile) string {
	path, err := directories.Layout{Name: programName, Scope: directories.ScopeUser, Profile: profile}.ConfigurationFile()
	if err != nil {
		panic(fmt.Sprintf("lifecycletest: configuration file in the sandbox: %v", err))
	}
	return path
}

// Result is the outcome of one command.
type Result struct {
	Output string
	Errors string
	Code   int
}

// Run runs the program in the test process with arguments and returns
// what it printed and its exit code.
func Run(t testing.TB, program *lifecycle.Program, arguments ...string) Result {
	t.Helper()
	return RunWithInput(t, program, "", arguments...)
}

// RunWithInput runs the program in the test process with standard input
// and arguments, returning what it printed and its exit code.
func RunWithInput(t testing.TB, program *lifecycle.Program, input string, arguments ...string) Result {
	t.Helper()
	var output, errorOutput bytes.Buffer
	code := program.Main(arguments, strings.NewReader(input), &output, &errorOutput)
	return Result{Output: output.String(), Errors: errorOutput.String(), Code: code}
}

var fixtureName = regexp.MustCompile(`^version-([0-9]+)\.env$`)

// Migrations checks the configuration migrations of program against the
// fixtures in directory: every "version-N.env" must migrate to the content
// of "latest.env". Keep one fixture per released configuration version, so
// a new migration that breaks an old file fails the tests.
func Migrations(t testing.TB, program *lifecycle.Program, directory string) {
	t.Helper()
	if !program.HasConfiguration() {
		t.Fatalf("program %q has no configuration feature", program.Name())
	}
	migrations := program.Migrations()
	if err := configuration.ValidateMigrations(migrations); err != nil {
		t.Fatal(err)
	}
	latest, err := os.ReadFile(filepath.Join(directory, "latest.env"))
	if err != nil {
		t.Fatalf("read the latest fixture: %v", err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	prefix := configuration.Prefix(program.Name())
	var versions []int
	for _, entry := range entries {
		match := fixtureName.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		version, _ := strconv.Atoi(match[1])
		versions = append(versions, version)
		content, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		document := configuration.ParseDocument(content, prefix)
		if recorded, err := document.Version(); err != nil || recorded != version {
			t.Errorf("%s records version %d (%v), want %d", entry.Name(), recorded, err, version)
			continue
		}
		if _, err := configuration.Migrate(document, migrations); err != nil {
			t.Errorf("%s: %v", entry.Name(), err)
			continue
		}
		if got := normalizeLines(document.Bytes()); got != normalizeLines(latest) {
			t.Errorf("%s migrates to:\n%s\nwant latest.env:\n%s", entry.Name(), got, normalizeLines(latest))
		}
	}
	if !slices.Contains(versions, 0) {
		t.Errorf("%s has no version-0.env: keep the oldest file shape", directory)
	}
}

func normalizeLines(content []byte) string {
	return strings.TrimSpace(strings.ReplaceAll(string(content), "\r\n", "\n"))
}
