package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createFiles(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, path := range paths {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name        string
		goos        string
		files       []string
		kind        Kind
		err         error
		declarative bool
	}{
		{name: "nothing", goos: "linux", err: ErrNoService},
		{name: "windows", goos: "windows", err: ErrNoService},
		{name: "systemd", goos: "linux", files: []string{"usr/lib/systemd/system/llm-router.service", "run/systemd/system/x"}, kind: KindSystemd},
		{name: "nixos", goos: "linux", files: []string{"etc/systemd/system/llm-router.service", "run/systemd/system/x", "etc/NIXOS"}, kind: KindSystemd, declarative: true},
		{name: "systemd not running", goos: "linux", files: []string{"usr/lib/systemd/system/llm-router.service"}, err: ErrManagerNotRunning},
		{name: "openrc", goos: "linux", files: []string{"etc/init.d/llm-router", "run/openrc/softlevel"}, kind: KindOpenRC},
		{name: "openrc not running", goos: "linux", files: []string{"etc/init.d/llm-router"}, err: ErrManagerNotRunning},
		{name: "freebsd", goos: "freebsd", files: []string{"usr/local/etc/rc.d/llm_router"}, kind: KindRC},
		{name: "freebsd without service", goos: "freebsd", err: ErrNoService},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			createFiles(t, root, test.files...)
			found, err := Detect(Request{Name: "llm-router", Root: root, OperatingSystem: test.goos})
			if test.err != nil {
				if !errors.Is(err, test.err) {
					t.Fatalf("Detect error = %v, want %v", err, test.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			_, declarative := found.(nixos)
			if found.Kind() != test.kind || declarative != test.declarative {
				t.Errorf("supervisor = %s declarative %t, want %s declarative %t", found.Kind(), declarative, test.kind, test.declarative)
			}
		})
	}
}

type recorder struct {
	commands []string
}

func (tools *recorder) run(name string, arguments ...string) error {
	tools.commands = append(tools.commands, commandLine(name, arguments))
	return nil
}

func (tools *recorder) succeeds(name string, arguments ...string) (bool, error) {
	tools.commands = append(tools.commands, commandLine(name, arguments))
	return true, nil
}

func TestCommands(t *testing.T) {
	want := map[Kind][]string{
		KindSystemd: {
			"systemctl start llm-router.service",
			"systemctl stop llm-router.service",
			"systemctl restart llm-router.service",
			"systemctl enable llm-router.service",
			"systemctl disable llm-router.service",
			"systemctl is-active --quiet llm-router.service",
		},
		KindOpenRC: {
			"rc-service llm-router start",
			"rc-service llm-router stop",
			"rc-service llm-router restart",
			"rc-update add llm-router default",
			"rc-update del llm-router default",
			"rc-service --quiet llm-router status",
		},
		KindRC: {
			"service llm_router onestart",
			"service llm_router onestop",
			"service llm_router onerestart",
			"service llm_router enable",
			"service llm_router disable",
			"service llm_router onestatus",
		},
	}
	for kind, expected := range want {
		tools := &recorder{}
		var service Supervisor
		switch kind {
		case KindSystemd:
			service = newSystemd("llm-router", tools)
		case KindOpenRC:
			service = newOpenRC("llm-router", t.TempDir(), tools)
		case KindRC:
			service = newRC("llm-router", tools)
		}
		for _, step := range []func() error{service.Start, service.Stop, service.Restart, service.Enable, service.Disable} {
			if err := step(); err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
		}
		if _, err := service.Active(); err != nil {
			t.Fatalf("%s: Active: %v", kind, err)
		}
		if strings.Join(tools.commands, "\n") != strings.Join(expected, "\n") {
			t.Errorf("%s commands:\n%s\nwant:\n%s", kind, strings.Join(tools.commands, "\n"), strings.Join(expected, "\n"))
		}
	}
}

func TestOpenRCEnabledReadsRunlevel(t *testing.T) {
	root := t.TempDir()
	service := newOpenRC("llm-router", root, &recorder{})
	if enabled, err := service.Enabled(); err != nil || enabled {
		t.Errorf("Enabled without runlevel link = %v, %v", enabled, err)
	}
	createFiles(t, root, "etc/runlevels/default/llm-router")
	if enabled, err := service.Enabled(); err != nil || !enabled {
		t.Errorf("Enabled with runlevel link = %v, %v", enabled, err)
	}
}

func TestDeclarativeRefusesBootChanges(t *testing.T) {
	tools := &recorder{}
	service := nixos{Supervisor: newSystemd("llm-router", tools)}
	if err := service.Enable(); !errors.Is(err, ErrDeclarative) {
		t.Errorf("Enable error = %v, want ErrDeclarative", err)
	}
	if err := service.Disable(); !errors.Is(err, ErrDeclarative) {
		t.Errorf("Disable error = %v, want ErrDeclarative", err)
	}
	if err := service.Start(); err != nil {
		t.Errorf("Start: %v", err)
	}
	if len(tools.commands) != 1 {
		t.Errorf("commands = %v, want only the start", tools.commands)
	}
}
