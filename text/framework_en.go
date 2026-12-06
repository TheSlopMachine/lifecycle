package text

var frameworkEnglish = map[string]string{
	"lifecycle.group.run":        "Run:",
	"lifecycle.group.configure":  "Configure:",
	"lifecycle.group.maintain":   "Maintain:",
	"lifecycle.help.short":       "Help about any command",
	"lifecycle.completion.short": "Generate the autocompletion script for the specified shell",
	"lifecycle.flag.help":        "help for %s",

	"lifecycle.usage.usage":        "Usage:",
	"lifecycle.usage.aliases":      "Aliases:",
	"lifecycle.usage.examples":     "Examples:",
	"lifecycle.usage.commands":     "Available Commands:",
	"lifecycle.usage.additional":   "Additional Commands:",
	"lifecycle.usage.flags":        "Flags:",
	"lifecycle.usage.global_flags": "Global Flags:",
	"lifecycle.usage.topics":       "Additional help topics:",
	"lifecycle.usage.subcommand":   "[command]",
	"lifecycle.usage.more":         `Use "{{.CommandPath}} [command] --help" for more information about a command.`,

	"lifecycle.instance.held":         "another instance runs (pid %d, %s)",
	"lifecycle.instance.held_unknown": "another instance runs",

	"lifecycle.installation.container":   "container image",
	"lifecycle.installation.package":     "package",
	"lifecycle.installation.development": "development build",
	"lifecycle.installation.standalone":  "standalone binary",

	"lifecycle.configuration.migrated":        "migrated %s from version %d to %d",
	"lifecycle.configuration.read_only":       "%s is version %d and read-only: it is migrated to version %d in memory; run %s config migrate as its owner to update the file",
	"lifecycle.configuration.legacy_variable": "%s is set, but this build reads %s",
	"lifecycle.configuration.invalid_value":   "invalid %s (from %s)",
	"lifecycle.configuration.required":        "%s must be set",

	"lifecycle.serve.short": "Run the server in the foreground",
	"lifecycle.serve.long": `Run the server in the foreground until SIGINT or SIGTERM.

Use this command in systemd units and containers. Settings come from the
environment and the configuration file (see "%s config").`,

	"lifecycle.daemon.short": "Run the server in the background",
	"lifecycle.daemon.long": `Run the server in the background.

A lock file records the running process, so the commands also find a server
started with "%[1]s serve". For systemd and containers use "%[1]s serve"
instead: a supervisor wants the process in the foreground.

A package install brings a system service. With sudo the commands control
that service through its service manager, and enable and disable switch
its start at boot.`,
	"lifecycle.daemon.start.short":         "Start the server in the background",
	"lifecycle.daemon.stop.short":          "Stop the running server and wait for a clean exit",
	"lifecycle.daemon.restart.short":       "Stop the server if it runs, then start it",
	"lifecycle.daemon.status.short":        "Show whether the server runs",
	"lifecycle.daemon.enable.short":        "Start the package service at boot",
	"lifecycle.daemon.enable.now":          "also start the service now",
	"lifecycle.daemon.disable.short":       "Stop starting the package service at boot",
	"lifecycle.daemon.disable.now":         "also stop the service now",
	"lifecycle.daemon.started":             "started (pid %d), listening on %s",
	"lifecycle.daemon.starting":            "started (pid %d), still starting; see %s",
	"lifecycle.daemon.stopped":             "stopped (pid %d)",
	"lifecycle.daemon.not_running":         "not running",
	"lifecycle.daemon.start":               "start %s",
	"lifecycle.daemon.start_timeout":       "daemon (pid %d) did not take the instance lock within %s; see %s",
	"lifecycle.daemon.waiting_ready":       "waiting for pid %d to finish starting (Ctrl+C aborts)...",
	"lifecycle.daemon.waiting_exit":        "waiting for pid %d to exit...",
	"lifecycle.daemon.killing":             "pid %d did not exit within %s: killing it",
	"lifecycle.daemon.aborting":            "aborting start: stopping pid %d (Ctrl+C again kills it)...",
	"lifecycle.daemon.aborted":             "start aborted; pid %d stopped",
	"lifecycle.daemon.stop_request_failed": "stop request to pid %d failed: %v; killing it",
	"lifecycle.daemon.no_stop_event":       "the process does not accept stop requests; stop it with Ctrl+C in its terminal",
	"lifecycle.daemon.start_failed":        "daemon %s during start:\n%s",
	"lifecycle.daemon.start_failed_log":    "daemon %s during start; see %s",
	"lifecycle.daemon.exited":              "exited",
	"lifecycle.daemon.maintenance":         "a maintenance command (pid %d) holds the instance; wait for it to finish",
	"lifecycle.daemon.no_pid":              "the lock holder recorded no pid; try again",
	"lifecycle.daemon.stop_pid":            "stop pid %d",
	"lifecycle.daemon.did_not_exit":        "pid %d did not exit within %s",
	"lifecycle.daemon.enabled":             "the %s service starts at boot",
	"lifecycle.daemon.disabled":            "the %s service no longer starts at boot",
	"lifecycle.daemon.service_started":     "the %s service runs (pid %d), listening on %s",
	"lifecycle.daemon.service_waiting":     "waiting for the %s service to finish starting...",
	"lifecycle.daemon.service_starting":    "the %s service is still starting; see %s",
	"lifecycle.daemon.service_failed":      "the %s service did not start; see %s",
	"lifecycle.daemon.service_stopped":     "the %s service stopped",
	"lifecycle.daemon.no_service":          "no system service runs %s; for the package service run the command with sudo",
	"lifecycle.daemon.manager_down":        "the package service needs %s, which does not run here; use %s serve",
	"lifecycle.daemon.declarative":         "NixOS manages the service: set services.%s.enable in the system configuration",

	"lifecycle.status.short": "Show the state of the server",
	"lifecycle.status.long": `Show how the program is installed and the state of the server: process,
uptime, address and version.

Exit code 3 means the server is not running.`,
	"lifecycle.status.label.installed":        "installed",
	"lifecycle.status.label.service":          "service",
	"lifecycle.status.label.updater":          "updater",
	"lifecycle.status.label.status":           "status",
	"lifecycle.status.label.mode":             "mode",
	"lifecycle.status.label.pid":              "pid",
	"lifecycle.status.label.uptime":           "uptime",
	"lifecycle.status.label.listen":           "listen",
	"lifecycle.status.label.version":          "version",
	"lifecycle.status.value.running":          "running",
	"lifecycle.status.value.starting":         "starting",
	"lifecycle.status.value.stopped":          "stopped",
	"lifecycle.status.value.service_enabled":  "%s, starts at boot",
	"lifecycle.status.value.service_disabled": "%s, does not start at boot",
	"lifecycle.status.value.manager_down":     "%s does not run",

	"lifecycle.version.short":     "Print version, commit, build time and installation",
	"lifecycle.version.commit":    "commit:",
	"lifecycle.version.built":     "built: ",
	"lifecycle.version.installed": "installed:",

	"lifecycle.config.short": "Show and change the configuration",
	"lifecycle.config.long": `Show and change the settings stored in the configuration file.

Without a subcommand it opens an interactive menu. The file is %s, else the
user's file in the XDG configuration directory, else the system file of a
package install. Environment variables win over the file; "config list"
shows where each value comes from. Changes apply after a restart of the
server. Old files migrate to the current version on their own.`,
	"lifecycle.config.init.short":         "Write a configuration file with every default as a comment",
	"lifecycle.config.init.force":         "overwrite an existing file",
	"lifecycle.config.get.short":          "Print the effective value of a key",
	"lifecycle.config.set.short":          "Write a value to the configuration file",
	"lifecycle.config.unset.short":        "Remove a key from the configuration file and restore its default",
	"lifecycle.config.list.short":         "List all keys with value, source and meaning",
	"lifecycle.config.migrate.short":      "Migrate the configuration file to the current version",
	"lifecycle.config.migrate.check":      "only list the pending migrations; fail when one would fail",
	"lifecycle.config.migrate.current":    "%s is current (version %d)",
	"lifecycle.config.migrate.pending":    "pending migration %d: %s",
	"lifecycle.config.unknown_key":        "unknown key %q: see %s config list",
	"lifecycle.config.exists":             "%s exists: use --force to overwrite it",
	"lifecycle.config.write_default":      "write the configuration file",
	"lifecycle.config.wrote":              "wrote %s",
	"lifecycle.config.secret":             "%s is secret: it prints only to a terminal",
	"lifecycle.config.file":               "file %s",
	"lifecycle.config.source.environment": "environment",
	"lifecycle.config.source.file":        "file",
	"lifecycle.config.source.default":     "default",
	"lifecycle.config.environment_only":   "%s comes from the environment only",
	"lifecycle.config.not_set":            "%s is not set in %s",
	"lifecycle.config.reset":              "%s reset to default (%s)",
	"lifecycle.config.environment_wins":   "%s is also set in the environment and wins over the file",
	"lifecycle.config.restart":            "the server is running: restart it to apply the change",
	"lifecycle.config.need_terminal":      "the menu needs a terminal: use config get, set, unset or list",
	"lifecycle.config.prompt.number":      "Number (empty to exit): ",
	"lifecycle.config.prompt.value":       "%s [%s] (empty keeps, - resets): ",
	"lifecycle.config.no_item":            "no such item",
	"lifecycle.config.error":              "error: %v",
	"lifecycle.prompt.read_input":         "read input",

	"lifecycle.update.short": "Update to the latest release",
	"lifecycle.update.long": `Update the binary to the latest release of %[1]s.

The archive is checked against the release checksums. The new binary must
report the release version and accept the configuration file before it
replaces the old one. The old binary stays next to it as %[2]s.prev.

A server running in the background is stopped and started again on the new
binary. A server running in the foreground blocks the update: stop it
first. Containers are not updated in place: pull a new image.

A package install is updated through its package manager, with sudo or
doas when it needs root. A service from the package stops before the
upgrade and starts after it; that update runs as root. Scoop cannot
replace a running program, so update continues from a copy in the
background and writes its output to the update log.`,
	"lifecycle.update.flag.check":          "only report whether an update exists",
	"lifecycle.update.flag.force":          "allow a downgrade, a reinstall or an update of a development build",
	"lifecycle.update.container":           "update is disabled in containers: pull a new image instead",
	"lifecycle.update.development_build":   "build %q has no release version: use --force to install the latest release",
	"lifecycle.update.packaged":            "installed by %[1]s: update it with %[1]s",
	"lifecycle.update.handoff":             "%s does not update a running program: updating in the background, log: %s",
	"lifecycle.update.handoff_copy":        "copy the update helper to %s",
	"lifecycle.update.handoff_start":       "start the update helper %s",
	"lifecycle.update.handoff_wait":        "wait for process %d to exit",
	"lifecycle.update.via_manager":         "updating with %s: %s",
	"lifecycle.update.no_new_package":      "%s is the latest version in the %s repository",
	"lifecycle.update.not_in_path":         "%s is not found in PATH after the upgrade",
	"lifecycle.update.no_release":          "no release is published yet",
	"lifecycle.update.bad_tag":             "release tag %q is not a version",
	"lifecycle.update.available":           "update available: %s -> %s",
	"lifecycle.update.up_to_date":          "up to date (%s)",
	"lifecycle.update.newer":               "%s is newer than the latest release %s",
	"lifecycle.update.newer_force":         "%s is newer than the latest release %s: use --force to downgrade",
	"lifecycle.update.latest_development":  "latest release: %s (build %q has no release version)",
	"lifecycle.update.no_asset":            "release %s has no %s",
	"lifecycle.update.no_checksums":        "release %s has no %s: refusing to install an unverified binary",
	"lifecycle.update.running":             "a %s instance (pid %d) runs: stop it before updating",
	"lifecycle.update.downloading":         "downloading %s",
	"lifecycle.update.done":                "updated %s -> %s",
	"lifecycle.update.previous":            "previous binary: %s",
	"lifecycle.update.not_applied":         "the binary is not replaced",
	"lifecycle.update.migration_failed":    "the binary is updated, the configuration file does not migrate",
	"lifecycle.update.restart_failed":      "the binary is updated, the server does not start",
	"lifecycle.update.restore_failed":      "the old binary does not start again",
	"lifecycle.update.binary_no_run":       "the new binary does not run",
	"lifecycle.update.binary_report":       "the new binary reports %q instead of a version",
	"lifecycle.update.binary_version":      "the new binary reports %s, want version %s",
	"lifecycle.update.configuration_check": "the new binary cannot migrate the configuration file; nothing is replaced:\n%s",
	"lifecycle.update.service_root":        "a package service updates as root: run sudo %s update",
	"lifecycle.update.blocked":             "the server cannot update itself: %s",

	"lifecycle.agent.short":      "Update the package when its service asks",
	"lifecycle.agent.root":       "update-agent runs as root",
	"lifecycle.agent.no_service": "update-agent runs next to a package service; %s belongs to none",
	"lifecycle.agent.waiting":    "waiting for update requests: %s",
	"lifecycle.agent.requested":  "update requested",
	"lifecycle.agent.replaced":   "the binary was replaced",
	"lifecycle.agent.restart":    "starting %s again",
}
