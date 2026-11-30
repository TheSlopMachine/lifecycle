package configuration

import (
	"errors"
	"strings"
	"testing"
)

var sampleMigrations = []Migration{
	{Version: 1, Summary: "Drop legacy keys", Steps: []Step{Remove("WEB_PORT"), Remove("NO_AUTH")}},
	{Version: 2, Summary: "Prefix every key", Steps: []Step{AddPrefix()}},
	{Version: 3, Summary: "Lower-case the log level", Steps: []Step{Rewrite("HELLO_LOG_LEVEL", func(value string) (string, error) {
		return strings.ToLower(value), nil
	})}},
}

func TestMigrateFromVersionZero(t *testing.T) {
	document := parse("# mine\nPORT=9090\nWEB_PORT=1\nLOG_LEVEL=DEBUG\nNO_AUTH=1\n")
	report, err := Migrate(document, sampleMigrations)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if report.From != 0 || report.To != 3 || len(report.Applied) != 3 || !report.Changed() {
		t.Errorf("report = %+v", report)
	}
	want := "# mine\nHELLO_CONFIGURATION_VERSION=3\nHELLO_PORT=9090\nHELLO_LOG_LEVEL=debug\n"
	if got := string(document.Bytes()); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestMigrateFromMiddleVersion(t *testing.T) {
	document := parse("HELLO_CONFIGURATION_VERSION=2\nHELLO_LOG_LEVEL=WARN\nWEB_PORT=5\n")
	report, err := Migrate(document, sampleMigrations)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if report.From != 2 || len(report.Applied) != 1 {
		t.Errorf("report = %+v", report)
	}
	if got, want := string(document.Bytes()), "HELLO_CONFIGURATION_VERSION=3\nHELLO_LOG_LEVEL=warn\nWEB_PORT=5\n"; got != want {
		t.Errorf("content = %q, want %q: version 2 files skip the removal", got, want)
	}
}

func TestMigrateCurrentChangesNothing(t *testing.T) {
	document := parse("HELLO_CONFIGURATION_VERSION=3\nHELLO_PORT=1\n")
	report, err := Migrate(document, sampleMigrations)
	if err != nil || report.Changed() {
		t.Errorf("Migrate = %+v, %v", report, err)
	}
}

func TestMigrateRefusesNewerFile(t *testing.T) {
	document := parse("HELLO_CONFIGURATION_VERSION=4\n")
	if _, err := Migrate(document, sampleMigrations); !errors.Is(err, ErrNewerVersion) {
		t.Errorf("Migrate = %v, want ErrNewerVersion", err)
	}
}

func TestMigrateFailureLeavesDocument(t *testing.T) {
	content := "PORT=1\nHELLO_PORT=2\n"
	document := parse(content)
	_, err := Migrate(document, sampleMigrations)
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("Migrate = %v, want *ConflictError", err)
	}
	if got := string(document.Bytes()); got != content {
		t.Errorf("content = %q, want it unchanged", got)
	}
}

func TestValidateMigrations(t *testing.T) {
	if err := ValidateMigrations(sampleMigrations); err != nil {
		t.Errorf("valid list: %v", err)
	}
	broken := [][]Migration{
		{{Version: 2, Summary: "gap", Steps: []Step{AddPrefix()}}},
		{{Version: 1, Summary: "", Steps: []Step{AddPrefix()}}},
		{{Version: 1, Summary: "empty"}},
	}
	for _, migrations := range broken {
		if err := ValidateMigrations(migrations); err == nil {
			t.Errorf("ValidateMigrations(%+v) succeeded", migrations)
		}
	}
}

func TestLegacyNamesFollowChains(t *testing.T) {
	schema := NewSchema()
	Add(schema, Port("PORT", 8080))
	Add(schema, Text("LISTEN", "x"))
	migrations := []Migration{
		{Version: 1, Summary: "prefix", Steps: []Step{AddPrefix()}},
		{Version: 2, Summary: "rename", Steps: []Step{Rename("HELLO_HOST", "HELLO_LISTEN")}},
		{Version: 3, Summary: "rename", Steps: []Step{Rename("HELLO_OLD", "HELLO_PORT")}},
	}
	legacy := legacyNames(migrations, "HELLO_", schema)
	if legacy["PORT"] != "HELLO_PORT" || legacy["HELLO_HOST"] != "HELLO_LISTEN" || legacy["HELLO_OLD"] != "HELLO_PORT" {
		t.Errorf("legacy = %v", legacy)
	}
}
