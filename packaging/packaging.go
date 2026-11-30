// Package packaging owns the contract between a program and the packages
// that TheSlopMachine/llm-packages builds for it: the package marker, the
// package manager names, the service names, the system directories and the
// release assets. Both sides import these names, so they cannot drift.
package packaging

import (
	"path/filepath"
	"strings"
)

// Package manager names, as the package marker holds them.
const (
	ManagerScoop       = "Scoop"
	ManagerHomebrew    = "Homebrew"
	ManagerNix         = "Nix"
	ManagerAPT         = "APT"
	ManagerDNFOrZypper = "DNF or Zypper"
	ManagerAPK         = "APK"
	ManagerPkg         = "pkg"
)

// Managers lists every package manager name.
var Managers = []string{ManagerScoop, ManagerHomebrew, ManagerNix, ManagerAPT, ManagerDNFOrZypper, ManagerAPK, ManagerPkg}

// ChecksumsAssetName is the checksum list published with each release:
// one "<sha256>  <path>/<archive>" line per archive.
const ChecksumsAssetName = "checksums.txt"

// MarkerPath returns the package marker of a binary: every package places
// ../share/<name>/package-manager next to it, holding the manager name.
func MarkerPath(executable, name string) string {
	return filepath.Join(filepath.Dir(executable), "..", filepath.FromSlash(MarkerSubpath(name)))
}

// MarkerSubpath is the marker below the install prefix whose bin
// directory holds the binary: "share/<name>/package-manager".
func MarkerSubpath(name string) string {
	return "share/" + name + "/package-manager"
}

// ServeArguments start the server of a program in the foreground, as a
// service manager runs it.
var ServeArguments = []string{"serve"}

// AssetName returns the release archive for a platform. The binary sits
// at the archive root.
func AssetName(name, goos, goarch string) string {
	return name + "_" + goos + "_" + goarch + ".zip"
}

// BinaryName returns the executable file name on goos.
func BinaryName(name, goos string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

// VersionLinePrefix starts the first line that "<name> version" prints.
// Update reads the version of a new binary from that line.
func VersionLinePrefix(name string) string {
	return name + " version "
}

// SystemdUnit returns the systemd unit of the package service.
func SystemdUnit(name string) string {
	return name + ".service"
}

// OpenRCService returns the OpenRC service of the package service.
func OpenRCService(name string) string {
	return name
}

// OpenRCLogPath returns the file the OpenRC service writes its output to.
func OpenRCLogPath(name string) string {
	return "/var/log/" + name + "/" + name + ".log"
}

// RCService returns the FreeBSD rc.d service. rc.d names cannot hold "-".
func RCService(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}

// ServiceUser returns the account the package service runs as.
func ServiceUser(name string) string {
	return name
}

// SystemDirectories are the directories of a package install.
type SystemDirectories struct {
	Configuration string
	State         string
	Cache         string
}

// SystemDirectoriesFor returns the directories of a package install on
// goos. Found is false where packages define no service: Windows, macOS.
func SystemDirectoriesFor(name, goos string) (SystemDirectories, bool) {
	switch goos {
	case "linux":
		return SystemDirectories{
			Configuration: "/etc/" + name,
			State:         "/var/lib/" + name,
			Cache:         "/var/cache/" + name,
		}, true
	case "freebsd":
		return SystemDirectories{
			Configuration: "/usr/local/etc/" + name,
			State:         "/var/db/" + name,
			Cache:         "/var/cache/" + name,
		}, true
	}
	return SystemDirectories{}, false
}

// ConfigurationFileName is the name of the configuration file in the
// configuration directory.
const ConfigurationFileName = ".env"
