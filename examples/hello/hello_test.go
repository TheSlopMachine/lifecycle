package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/lifecycletest"
)

func TestMigrations(t *testing.T) {
	lifecycletest.Migrations(t, program(), "testdata/configuration")
}

func TestGreetReadsMigratedFile(t *testing.T) {
	sandbox := lifecycletest.NewSandbox(t, "hello")
	path := sandbox.ConfigurationFile("hello", directories.ProfileDevelopment)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("MESSAGE=Hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := lifecycletest.Run(t, program(), "greet", "Ada")
	if result.Code != 0 || result.Output != "Hi, Ada\n" {
		t.Fatalf("greet = %+v", result)
	}
	if !strings.Contains(result.Errors, "migrated") {
		t.Errorf("errors = %q, want the migration notice", result.Errors)
	}
	content, _ := os.ReadFile(path)
	if string(content) != "HELLO_CONFIGURATION_VERSION=2\nHELLO_GREETING=Hi\n" {
		t.Errorf("file = %q", content)
	}
}

func TestConfigurationCommands(t *testing.T) {
	lifecycletest.NewSandbox(t, "hello")
	if result := lifecycletest.Run(t, program(), "config", "set", "port", "9191"); result.Code != 0 || result.Output != "HELLO_PORT=9191\n" {
		t.Fatalf("config set = %+v", result)
	}
	if result := lifecycletest.Run(t, program(), "config", "get", "HELLO_PORT"); result.Code != 0 || result.Output != "9191\n" {
		t.Fatalf("config get = %+v", result)
	}
	if result := lifecycletest.Run(t, program(), "config", "set", "port", "http"); result.Code == 0 {
		t.Fatalf("config set of an invalid port = %+v", result)
	}
	result := lifecycletest.Run(t, program(), "config", "list")
	if result.Code != 0 || !strings.Contains(result.Output, "HELLO_PORT") || !strings.Contains(result.Output, "listen port") {
		t.Fatalf("config list = %+v", result)
	}
}

func TestVersionShowsDevelopmentBuild(t *testing.T) {
	lifecycletest.NewSandbox(t, "hello")
	result := lifecycletest.Run(t, program(), "version")
	if result.Code != 0 || !strings.HasPrefix(result.Output, "hello version dev\n") || !strings.Contains(result.Output, "development build") {
		t.Fatalf("version = %+v", result)
	}
}

func TestStatusOfStoppedServer(t *testing.T) {
	lifecycletest.NewSandbox(t, "hello")
	result := lifecycletest.Run(t, program(), "status")
	if result.Code != 3 || !strings.Contains(result.Output, "stopped") {
		t.Fatalf("status = %+v", result)
	}
}
