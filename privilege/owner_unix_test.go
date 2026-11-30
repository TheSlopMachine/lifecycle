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
