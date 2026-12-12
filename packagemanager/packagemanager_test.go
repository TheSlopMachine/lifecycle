package packagemanager

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/TheSlopMachine/lifecycle/packaging"
)

var router = Program{Name: "llm-router", HomebrewTap: "theslopmachine/packages"}

func lookPathOf(installed ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		for _, candidate := range installed {
			if candidate == name {
				return "/usr/bin/" + name, nil
			}
		}
		return "", exec.ErrNotFound
	}
}

func TestNamedKnowsEveryMarker(t *testing.T) {
	cases := []struct {
		marker, line               string
		privileged, replacesActive bool
	}{
		{"Scoop", "scoop update && scoop update llm-router", false, false},
		{"Homebrew", "brew upgrade theslopmachine/packages/llm-router", false, true},
		{"APT", "apt-get update && apt-get install -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold --only-upgrade llm-router", true, true},
		{"APK", "apk update && apk upgrade llm-router", true, true},
		{"pkg", "pkg update && pkg upgrade -y llm-router", true, true},
	}
	for _, testCase := range cases {
		manager, err := Named(testCase.marker, router, lookPathOf())
		if err != nil {
			t.Fatalf("Named(%q): %v", testCase.marker, err)
		}
		if manager.Name != testCase.marker || manager.CommandLine() != testCase.line ||
			manager.Privileged != testCase.privileged || manager.ReplacesRunning != testCase.replacesActive {
			t.Errorf("Named(%q) = %+v, want line %q", testCase.marker, manager, testCase.line)
		}
	}
}

func TestNamedCoversThePackagingContract(t *testing.T) {
	for _, name := range packaging.Managers {
		if _, err := Named(name, router, lookPathOf("dnf")); err != nil {
			t.Errorf("Named(%q): %v", name, err)
		}
	}
}

func TestNamedNixHasNoCommands(t *testing.T) {
	manager, err := Named("Nix", router, lookPathOf())
	if err != nil || len(manager.Commands) != 0 {
		t.Errorf("Named(Nix) = %+v, %v, want no commands", manager, err)
	}
}

func TestNamedPicksDnfBeforeZypper(t *testing.T) {
	manager, err := Named("DNF or Zypper", router, lookPathOf("zypper", "dnf"))
	if err != nil || manager.CommandLine() != "dnf upgrade -y --refresh llm-router" {
		t.Errorf("with both = %+v, %v, want dnf", manager, err)
	}
	manager, err = Named("DNF or Zypper", router, lookPathOf("zypper"))
	if err != nil || manager.CommandLine() != "zypper --non-interactive refresh && zypper --non-interactive update llm-router" {
		t.Errorf("with zypper only = %+v, %v, want zypper", manager, err)
	}
	if _, err := Named("DNF or Zypper", router, lookPathOf()); err == nil {
		t.Error("Named without dnf and zypper succeeded")
	}
}

func TestNamedRejectsUnknownMarker(t *testing.T) {
	if _, err := Named("Chocolatey", router, lookPathOf()); !errors.Is(err, ErrUnknownManager) {
		t.Errorf("Named(Chocolatey) = %v, want ErrUnknownManager", err)
	}
}

func TestNamedHomebrewWithoutTapHasNoCommands(t *testing.T) {
	manager, err := Named("Homebrew", Program{Name: "hello"}, lookPathOf())
	if err != nil || manager.Name != packaging.ManagerHomebrew || len(manager.Commands) != 0 || !manager.MovesBinary {
		t.Errorf("Named(Homebrew) without a tap = %+v, %v, want Homebrew with no commands", manager, err)
	}
}

func TestInstalledBy(t *testing.T) {
	root := t.TempDir()
	executable := filepath.Join(root, "bin", "llm-router")
	if manager, err := InstalledBy(executable, router); err != nil || manager != nil {
		t.Errorf("without a marker = %+v, %v", manager, err)
	}
	marker := packaging.MarkerPath(executable, "llm-router")
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("APK\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if manager, err := InstalledBy(executable, router); err != nil || manager == nil || manager.Name != "APK" {
		t.Errorf("with APK = %+v, %v", manager, err)
	}
	if err := os.WriteFile(marker, []byte("Chocolatey\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstalledBy(executable, router); !errors.Is(err, ErrUnknownManager) {
		t.Errorf("unknown marker = %v, want ErrUnknownManager", err)
	}
}

func TestUpgradeRunsCommandsInOrderBehindElevation(t *testing.T) {
	manager := Manager{Commands: [][]string{{"apt-get", "update"}, {"apt-get", "install", "llm-router"}}}
	var ran [][]string
	err := manager.upgrade(context.Background(), []string{"sudo"}, func(_ context.Context, command []string) error {
		ran = append(ran, command)
		return nil
	})
	want := [][]string{{"sudo", "apt-get", "update"}, {"sudo", "apt-get", "install", "llm-router"}}
	if err != nil || !reflect.DeepEqual(ran, want) {
		t.Errorf("ran %v, %v, want %v", ran, err, want)
	}
}

func TestUpgradePassesTheEnvironment(t *testing.T) {
	manager, err := Named("APT", router, lookPathOf())
	if err != nil {
		t.Fatal(err)
	}
	environment := []string{"env", "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_SUSPEND=1", "apt-get", "update"}
	// Root runs without elevation and still needs the environment.
	for _, elevation := range [][]string{{"sudo"}, nil} {
		var ran [][]string
		if err := manager.upgrade(context.Background(), elevation, func(_ context.Context, command []string) error {
			ran = append(ran, command)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		want := slices.Concat(elevation, environment)
		if len(ran) != 2 || !reflect.DeepEqual(ran[0], want) {
			t.Errorf("elevation %v: ran %v, want first %v", elevation, ran, want)
		}
	}
}

func TestOnlyVersionedManagersMoveTheBinary(t *testing.T) {
	for _, name := range packaging.Managers {
		manager, err := Named(name, router, lookPathOf("dnf"))
		if err != nil {
			t.Fatal(err)
		}
		moves := name == packaging.ManagerScoop || name == packaging.ManagerHomebrew || name == packaging.ManagerNix
		if manager.MovesBinary != moves {
			t.Errorf("%s MovesBinary = %v, want %v", name, manager.MovesBinary, moves)
		}
	}
}

func TestUpgradeStopsAtFirstFailure(t *testing.T) {
	manager := Manager{Commands: [][]string{{"first"}, {"second"}}}
	failure := errors.New("exit status 100")
	calls := 0
	err := manager.upgrade(context.Background(), nil, func(context.Context, []string) error {
		calls++
		return failure
	})
	if !errors.Is(err, failure) || calls != 1 {
		t.Errorf("upgrade = %v after %d calls, want the failure after 1", err, calls)
	}
}
