package lifecycle

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle/directories"
	"github.com/TheSlopMachine/lifecycle/process"
	"github.com/TheSlopMachine/lifecycle/text"
)

// The hidden flags of an update that continues from a copy of the binary.
const (
	handoffParentFlag     = "handoff-parent"
	handoffExecutableFlag = "handoff-executable"
)

// handoffDirectory holds the copy of the binary, in the state directory.
const handoffDirectory = "update-helper"

// handoffExitTimeout bounds the wait of the copy for the update command that
// started it.
const handoffExitTimeout = time.Minute

// handoff describes an update that runs from a copy of the binary: the
// process that started it and the installed binary it updates. The zero
// value is an update that runs in place.
type handoff struct {
	parent     int
	executable string
}

func addHandoffFlags(command *cobra.Command, relocated *handoff) {
	flags := command.Flags()
	flags.IntVar(&relocated.parent, handoffParentFlag, 0, "")
	flags.StringVar(&relocated.executable, handoffExecutableFlag, "", "")
	_ = flags.MarkHidden(handoffParentFlag)
	_ = flags.MarkHidden(handoffExecutableFlag)
	command.MarkFlagsRequiredTogether(handoffParentFlag, handoffExecutableFlag)
}

// installedExecutable returns the binary a relocated update acts on, or
// empty when the command runs in place.
func installedExecutable(command *cobra.Command) string {
	if flag := command.Flags().Lookup(handoffExecutableFlag); flag != nil {
		return flag.Value.String()
	}
	return ""
}

// handOff continues the update from a copy of the binary and returns. A
// package manager that cannot replace a running program, Scoop, also sees
// the update command as one. The copy runs detached with a hidden console,
// so it opens no window and survives a closed terminal. Its output goes to
// the update log. A requested update already writes that log, so the copy
// adds to it and records the result.
func handOff(current *Context, requested bool) error {
	state, err := current.Layout().Directory(directories.State)
	if err != nil {
		return err
	}
	helper := filepath.Join(state, handoffDirectory, filepath.Base(current.Installation.Executable))
	if err := copyExecutable(current.Installation.Executable, helper); err != nil {
		return text.Wrap(err, "lifecycle.update.handoff_copy", helper)
	}
	logPath, err := updateLogPath(current)
	if err != nil {
		return err
	}
	logMode := os.O_TRUNC
	if requested {
		logMode = os.O_APPEND
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|logMode, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", logPath, err)
	}
	defer logFile.Close()
	arguments := []string{"update",
		"--" + handoffParentFlag, strconv.Itoa(os.Getpid()),
		"--" + handoffExecutableFlag, current.Installation.Executable}
	if requested {
		arguments = append(arguments, "--"+requestedFlag)
	}
	child := exec.Command(helper, arguments...)
	child.Stdout = logFile
	child.Stderr = logFile
	child.SysProcAttr = process.DetachedAttributes()
	if err := child.Start(); err != nil {
		return text.Wrap(err, "lifecycle.update.handoff_start", helper)
	}
	if err := child.Process.Release(); err != nil {
		return fmt.Errorf("release the update helper: %w", err)
	}
	fmt.Fprintln(current.Output, text.T("lifecycle.update.handoff", current.Installation.Manager.Name, logPath))
	return nil
}

// updateLogPath returns the log of an update that runs in the background.
func updateLogPath(current *Context) (string, error) {
	return current.Layout().File(directories.State, current.Program.Name+".update.log")
}

// copyExecutable writes the binary at source to target, replacing it. A
// copy that still runs from an earlier update makes the write fail.
func copyExecutable(source, target string) (err error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = io.Copy(out, in)
	return err
}
