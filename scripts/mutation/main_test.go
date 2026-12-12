package main

import (
	"reflect"
	"testing"
)

func TestBuildArgumentsDefaults(t *testing.T) {
	for _, key := range []string{
		"MUTATION_PACKAGES", "MUTATION_DIFF", "MUTATION_DRY_RUN", "MUTATION_TEST_SELECTION",
		"MUTATION_THRESHOLD", "MUTATION_STATUSES", "MUTATION_DIFF_STATUSES", "MUTATION_MUTANT", "MUTATION_OUTPUT",
	} {
		t.Setenv(key, "")
	}
	arguments := buildArguments(defaultMutationPackages)
	want := append([]string{"unleash"}, defaultMutationPackages...)
	if !reflect.DeepEqual(arguments, want) {
		t.Fatalf("arguments = %v, want %v", arguments, want)
	}
}

func TestBuildArgumentsFlagsAndScopedPackages(t *testing.T) {
	t.Setenv("MUTATION_DIFF", "HEAD~1")
	t.Setenv("MUTATION_DRY_RUN", "true")
	t.Setenv("MUTATION_TEST_SELECTION", "1")
	t.Setenv("MUTATION_THRESHOLD", "80")
	t.Setenv("MUTATION_STATUSES", "l")
	t.Setenv("MUTATION_DIFF_STATUSES", "l")
	t.Setenv("MUTATION_MUTANT", "deadbeef")
	t.Setenv("MUTATION_OUTPUT", "report.json")

	arguments := buildArguments([]string{"./configuration", "./version"})
	want := []string{
		"unleash",
		"--diff", "HEAD~1",
		"--dry-run",
		"--test-selection",
		"--threshold-efficacy", "80",
		"--output-statuses", "l",
		"--output-diff-statuses", "l",
		"--mutant", "deadbeef",
		"--output", "report.json",
		"./configuration", "./version",
	}
	if !reflect.DeepEqual(arguments, want) {
		t.Fatalf("arguments = %v, want %v", arguments, want)
	}
}

func TestFilterDiffFilesToPackagesSkipsNonMutatableFiles(t *testing.T) {
	files := []string{
		"examples/hello/main.go",
		"examples/greet/main.go",
		"lifecycletest/lifecycletest.go",
		"scripts/mutation/main.go",
		"text/framework_en.go",
		"text/framework_ru.go",
		"version/version_test.go",
	}
	if got := filterDiffFilesToPackages(files, nil); len(got) != 0 {
		t.Fatalf("expected empty package list, got %v", got)
	}
}

func TestFilterDiffFilesToPackagesSelectsChangedPackages(t *testing.T) {
	files := []string{
		"program.go",
		"configuration/document.go",
		"configuration/document_test.go",
		"text/text.go",
		"text/framework_en.go",
		"scripts/mutation/main.go",
	}
	got := filterDiffFilesToPackages(files, nil)
	want := []string{".", "./configuration", "./text"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("packages = %v, want %v", got, want)
	}
}

func TestFilterDiffFilesToPackagesIntersectsExplicitPackages(t *testing.T) {
	files := []string{"configuration/document.go"}
	if got := filterDiffFilesToPackages(files, []string{"./version"}); len(got) != 0 {
		t.Fatalf("expected empty intersection, got %v", got)
	}
	for _, explicit := range [][]string{{"./configuration/..."}, {"./..."}} {
		got := filterDiffFilesToPackages(files, explicit)
		want := []string{"./configuration"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("explicit %v -> packages = %v, want %v", explicit, got, want)
		}
	}
	if got := filterDiffFilesToPackages([]string{"program.go"}, []string{"."}); !reflect.DeepEqual(got, []string{"."}) {
		t.Fatalf("root explicit -> packages = %v, want [.]", got)
	}
}
