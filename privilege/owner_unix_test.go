//go:build unix

package privilege

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"
)

const ownerTestChildVariable = "LIFECYCLE_OWNER_TEST_FILE"

// The switch cannot be undone, so it runs in a child test process.
func TestRunAsOwnerSwitchesToFileOwner(t *testing.T) {
	account, err := user.Lookup("nobody")
	if err != nil {
		t.Skipf("no user nobody: %v", err)
	}
	if path := os.Getenv(ownerTestChildVariable); path != "" {
		if err := RunAsOwner(path); err != nil {
			t.Fatalf("RunAsOwner: %v", err)
		}
		if uid := strconv.Itoa(os.Geteuid()); uid != account.Uid {
			t.Fatalf("effective uid = %s, want %s", uid, account.Uid)
		}
		if gid := strconv.Itoa(os.Getegid()); gid != account.Gid {
			t.Fatalf("effective gid = %s, want %s", gid, account.Gid)
		}
		if home := os.Getenv("HOME"); home != account.HomeDir {
			t.Fatalf("HOME = %q, want %q", home, account.HomeDir)
		}
		return
	}
	if !IsRoot() {
		t.Skip("needs root")
	}
	uid, _ := strconv.Atoi(account.Uid)
	gid, _ := strconv.Atoi(account.Gid)
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(path, uid, gid); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestRunAsOwnerSwitchesToFileOwner$")
	child.Env = append(os.Environ(), ownerTestChildVariable+"="+path)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, output)
	}
}

func TestCommandAsOwnerRunsAsFileOwner(t *testing.T) {
	if !IsRoot() {
		t.Skip("needs root")
	}
	account, err := user.Lookup("nobody")
	if err != nil {
		t.Skipf("no user nobody: %v", err)
	}
	uid, _ := strconv.Atoi(account.Uid)
	gid, _ := strconv.Atoi(account.Gid)
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(path, uid, gid); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("sh", "-c", `echo "$(id -u) $(id -g) $HOME"`)
	if err := CommandAsOwner(command, path); err != nil {
		t.Fatalf("CommandAsOwner: %v", err)
	}
	output, err := command.Output()
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	if want := account.Uid + " " + account.Gid + " " + account.HomeDir + "\n"; string(output) != want {
		t.Errorf("command ran as %q, want %q", output, want)
	}
	if !IsRoot() {
		t.Error("the parent lost root")
	}
}

// TestOwnerOfRefusesLinksInAForeignDirectory gives the directory to a user
// other than root, as a package gives its configuration directory to the
// service user, and puts links to another file there.
func TestOwnerOfRefusesLinksInAForeignDirectory(t *testing.T) {
	directory := t.TempDir()
	if IsRoot() {
		account, err := user.Lookup("nobody")
		if err != nil {
			t.Skipf("no user nobody: %v", err)
		}
		uid, _ := strconv.Atoi(account.Uid)
		if err := os.Chown(directory, uid, -1); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(directory, "target")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	symbolic := filepath.Join(directory, "symbolic.env")
	if err := os.Symlink(target, symbolic); err != nil {
		t.Fatal(err)
	}
	hard := filepath.Join(directory, "hard.env")
	if err := os.Link(target, hard); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{symbolic, hard} {
		if _, _, err := ownerOf(path); err == nil {
			t.Errorf("ownerOf(%s) accepted a link", filepath.Base(path))
		}
	}
	regular := filepath.Join(directory, "regular.env")
	if err := os.WriteFile(regular, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ownerOf(regular); err != nil {
		t.Errorf("ownerOf(regular.env) = %v", err)
	}
}

func TestRunAsOwnerKeepsRootForRootFile(t *testing.T) {
	if !IsRoot() {
		t.Skip("needs root")
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RunAsOwner(path); err != nil {
		t.Fatalf("RunAsOwner: %v", err)
	}
	if !IsRoot() {
		t.Fatalf("effective uid = %d, want 0", os.Geteuid())
	}
}
