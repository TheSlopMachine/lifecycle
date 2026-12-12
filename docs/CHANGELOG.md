# Changelog

## Done (2026-12-12, v1.0.0)

- **Composable CLI-first API (breaking)**: Replaced the monolithic `lifecycle.Program` struct and `lifecycle.Execute(Program)` with `lifecycle.New(name)` and fluent feature builders (`Build`, `Summary`, `Text`, `Configure`, `Serve`, `Daemon`, `Update`, `Root`, `Command`, `Group`, `Use`, `Action`, `Execute`, `Main`). Pure CLI tools no longer need `Serve`, `Settings`, `Repository`, or a `daemon` subcommand.
- **Server-less and daemon-less execution**: `Context.Layout()` resolves user XDG directories and development/production profiles even without `Configure`. `Update` runs standalone for CLI tools, `Serve` runs foreground-only servers without `daemon` or `update-agent`, and `config` / `update` help text and side effects adapt to the attached features.
- **Interactive `config` menu**: Masked secret values in prompts, read secret values without terminal echo, displayed key descriptions and valid `Choice`/`Boolean` options, and marked `EnvironmentOnly` keys as read-only.
- **Homebrew detection without `Update`**: `packagemanager.Named` for Homebrew no longer fails when `HomebrewTap` is empty, so `version` reports `package (Homebrew)` on CLI tools without `Update`.
- **`lifecycletest`**: Updated `Run` and `Migrations` for `*lifecycle.Program` and added `RunWithInput`.

## Done (2026-12-06, v0.2.0)

- Added `Run.Updater`: a server shows the update status and starts an update from its dashboard.
- Added the `update-agent` command. A package service runs it as root, so a dashboard updates a package install.
- Added the updater row to `status`.
- Added the update agent names and `ServiceArguments` to `packaging`. Package services now run `serve --launched-by daemon` and count as daemons.
- Changed `update` to stop the server before the upgrade and start it after the migration, through the supervisor for a service.
- Changed `update` as root to run `BeforeUpdate` and `config migrate` as the owner of the configuration file.
- Fixed APT and Zypper upgrades stopping at a prompt: APT keeps changed configuration files, Zypper runs non-interactive. APT runs with needrestart suspended.
- Fixed root following a link that the service user put in place of the configuration file. Root commands now refuse such a link.
- Fixed `instance.Probe` failing on a lock file the process may only read.

## Done (2026-12-06, v0.1.2)

- Fixed `update` of a Scoop install: it refused with "does not update a running program", because the update command is that program. It copies the binary to the state directory and continues from the copy, detached with a hidden console. The copy waits for the command to exit, runs Scoop, migrates the configuration, restarts the server and writes the update log `<program>.update.log` in the state directory.

## Done (2026-12-06, v0.1.1)

- Fixed `update` stopping at a confirmation prompt: the APT, DNF, Zypper and pkg upgrade commands now pass `-y`.

## Done (2026-11-30, v0.1.0)

- Added the framework: `Program`, `Execute` and the `serve`, `daemon`, `config`, `status`, `update` and `version` commands.
- Added typed settings with scope- and profile-aware path defaults.
- Added configuration migrations that persist when the file is writable and apply in memory when it is not.
- Added installation detection: development build, standalone binary, package, container.
- Added systemd, OpenRC, FreeBSD rc.d and NixOS supervisors.
- Added self-update from GitHub releases and upgrades through Scoop, Homebrew, APT, DNF, Zypper, APK and pkg.
- Added English and Russian text, the `lifecycletest` kit and the `examples/hello` program.
