//go:build !windows

package process

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// replaceStageVariable tells the test binary which stage of
// TestReplaceKeepsThePid it runs.
const replaceStageVariable = "LIFECYCLE_PROCESS_REPLACE_STAGE"

func TestMain(m *testing.M) {
	switch os.Getenv(replaceStageVariable) {
	case "replace":
		// The arguments and the environment carry over to the new image.
		err := os.Setenv(replaceStageVariable, "replaced")
		executable := ""
		if err == nil {
			executable, err = os.Executable()
		}
		if err == nil {
			err = Replace(executable)
		}
		fmt.Fprint(os.Stderr, "Replace returned: ", err)
		os.Exit(2)
	case "replaced":
		os.Stdout.WriteString(strconv.Itoa(os.Getpid()))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestReplaceKeepsThePid(t *testing.T) {
	var output strings.Builder
	child := exec.Command(os.Args[0], "-test.run=^$")
	child.Env = append(os.Environ(), replaceStageVariable+"=replace")
	child.Stdout = &output
	child.Stderr = &output
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("child: %v: %s", err, output.String())
	}
	if want := strconv.Itoa(child.Process.Pid); output.String() != want {
		t.Errorf("replaced image printed %q, want pid %s", output.String(), want)
	}
}
