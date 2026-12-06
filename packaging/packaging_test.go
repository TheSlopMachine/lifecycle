package packaging

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNames(t *testing.T) {
	cases := map[string][2]string{
		"systemd unit":   {SystemdUnit("llm-router"), "llm-router.service"},
		"OpenRC service": {OpenRCService("llm-router"), "llm-router"},
		"OpenRC log":     {OpenRCLogPath("llm-router"), "/var/log/llm-router/llm-router.log"},
		"rc.d service":   {RCService("llm-router"), "llm_router"},
		"updater unit":   {UpdaterSystemdUnit("llm-router"), "llm-router-updater.service"},
		"updater OpenRC": {UpdaterOpenRCService("llm-router"), "llm-router-updater"},
		"updater log":    {UpdaterOpenRCLogPath("llm-router"), "/var/log/llm-router-updater.log"},
		"updater rc.d":   {UpdaterRCService("llm-router"), "llm_router_updater"},
		"service flags":  {strings.Join(ServiceArguments, " "), "serve --launched-by daemon"},
		"service user":   {ServiceUser("llm-router"), "llm-router"},
		"asset":          {AssetName("llm-router", "linux", "arm64"), "llm-router_linux_arm64.zip"},
		"version line":   {VersionLinePrefix("llm-router"), "llm-router version "},
		"windows binary": {BinaryName("llm-router", "windows"), "llm-router.exe"},
		"linux binary":   {BinaryName("llm-router", "linux"), "llm-router"},
	}
	for name, pair := range cases {
		if pair[0] != pair[1] {
			t.Errorf("%s = %q, want %q", name, pair[0], pair[1])
		}
	}
}

func TestMarkerPath(t *testing.T) {
	executable := filepath.Join("usr", "bin", "llm-router")
	want := filepath.Join("usr", "bin", "..", "share", "llm-router", "package-manager")
	if got := MarkerPath(executable, "llm-router"); got != want {
		t.Errorf("MarkerPath = %q, want %q", got, want)
	}
	if got := MarkerSubpath("llm-router"); got != "share/llm-router/package-manager" {
		t.Errorf("MarkerSubpath = %q", got)
	}
}

func TestSystemDirectories(t *testing.T) {
	linux, found := SystemDirectoriesFor("llm-router", "linux")
	if !found || linux != (SystemDirectories{"/etc/llm-router", "/var/lib/llm-router", "/var/cache/llm-router"}) {
		t.Errorf("linux = %+v, %v", linux, found)
	}
	freebsd, found := SystemDirectoriesFor("llm-router", "freebsd")
	if !found || freebsd != (SystemDirectories{"/usr/local/etc/llm-router", "/var/db/llm-router", "/var/cache/llm-router"}) {
		t.Errorf("freebsd = %+v, %v", freebsd, found)
	}
	for _, goos := range []string{"windows", "darwin"} {
		if _, found := SystemDirectoriesFor("llm-router", goos); found {
			t.Errorf("%s has system directories", goos)
		}
	}
}
