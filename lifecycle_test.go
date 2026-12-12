package lifecycle

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/instance"
	"github.com/TheSlopMachine/lifecycle/packaging"
	"github.com/TheSlopMachine/lifecycle/text"
)

// The test binary acts as the sample program when programVariable is set:
// the daemon starts it as "serve", update stages and runs a copy of it.
const (
	programVariable       = "LIFECYCLE_TEST_PROGRAM"
	programKindVariable   = "LIFECYCLE_TEST_KIND"
	versionVariable       = "LIFECYCLE_TEST_VERSION"
	stagedVersionVariable = "LIFECYCLE_TEST_STAGED_VERSION"
	releasesVariable      = "LIFECYCLE_TEST_RELEASES"
	sampleName            = "lifecycle-sample"
	samplePrefix          = "LIFECYCLE_SAMPLE_"
)

func TestMain(m *testing.M) {
	if os.Getenv(programVariable) != "" {
		build := os.Getenv(versionVariable)
		if executable, err := os.Executable(); err == nil && strings.Contains(filepath.Base(executable), ".update") {
			build = os.Getenv(stagedVersionVariable)
		}
		if base := os.Getenv(releasesVariable); base != "" {
			releaseAPIBase = base
		}
		program := sampleProgram(build)
		if os.Getenv(programKindVariable) == "cli-update" {
			program = cliUpdateProgram(build)
		}
		os.Exit(program.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func sampleProgram(build string) *Program {
	settings := configuration.NewSchema()
	port := configuration.Add(settings, configuration.Port("PORT", 8080))
	app := New(sampleName).
		Build(Build{Version: build, Commit: "abc", Time: "now"}).
		Summary("sample.summary").
		Text(text.Catalog{
			text.English: {"sample.summary": "sample program"},
			text.Russian: {"sample.summary": "пример программы"},
		})

	app.Configure(settings).
		Migrations(configuration.Migration{
			Version: 1,
			Summary: "Prefix every key",
			Steps:   []configuration.Step{configuration.AddPrefix()},
		})

	app.Serve(func(ctx context.Context, run Run) error {
		listener, err := net.Listen("tcp", configuration.JoinHostPort("127.0.0.1", port.From(run.Values())))
		if err != nil {
			return err
		}
		defer listener.Close()
		if err := run.Ready(listener.Addr().String()); err != nil {
			return err
		}
		<-ctx.Done()
		return nil
	}).
		Daemon().
		Status(func(context.Context, *Context, instance.Info) []StatusRow {
			return []StatusRow{{Label: "probe", Value: "answering"}}
		})

	app.Update("TheSlopMachine/" + sampleName).
		Before(func(context.Context, *Context) ([]string, error) {
			return []string{"sample backup kept", "second note"}, nil
		})

	return app
}

func cliUpdateProgram(build string) *Program {
	app := New(sampleName).
		Build(Build{Version: build, Commit: "abc", Time: "now"}).
		Summary("cli update program")
	app.Update("TheSlopMachine/" + sampleName)
	return app
}

type sandbox struct {
	home string
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, variable := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME",
		samplePrefix + "PORT", samplePrefix + "PROFILE", samplePrefix + "CONFIGURATION_FILE"} {
		t.Setenv(variable, "")
	}
	t.Setenv(samplePrefix+LanguageVariable, "en")
	return sandbox{home: home}
}

func (box sandbox) configurationFile() string {
	return filepath.Join(box.home, ".config", sampleName, ".env")
}

type result struct {
	output string
	errors string
	code   int
}

func runWith(program *Program, input string, arguments ...string) result {
	var output, errorOutput bytes.Buffer
	code := program.Main(arguments, strings.NewReader(input), &output, &errorOutput)
	return result{output: output.String(), errors: errorOutput.String(), code: code}
}

func run(build string, arguments ...string) result {
	return runWith(sampleProgram(build), "", arguments...)
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
}

func TestValidateRejectsBrokenPrograms(t *testing.T) {
	cases := map[string]func() *Program{
		"name": func() *Program {
			return New("bad name")
		},
		"repository": func() *Program {
			app := New(sampleName)
			app.Update("nobody")
			return app
		},
		"serve": func() *Program {
			app := New(sampleName)
			app.Serve(nil)
			return app
		},
		"schema": func() *Program {
			app := New(sampleName)
			app.Configure(nil)
			return app
		},
		"migrations": func() *Program {
			app := New(sampleName)
			app.Configure(configuration.NewSchema()).Migrations(configuration.Migration{Version: 2, Summary: "gap"})
			return app
		},
		"group": func() *Program {
			app := New(sampleName)
			app.Command(func() *cobra.Command { return &cobra.Command{Use: "x"} }).Group("other")
			return app
		},
		"duplicate configure": func() *Program {
			app := New(sampleName)
			app.Configure(configuration.NewSchema())
			app.Configure(configuration.NewSchema())
			return app
		},
		"duplicate serve": func() *Program {
			app := New(sampleName)
			noop := func(context.Context, Run) error { return nil }
			app.Serve(noop)
			app.Serve(noop)
			return app
		},
		"duplicate update": func() *Program {
			app := New(sampleName)
			app.Update("a/b")
			app.Update("a/c")
			return app
		},
		"duplicate root": func() *Program {
			app := New(sampleName)
			app.Root(func(*cobra.Command) {})
			app.Root(func(*cobra.Command) {})
			return app
		},
		"nil feature": func() *Program {
			return New(sampleName).Use(nil)
		},
		"broken catalog": func() *Program {
			return New(sampleName).Text(text.Catalog{text.Russian: {"x": "y"}})
		},
	}
	for name, build := range cases {
		if err := build().Validate(); err == nil {
			t.Errorf("%s: Validate succeeded", name)
		}
	}
}

func TestVersion(t *testing.T) {
	newSandbox(t)
	got := run("1.0.0", "version")
	if got.code != 0 || !strings.HasPrefix(got.output, "lifecycle-sample version 1.0\n") || !strings.Contains(got.output, "standalone binary") {
		t.Errorf("version = %+v", got)
	}
	got = run("1.2.3", "version")
	if got.code != 0 || !strings.HasPrefix(got.output, "lifecycle-sample version 1.2.3\n") {
		t.Errorf("version 1.2.3 = %+v", got)
	}
}

func TestRussianHelp(t *testing.T) {
	newSandbox(t)
	t.Setenv(samplePrefix+LanguageVariable, "ru")
	defer text.Use(text.English)
	got := run("1.0.0", "--help")
	if got.code != 0 || !strings.Contains(got.output, "пример программы") || !strings.Contains(got.output, "Обслуживание:") {
		t.Errorf("help = %+v", got)
	}
}

func TestStatusOfStoppedServer(t *testing.T) {
	newSandbox(t)
	got := run("1.0.0", "status")
	if got.code != notRunningExitCode || !strings.Contains(got.output, "stopped") || !strings.Contains(got.output, "standalone binary") {
		t.Errorf("status = %+v", got)
	}
}

func TestConfigurationMigrateCommand(t *testing.T) {
	box := newSandbox(t)
	if err := os.MkdirAll(filepath.Dir(box.configurationFile()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(box.configurationFile(), []byte("PORT=9000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check := run("1.0.0", "config", "migrate", "--check")
	if check.code != 0 || !strings.Contains(check.output, "pending migration 1") {
		t.Fatalf("migrate --check = %+v", check)
	}
	if content, _ := os.ReadFile(box.configurationFile()); string(content) != "PORT=9000\n" {
		t.Fatalf("migrate --check changed the file: %q", content)
	}
	migrated := run("1.0.0", "config", "migrate")
	if migrated.code != 0 || !strings.Contains(migrated.output, "migrated") {
		t.Fatalf("migrate = %+v", migrated)
	}
	content, _ := os.ReadFile(box.configurationFile())
	if string(content) != "LIFECYCLE_SAMPLE_CONFIGURATION_VERSION=1\nLIFECYCLE_SAMPLE_PORT=9000\n" {
		t.Errorf("file = %q", content)
	}
	if again := run("1.0.0", "config", "migrate"); again.code != 0 || !strings.Contains(again.output, "is current") {
		t.Errorf("second migrate = %+v", again)
	}
}

func TestConfigurationInitAndUnset(t *testing.T) {
	box := newSandbox(t)
	if got := run("1.0.0", "config", "init"); got.code != 0 {
		t.Fatalf("config init = %+v", got)
	}
	content, _ := os.ReadFile(box.configurationFile())
	if !strings.Contains(string(content), "LIFECYCLE_SAMPLE_CONFIGURATION_VERSION=1\n# LIFECYCLE_SAMPLE_PORT=8080\n") {
		t.Errorf("template = %q", content)
	}
	if got := run("1.0.0", "config", "init"); got.code == 0 {
		t.Errorf("second config init = %+v, want refusal", got)
	}
	if got := run("1.0.0", "config", "set", "PORT", "9001"); got.code != 0 {
		t.Fatalf("config set = %+v", got)
	}
	if got := run("1.0.0", "config", "unset", "PORT"); got.code != 0 || !strings.Contains(got.output, "reset to default (8080)") {
		t.Errorf("config unset = %+v", got)
	}
}

func TestDaemonStartStatusStop(t *testing.T) {
	newSandbox(t)
	t.Setenv(programVariable, "1")
	t.Setenv(versionVariable, "1.0.0")
	t.Setenv(samplePrefix+"PORT", freePort(t))
	started := run("1.0.0", "daemon", "start")
	if started.code != 0 || !strings.Contains(started.output, "started (pid") {
		t.Fatalf("daemon start = %+v", started)
	}
	defer run("1.0.0", "daemon", "stop")
	status := run("1.0.0", "status")
	if status.code != 0 || !strings.Contains(status.output, "running") || !strings.Contains(status.output, "probe") {
		t.Errorf("status = %+v", status)
	}
	restarted := run("1.0.0", "daemon", "restart")
	if restarted.code != 0 || !strings.Contains(restarted.output, "stopped (pid") || !strings.Contains(restarted.output, "started (pid") {
		t.Errorf("daemon restart = %+v", restarted)
	}
	stopped := run("1.0.0", "daemon", "stop")
	if stopped.code != 0 || !strings.Contains(stopped.output, "stopped (pid") {
		t.Fatalf("daemon stop = %+v", stopped)
	}
	if again := run("1.0.0", "daemon", "status"); again.code != notRunningExitCode {
		t.Errorf("daemon status after stop = %+v", again)
	}
}

// TestUpdateHandsOffToACopy runs update of a Scoop install. Scoop cannot
// replace a running program, so update returns at once and a copy of the
// binary runs the upgrade and writes the update log.
func TestUpdateHandsOffToACopy(t *testing.T) {
	box := newSandbox(t)
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(testBinary)
	if err != nil {
		t.Fatal(err)
	}
	binaryName := packaging.BinaryName(sampleName, runtime.GOOS)
	installDirectory := t.TempDir()
	executable := filepath.Join(installDirectory, binaryName)
	if err := os.WriteFile(executable, content, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := packaging.MarkerPath(executable, sampleName)
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte(packaging.ManagerScoop+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	scoopDirectory := t.TempDir()
	scoopName, scoopScript := "scoop", "#!/bin/sh\necho \"fake scoop $*\"\n"
	if runtime.GOOS == "windows" {
		scoopName, scoopScript = "scoop.cmd", "@echo off\r\necho fake scoop %*\r\n"
	}
	if err := os.WriteFile(filepath.Join(scoopDirectory, scoopName), []byte(scoopScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(box.configurationFile()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(box.configurationFile(), []byte("PORT=9003\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(executable, "update")
	command.Env = append(os.Environ(),
		programVariable+"=1",
		versionVariable+"=1.0.0",
		"PATH="+strings.Join([]string{scoopDirectory, installDirectory, os.Getenv("PATH")}, string(os.PathListSeparator)),
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("update: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "updating in the background") {
		t.Fatalf("update output = %s", output)
	}
	state := filepath.Join(box.home, ".local", "state", sampleName)
	logPath := filepath.Join(state, sampleName+".update.log")
	var log []byte
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		log, _ = os.ReadFile(logPath)
		if strings.Contains(string(log), "is the latest version in the Scoop repository") {
			break
		}
	}
	for _, want := range []string{"fake scoop update", "fake scoop update " + sampleName, "is the latest version in the Scoop repository"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("update log lacks %q:\n%s", want, log)
		}
	}
	if _, err := os.Stat(filepath.Join(state, handoffDirectory, binaryName)); err != nil {
		t.Errorf("update helper missing: %v", err)
	}
	// Wait for the detached helper to release the log handle before TempDir cleanup on Windows.
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if os.Remove(logPath) == nil {
			break
		}
	}
}

func TestUpdateHandoffFlagsComeTogether(t *testing.T) {
	newSandbox(t)
	got := run("1.0.0", "update", "--"+handoffParentFlag, "1")
	if got.code == 0 || !strings.Contains(got.errors, handoffExecutableFlag) {
		t.Errorf("update with one handoff flag = %+v", got)
	}
}

// installTestBinary copies the test binary to a new directory as the
// sample program and returns its path.
func installTestBinary(t *testing.T) string {
	t.Helper()
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(testBinary)
	if err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), packaging.BinaryName(sampleName, runtime.GOOS))
	if err := os.WriteFile(executable, content, 0o755); err != nil {
		t.Fatal(err)
	}
	return executable
}

// releasesServer serves release v1.1.0 of the sample program: the test
// binary in an archive, with its checksum.
func releasesServer(t *testing.T) *httptest.Server {
	t.Helper()
	testBinary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(testBinary)
	if err != nil {
		t.Fatal(err)
	}
	binaryName := packaging.BinaryName(sampleName, runtime.GOOS)
	assetName := packaging.AssetName(sampleName, runtime.GOOS, runtime.GOARCH)
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	entry, err := writer.Create(binaryName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archive.Bytes())
	checksums := hex.EncodeToString(sum[:]) + "  dist/" + assetName + "\n"
	var server *httptest.Server
	server = httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/repos/TheSlopMachine/" + sampleName + "/releases/latest":
			fmt.Fprintf(writer, `{"tag_name":"v1.1.0","assets":[{"name":%q,"browser_download_url":%q},{"name":"checksums.txt","browser_download_url":%q}]}`,
				assetName, server.URL+"/archive", server.URL+"/checksums")
		case "/archive":
			_, _ = writer.Write(archive.Bytes())
		case "/checksums":
			_, _ = writer.Write([]byte(checksums))
		default:
			http.NotFound(writer, request)
		}
	}))
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func TestUpdateReplacesBinary(t *testing.T) {
	box := newSandbox(t)
	executable := installTestBinary(t)
	binaryName := filepath.Base(executable)
	server := releasesServer(t)
	if err := os.MkdirAll(filepath.Dir(box.configurationFile()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(box.configurationFile(), []byte("PORT=9002\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(executable, "update")
	command.Env = append(os.Environ(),
		programVariable+"=1",
		versionVariable+"=1.0.0",
		stagedVersionVariable+"=1.1.0",
		releasesVariable+"="+server.URL,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("update: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "updated 1.0 -> 1.1\n") {
		t.Errorf("update output = %s", output)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(executable), strings.Replace(binaryName, sampleName, sampleName+".prev", 1))); err != nil {
		t.Errorf("previous binary missing: %v", err)
	}
	migrated, _ := os.ReadFile(box.configurationFile())
	if !strings.Contains(string(migrated), "LIFECYCLE_SAMPLE_PORT=9002") {
		t.Errorf("configuration after update = %q", migrated)
	}
}

func TestMinimalCLIAndRootInvariants(t *testing.T) {
	newSandbox(t)
	app := New(sampleName).
		Build(Build{Version: "1.0.0"}).
		Summary("minimal cli")

	var ranRoot bool
	app.Root(func(command *cobra.Command) {
		command.Use = sampleName + " [NAME]"
		command.Args = cobra.MaximumNArgs(1)
		command.RunE = Action(func(_ context.Context, current *Context, arguments []string) error {
			ranRoot = true
			if current.Configuration != nil {
				t.Errorf("expected nil Configuration, got %+v", current.Configuration)
			}
			if _, err := current.LockPath(); !errors.Is(err, ErrNoServer) {
				t.Errorf("LockPath without server = %v, want ErrNoServer", err)
			}
			if _, _, err := current.Instance(); !errors.Is(err, ErrNoServer) {
				t.Errorf("Instance without server = %v, want ErrNoServer", err)
			}
			if layout := current.Layout(); layout.Name != sampleName {
				t.Errorf("Layout.Name = %q", layout.Name)
			}
			name := "world"
			if len(arguments) > 0 {
				name = arguments[0]
			}
			fmt.Fprintf(current.Output, "hi %s\n", name)
			return nil
		})
	}).Preparation(PrepareInstallation)

	app.Command(func() *cobra.Command {
		return &cobra.Command{
			Use:   "sub",
			Short: "subcommand",
			RunE: Action(func(_ context.Context, current *Context, _ []string) error {
				fmt.Fprintln(current.Output, current.Build.Version)
				return nil
			}),
		}
	})

	got := runWith(app, "", "Ada")
	if got.code != 0 || !ranRoot || got.output != "hi Ada\n" {
		t.Fatalf("root = %+v, ranRoot=%v", got, ranRoot)
	}
	sub := runWith(app, "", "sub")
	if sub.code != 0 || sub.output != "1.0\n" {
		t.Fatalf("sub = %+v", sub)
	}
	help := runWith(app, "", "--help")
	if help.code != 0 {
		t.Fatalf("help = %+v", help)
	}
	for _, absent := range []string{"serve", "daemon", "status", "config", "update"} {
		if strings.Contains(help.output, "\n  "+absent+" ") {
			t.Errorf("minimal CLI help includes %q:\n%s", absent, help.output)
		}
	}

	badRoot := New(sampleName)
	badRoot.Root(func(command *cobra.Command) {
		command.Use = "wrong-name"
	})
	if res := runWith(badRoot, ""); res.code == 0 || !strings.Contains(res.errors, "wrong-name") {
		t.Errorf("bad root Use = %+v", res)
	}
}

func TestCLIWithConfigurationHasNoServerHints(t *testing.T) {
	newSandbox(t)
	settings := configuration.NewSchema()
	configuration.Add(settings, configuration.Text("GREETING", "Hello"))
	app := New(sampleName).Build(Build{Version: "1.0.0"})
	app.Configure(settings)

	help := runWith(app, "", "config", "--help")
	if help.code != 0 || strings.Contains(help.output, "restart of the server") {
		t.Errorf("CLI config --help = %+v", help)
	}
	set := runWith(app, "", "config", "set", "GREETING", "Hi")
	if set.code != 0 || set.output != "LIFECYCLE_SAMPLE_GREETING=Hi\n" || set.errors != "" {
		t.Errorf("CLI config set = %+v", set)
	}
}

func TestInteractiveConfigurationMenu(t *testing.T) {
	newSandbox(t)
	settings := configuration.NewSchema()
	configuration.Add(settings, configuration.Choice("MODE", "fast", []string{"fast", "safe"}, configuration.Description("menu.mode")))
	configuration.Add(settings, configuration.Text("TOKEN", "", configuration.Secret(), configuration.Optional(), configuration.Description("menu.token")))
	configuration.Add(settings, configuration.Text("ENV_ONLY", "", configuration.EnvironmentOnly(), configuration.Optional(), configuration.Description("menu.env")))

	app := New(sampleName).
		Build(Build{Version: "1.0.0"}).
		Text(text.Catalog{
			text.English: {
				"menu.mode":  "execution mode",
				"menu.token": "api token",
				"menu.env":   "env override",
			},
		})
	app.Configure(settings)

	previousTerminal := isInputTerminal
	previousReadPassword := readPassword
	isInputTerminal = func(any) bool { return true }
	var promptedSecrets []string
	readPassword = func(_ *Context, prompt string) (string, error) {
		promptedSecrets = append(promptedSecrets, prompt)
		return "super-secret-value", nil
	}
	t.Cleanup(func() {
		isInputTerminal = previousTerminal
		readPassword = previousReadPassword
	})

	// Pick item 1 (MODE) -> set to "safe", then pick item 2 (TOKEN secret), then empty line to exit.
	got := runWith(app, "1\nsafe\n2\n\n", "config")
	if got.code != 0 {
		t.Fatalf("interactive config = %+v", got)
	}
	for _, want := range []string{
		"1  LIFECYCLE_SAMPLE_MODE",
		"execution mode",
		"2  LIFECYCLE_SAMPLE_TOKEN",
		"-  LIFECYCLE_SAMPLE_ENV_ONLY",
		"fast/safe",
		"LIFECYCLE_SAMPLE_MODE=safe",
		"LIFECYCLE_SAMPLE_TOKEN=********",
	} {
		if !strings.Contains(got.output, want) {
			t.Errorf("interactive output lacks %q:\n%s", want, got.output)
		}
	}
	if strings.Contains(got.output, "super-secret-value") {
		t.Errorf("interactive output leaked secret:\n%s", got.output)
	}
	if len(promptedSecrets) != 1 {
		t.Errorf("readPassword calls = %d, want 1", len(promptedSecrets))
	}
	// Item 3 should be rejected because ENV_ONLY is unnumbered/read-only.
	invalidChoice := runWith(app, "3\n\n", "config")
	if invalidChoice.code != 0 || !strings.Contains(invalidChoice.output, "no such item") {
		t.Errorf("selecting env-only item = %+v", invalidChoice)
	}
}

func TestCLIUpdateReplacesBinaryWithoutConfigOrServer(t *testing.T) {
	newSandbox(t)
	executable := installTestBinary(t)
	server := releasesServer(t)

	help := runWith(cliUpdateProgram("1.0.0"), "", "update", "--help")
	if help.code != 0 || strings.Contains(help.output, "daemon") || strings.Contains(help.output, "configuration file") {
		t.Errorf("CLI update --help = %+v", help)
	}

	command := exec.Command(executable, "update")
	command.Env = append(os.Environ(),
		programVariable+"=1",
		programKindVariable+"=cli-update",
		versionVariable+"=1.0.0",
		stagedVersionVariable+"=1.1.0",
		releasesVariable+"="+server.URL,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("cli update: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "updated 1.0 -> 1.1\n") {
		t.Errorf("cli update output = %s", output)
	}
}

func TestForegroundServerWithoutDaemon(t *testing.T) {
	newSandbox(t)
	app := New(sampleName).
		Build(Build{Version: "1.0.0"}).
		Group("extra", "Extra:")
	app.Serve(func(ctx context.Context, run Run) error {
		return run.Ready("127.0.0.1:0")
	})
	app.Update("TheSlopMachine/" + sampleName)
	app.Command(func() *cobra.Command {
		return &cobra.Command{Use: "ping", Short: "ping"}
	}).Group("extra")

	help := runWith(app, "", "--help")
	if help.code != 0 {
		t.Fatalf("help = %+v", help)
	}
	for _, present := range []string{"serve", "status", "update", "Extra:", "ping"} {
		if !strings.Contains(help.output, present) {
			t.Errorf("help lacks %q:\n%s", present, help.output)
		}
	}
	if strings.Contains(help.output, "\n  daemon ") {
		t.Errorf("foreground-only server help includes daemon:\n%s", help.output)
	}
	status := runWith(app, "", "status")
	if status.code != notRunningExitCode {
		t.Errorf("status = %+v, want exit %d", status, notRunningExitCode)
	}
}

func TestUseFeatureBundle(t *testing.T) {
	newSandbox(t)
	withGreeting := func(program *Program) {
		program.Command(func() *cobra.Command {
			return &cobra.Command{
				Use:   "wave",
				Short: "wave",
				RunE: Action(func(_ context.Context, current *Context, _ []string) error {
					fmt.Fprintln(current.Output, "waved")
					return nil
				}),
			}
		}).Group(GroupRun)
	}
	app := New(sampleName).Build(Build{Version: "1.0.0"}).Use(withGreeting)
	got := runWith(app, "", "wave")
	if got.code != 0 || got.output != "waved\n" {
		t.Errorf("Use feature = %+v", got)
	}
}
