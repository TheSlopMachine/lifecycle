# Changelog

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
