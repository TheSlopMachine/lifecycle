# Plan: lifecycle

Module: `github.com/TheSlopMachine/lifecycle`. First user: `llm-router`.

## 1. Goal

`lifecycle` is a framework for single-binary Go servers with a command line. A program declares its name, its settings, its configuration migrations and its server. The framework gives it the rest: `serve`, `daemon`, `config`, `status`, `update`, `version`, installation detection, packaging, translations and the dev profile.

The design takes the cleanest shape. Breaking changes in llm-router are accepted: it moves to `v1.0.0`. Configuration migrations (section 5.3) carry existing installs across the breaks without human work.

The name says what the framework owns: a program's life after the build. Install, configure, start, supervise, migrate, update.

## 2. A program

The whole `main.go` of a program:

```go
package main

import "github.com/TheSlopMachine/lifecycle"

var Version, Commit, BuildTime string // set by -ldflags

func main() {
    lifecycle.Execute(lifecycle.Program{
        Name:        "hello",
        Repository:  "TheSlopMachine/hello",
        HomebrewTap: "theslopmachine/packages",
        Build:       lifecycle.Build{Version: Version, Commit: Commit, Time: BuildTime},
        Settings:    settings,
        Migrations:  migrations,
        Text:        catalog,
        Serve:       serve,
        Commands:    []lifecycle.Command{greetCommand},
    })
}
```

Its settings and server:

```go
var settings = configuration.NewSchema()

var (
    host = configuration.Add(settings, configuration.Host("HOST", "localhost"))
    port = configuration.Add(settings, configuration.Port("PORT", 8080))
    data = configuration.Add(settings, configuration.Path("DATA_PATH", directories.Data, "hello.sqlite3"))
)

func serve(ctx context.Context, run lifecycle.Run) error {
    address := net.JoinHostPort(host.From(run.Values), port.From(run.Values).String())
    listener, err := net.Listen("tcp", address)
    if err != nil {
        return err
    }
    run.Ready(address)
    return http.Serve(listener, handler)  // ends when ctx ends, through http.Server.Shutdown in real code
}
```

That program has, with no further code:

```
hello serve                      run in the foreground
hello daemon start|stop|restart|status|enable|disable
hello config [init|get|set|unset|list|migrate]
hello status
hello update [--check] [--force]
hello version
```

`examples/hello` in this repository is that program with tests. It is the reference for new programs and the acceptance test of the framework.

## 3. Ownership

| Concern | Framework | Program |
|---|---|---|
| Command tree, groups, help, cobra translations, exit codes | All | Its own commands |
| Settings | Format, types, defaults by directory, scope, profile, environment names, `config` commands | The keys |
| Configuration migrations | Versioning, running, persisting, backups, tests | The steps |
| Server process | `serve`, lock, stop signal, ready mark, Windows job object | `Serve` |
| Background and supervisors | `daemon`, systemd, OpenRC, rc.d, NixOS | Nothing |
| Installation | Detection, `update`, package managers | `BeforeUpdate` hook |
| Text | Language detection, catalogs, the framework's own text | Its catalog |
| Packaging | The contract with llm-packages | Its `apps.json` entry |

## 4. Package layout

Lower packages never import higher ones. Only the root package imports cobra.

```
lifecycle/
  program.go, execute.go, context.go   Program, Execute, Main, Run, Context, Command
  serve.go, daemon_command.go, configuration_command.go,
  status.go, update_command.go, version_command.go   the framework commands and their flows
  version/                Version, Parse, String, Compare
  text/                   Catalogs, the framework catalog, language detection, T, Wrap, Verify
  directories/            Bases by scope and profile, ExpandPath, EnsureParentDirectory
  packaging/              The llm-packages contract: marker, manager names, service names, system directories, assets
  configuration/          Schema, typed keys, Document, Migration, Resolve
  installation/           Detect: development, standalone, package, container
  instance/               Lock file with a kernel lock and a JSON record
  process/                Detached start, stop request, kill, ShutdownContext, child containment
  privilege/              Run as the owner of a file, elevation through sudo or doas
  supervisor/             Supervisor interface, Detect, systemd, OpenRC, rc.d, NixOS
  daemon/                 Start, Stop, ready wait, daemon log
  release/                GitHub client, checksum, extraction, Stage, Swap
  packagemanager/         Package marker, manager table, Upgrade
  lifecycletest/          Test kit for programs
  examples/hello/         Reference program
```

The commands live in the root package because they read `Context`. The framework text lives in `text`, so every package translates without registration.

## 5. Design

### 5.1 Program

```go
type Program struct {
    Name        string // binary name, root of every derived name (5.10)
    Repository  string // GitHub "owner/name" of releases
    HomebrewTap string
    Build       Build
    Settings    *configuration.Schema
    Migrations  []configuration.Migration
    Text        text.Catalog
    Serve       func(context.Context, Run) error
    Commands    []Command
    Hooks       Hooks
}

type Run struct {
    Values  configuration.Values
    Mode    instance.Mode           // foreground or daemon
    Ready   func(address string) error // marks the lock record ready
    Updater *Updater                // update status and start for a dashboard (5.8)
}

type Command struct {
    Group string                   // run, configure, maintain
    New   func() *cobra.Command
}

type Hooks struct {
    // InstanceLock names the lock file. Default: <state>/<name>.lock.
    InstanceLock func(configuration.Values) string
    // BeforeUpdate runs after the server stops and before the binary
    // changes, as the owner of the configuration file. It returns lines
    // to print after a successful update.
    BeforeUpdate func(context.Context, *Context) ([]string, error)
    // Status adds rows to `status`.
    Status func(context.Context, *Context, instance.Info) []status.Row
}
```

`Execute` validates the program, picks the language, builds the command tree and runs it. Before any command runs, the root hook builds one `*Context` and stores it in the cobra command context:

```go
type Context struct {
    Program       *Program
    Installation  installation.Installation
    Configuration configuration.Resolved // path, scope, profile, migrated values
    Text          *text.Translator
}

func ContextOf(command *cobra.Command) *Context
```

Program commands read `lifecycle.ContextOf(command)`. They never resolve configuration, probe the installation or read `os.Getenv` themselves. `Context.Instance()` probes the lock: `config set` uses it for the restart notice, llm-router's account commands for their maintenance lock.

`Validate` rejects an empty or path-like name, a repository without an owner, a nil `Serve`, a schema with duplicate keys and a migration list with gaps (5.3).

### 5.2 Settings

A key is typed. Call sites hold the key, never its name as a string:

```go
type Key[T any] struct { ... }

func (key Key[T]) From(values Values) T
```

Constructors: `Text`, `Host`, `Port`, `Integer(minimum, maximum)`, `Choice(options...)`, `Duration`, `Boolean`, `Path(directory, file)`, `Secret`. Each owns its parse, its format and its error text. Options: `Description(textKey)`, `EnvironmentOnly()`, `Secret()`.

- **Names.** A key is declared short, `PORT`. Its name everywhere is the prefixed one, `LLM_ROUTER_PORT`: in the file, in the process environment and in `config list`. One spelling per key, so a line copies between the file, a systemd unit and a shell. `config get port` accepts the short name too.
- **Prefix.** The program name in upper case, `-` as `_`, then `_`.
- **Storage.** A file key is in the template, `config list` and `config set`. An `EnvironmentOnly` key is listed with its source and never written: dev switches.
- **Secret.** `config list` masks it. `config get` prints it only to a terminal.
- **Path defaults.** `Path(directories.Data, "llm-router.sqlite3")` resolves by scope and profile (5.4, 5.5): `~/.local/share/llm-router/llm-router.sqlite3` for a user, `/var/lib/llm-router/llm-router.sqlite3` for the system service, `llm-router.dev.sqlite3` in the development profile. Programs write no default path constants.
- **Precedence.** Process environment, then the file, then the default.
- **No process environment change.** `Resolve` reads the file into `Values`. Child processes inherit nothing from it.
- **Cross-key rules.** `Schema.Check(func(Values) error)`: llm-router's distinct database paths.

### 5.3 Configuration migrations

A program changes its settings over time: it renames a key, drops one, changes a format. Migrations carry every existing file to the current shape. No user edits a file after an update.

**Declaration.**

```go
var migrations = []configuration.Migration{
    {Version: 1, Summary: "Drop the WEB_PORT, API_PORT and NO_AUTH keys",
        Steps: []configuration.Step{
            configuration.Remove("WEB_PORT"),
            configuration.Remove("API_PORT"),
            configuration.Remove("NO_AUTH"),
        }},
    {Version: 2, Summary: "Prefix every key with LLM_ROUTER_",
        Steps: []configuration.Step{configuration.AddPrefix()}},
    {Version: 3, Summary: "Store the log level in lower case",
        Steps: []configuration.Step{
            configuration.Rewrite("LLM_ROUTER_LOG_LEVEL", strings.ToLower),
        }},
}
```

Steps: `Rename(old, new)`, `Remove(name)`, `Rewrite(name, func(string) (string, error))`, `AddPrefix()`, `Custom(func(*Document) error)`. A `Document` keeps comments, blank lines and order. Every step is a no-op when its key is absent.

**Version.** The file records its version in the reserved key `<PREFIX>CONFIGURATION_VERSION`. It is read from the file only, hidden from `config list` and refused by `config set`. A file without it is version 0. `config init` writes the latest version.

**Rules.**

- Versions start at 1 and grow by 1. A released migration is frozen: never edited, never reused. `Validate` and the test kit enforce this.
- Migrations run forward only. A file newer than the build fails every command: `configuration version 4 is newer than this build (3)`.
- A conflict fails with both lines: `Rename` finds old and new with different values. Equal values drop the old line.
- A failed step fails the command and leaves the file unchanged.

**When they run.** `Resolve` applies pending steps in memory on every command. Then:

1. **Writable file**: written back atomically. Owner and mode stay. The old content stays as `<file>.v<old version>.bak`. One line on stderr: `migrated /etc/llm-router/.env from version 1 to 3`.
2. **Read-only file** (NixOS store link, read-only mount, a user without write access): the values are migrated in memory only. One line on stderr says the file stays at version N and names the command that persists it. NixOS keeps working with old setting names in the system configuration.

So every install migrates without a person:

| Install | Who persists the migration |
|---|---|
| Standalone, user scope | The next command the user runs |
| Package service | `serve` as the service user, who owns the file. Package upgrade scripts also run `<name> config migrate` as root |
| `update` | The staged binary runs `config migrate --check` before the swap: a file it cannot migrate stops the update with the old binary in place. The new binary runs `config migrate` after the swap |
| NixOS, containers with read-only files | In memory on every start |

**Environment.** Migrations change files. A process variable with a renamed name keeps the old name. `Resolve` prints one warning per such variable: `PORT is set; this build reads LLM_ROUTER_PORT`. It does not fail: plain names like `PORT` are often set by other tools.

**Command.** `config migrate` applies and persists. `config migrate --check` lists pending migrations and fails when one would fail.

**Tests.** `lifecycletest.Migrations(t, program, "testdata/configuration")` runs every file `version-N.env` in the directory through the migrations and compares the result with `latest.env`. A program adds one fixture per released version. A migration that breaks an old file fails the program's tests.

### 5.4 Installation and scope

Today four places each check one signal, and nothing detects a development build:

| Signal | Checked by | Used by |
|---|---|---|
| Package marker `../share/<name>/package-manager` | `updater.InstalledBy` | `update` |
| `/.dockerenv`, `/run/.containerenv` | `cmd/update.go:inContainer` | `update` |
| System dotenv, service file, running supervisor | `config.IsSystemDotenvPath`, `systemservice.Detect` | `daemon`, `status`, `update` |
| Build version that does not parse | `cmd/update.go:runUpdate` | `update` |

`installation.Detect` answers once per command, first match wins. Conflicting signals fail, never guess:

1. **Container**: a container marker exists. A package marker inside a container is ignored: the image owns the binary.
2. **Package**: the package marker exists. An unknown manager name fails with the marker path.
3. **Development**: the build version is not a release version.
4. **Standalone**: everything else: `make install`, a release archive, a copy by hand.

Scope is a separate answer: which instance a command acts on.

- **System**: the resolved file is the system file of a package. Commands use the supervisor and keep root.
- **User**: every other file. Commands manage their own process and run as the owner of the file.

| Command | Development | Standalone | Package | Container |
|---|---|---|---|---|
| `update` | Refuse without `--force` | Release swap | Manager upgrade, from a hidden copy of the binary for Scoop, or the command for Nix | Refuse |
| `daemon` | Own process | Own process | Supervisor in system scope, own process in user scope | Own process |
| `status`, `version` | Kind | Kind | Kind and manager | Kind |

### 5.5 Environment and profiles

The framework reads these variables, all prefixed:

| Variable | Meaning |
|---|---|
| `<PREFIX>CONFIGURATION_FILE` | Path of the configuration file. Replaces `ENV_FILE` |
| `<PREFIX>PROFILE` | `production` or `development` |
| `<PREFIX>LANGUAGE` | Output language. Replaces `LLM_ROUTER_LANG` |
| `<PREFIX><KEY>` | Each setting |

It also reads the standard `XDG_*_HOME`, `HOME`, `LC_ALL`, `LC_MESSAGES` and `LANG`.

**Profiles.** A development build defaults to `development`, every other kind to `production`. The development profile reads `.env.dev` and inserts `.dev` before the extension of every default data file. A dev binary built by hand never opens the production database. `make start` needs no `ENV_FILE`.

**Language.** Order as today: `<PREFIX>LANGUAGE`, then the first non-empty of `LC_ALL`, `LC_MESSAGES`, `LANG`, then the Windows user locale (`GetUserDefaultLocaleName`). The code before `_`, `.`, `@` or `-` selects a catalog. A code without a catalog in both the framework and the program gives English.

### 5.6 Serve and stop

The framework owns `serve`:

1. Resolve and migrate the configuration.
2. Start the shutdown context: SIGINT and SIGTERM, and on Windows the stop event `Global\<name>-stop-<pid>`.
3. On Windows, put the process into a job object with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`. A killed server takes its children along: Docker helpers, `wsl.exe`. Before it starts the update helper, the server clears the limit: the helper stops the server and must outlive it. Breakaway is no option, because a job around the server may forbid it.
4. Take the instance lock.
5. Call `Serve`. `run.Ready` writes the ready mark and the address into the lock record.
6. Release the lock when `Serve` returns.

**Graceful stop.** `daemon stop`, a supervisor stop, Ctrl+C and the llm-router admin route `POST /api/llm-router/shutdown` all end in one place today: the `select` in `server.Run` (`internal/server/server.go:551-559`) calls the same `graceful()` for the context and for the route. `daemon stop` sends SIGTERM or sets the stop event, waits up to 5 minutes for the lock to drop, and kills only after that. So `daemon stop` is graceful, and the route adds nothing. It is deleted (6).

### 5.7 Daemon and supervisors

`daemon` moves as is: detached start of `<binary> serve --launched-by daemon` (`packaging.ServiceArguments`), lock wait, ready wait, log tail on a crash, Ctrl+C abort, stop with a kill after the timeout. Timeouts are `daemon.Options` with today's values. The daemon log sits in the state directory, named after the lock file without `.lock`: `hello.daemon.log`, `llm-router.dev.sqlite3.daemon.log`. Two instances never share it.

Supervisors are one interface with one file per kind:

```go
type Supervisor interface {
    Kind() Kind
    Start() error
    Stop() error
    Restart() error
    Enable() error
    Disable() error
    Enabled() (bool, error)
    Active() (bool, error)
    LogHint() string
}
```

v0.1.0 has systemd, OpenRC and rc.d. NixOS wraps one and returns `ErrDeclarative` from `Enable` and `Disable`. launchd and the Windows service manager come later, each as one file.

Package services run `serve --launched-by daemon` like `daemon start`. A supervised server is a daemon: the dashboard may update it. A server started in a terminal is a foreground one and refuses.

### 5.8 Update

`update.Run` keeps today's flow: container refusal, development refusal, release download with checksum, staged binary check, swap with the previous binary kept, or the package manager upgrade. It adds the migration check of 5.3. `BeforeUpdate` runs after the server stops: llm-router copies its database there.

**Order.** `update` stops the server, runs `BeforeUpdate`, replaces the binary, runs `config migrate` with the new binary and starts the server again. A service goes through its supervisor and needs root. A background server goes through `daemon`. A root process runs `BeforeUpdate` and `config migrate` as the owner of the configuration file. Package upgrades run without prompts: APT keeps changed configuration files, Zypper runs non-interactive.

**From a dashboard.** `Run.Updater` serves a running server:

```go
func (*Updater) Status(context.Context) (UpdateStatus, error)
func (*Updater) Start() (time.Time, error)
func (*Updater) Last() (*UpdateResult, error)
```

- `Status` gives the current and latest version, the manager, a pending request, the last result and the reason an update is impossible: `container`, `development`, `no_command`, `updater_missing`, `foreground`, `needs_root`. The latest release is cached for 10 minutes. A failed check fills `LatestError` and leaves the rest of the status intact, so a server without internet still reports the last result. A failed check is cached for a minute, and one check takes at most 10 seconds, so a polling dashboard never waits on a blocked network or exhausts the rate limit.
- `Start` refuses with `*UpdateBlockedError` or `ErrUpdatePending`. A request is pending until a result newer than it appears, for `UpdatePendingLifetime` (30 minutes) at most.
- Without a supervisor, `Start` starts `update --requested` in the background. It logs to `<state>/<name>.update.log` and records the result in `<state>/<name>.update-result.json`.
- With a supervisor, the server runs as the service user and cannot upgrade a package. `Start` writes the empty request file `<state>/<name>.update-request`. The root update agent `<binary> update-agent` acts on it.

**Update agent.** A second service of the package runs `update-agent` as root and restarts it forever. The agent holds the lock `/run/<name>-update/agent.lock` (`/var/run` on FreeBSD), checks for the request file every second and deletes it without reading it. It runs `update`, writes `result.json` next to its lock and runs the installed binary in its own process (`exec`). It does the same when a package upgrade outside it replaces its binary, so package scripts never restart it. The pid stays, so the supervisor keeps tracking the agent, and the server never sees it missing during a restart delay.

**Root and the service user.** The service user owns the configuration file, its directory and the state directory. Root reads the configuration file but never writes it: `BeforeUpdate` and `config migrate` run as its owner. Root removes the request file without reading it. In a directory another user may change, root acts only on a regular file with one link: a link there fails the command. APT runs with needrestart suspended, so it never restarts the agent during an upgrade.

### 5.9 Text

One translation system for the framework and the program:

- `text.Catalog{"en": {...}, "ru": {...}}`. The framework's keys live under `lifecycle.`, the program's under its own names.
- `Context.Text.T(key, arguments...)` and `Wrap`. A key missing in a language falls back to English. A catalog test checks that every key exists in every language with the same format verbs.
- The framework translates cobra's help command, completion command, `-h` flag and usage headers. That code moves from `cmd/root.go:localizeBuiltIns`.
- llm-router's `internal/i18n` keeps only its catalogs and registers them.

### 5.10 Packaging

Names follow the llm-packages contract and need no setting. Package `packaging` owns them:

| Name | Rule | llm-router |
|---|---|---|
| Package marker | `../share/<name>/package-manager` | unchanged |
| Manager names | `Scoop`, `Homebrew`, `Nix`, `APT`, `DNF or Zypper`, `APK`, `pkg` | unchanged |
| systemd unit | `<name>.service` | `llm-router.service` |
| OpenRC service, log | `<name>`, `/var/log/<name>/<name>.log` | unchanged |
| rc.d service | name with `-` as `_` | `llm_router` |
| Update agent: systemd, OpenRC, rc.d, OpenRC log | `<name>-updater.service`, `<name>-updater`, `<rc>_updater`, `/var/log/<name>-updater.log` | `llm-router-updater.service` |
| Service and agent arguments | `serve --launched-by daemon`, `update-agent` | unchanged |
| System directories | `/etc/<name>`, `/var/lib/<name>`, `/var/cache/<name>`, FreeBSD under `/usr/local/etc` and `/var/db` | unchanged |
| Service user | `<name>` | unchanged |
| Release asset | `<name>_<goos>_<goarch>.zip` with `checksums.txt` | unchanged |
| Version line | `<name> version <version>` | unchanged |

The binary now knows its system defaults (5.2), so llm-packages stops carrying them:

- `apps.json` gives `"service": {}`. The generator writes the serve arguments, the file name and the environment prefix into the release record from `lifecycle`, so the package scripts and the Nix flake read them from one place.
- Packages ship a configuration file with only a header. Its presence makes the instance a system one; the binary resolves the system defaults. `serve` migrates the file as the service user on the first start after an upgrade.
- The NixOS module writes its `settings` with the program prefix. The read-only file lacks a version line only, so the framework migrates it in memory without a warning.
- `cmd/generate` imports `lifecycle/packaging` for every name above.

### 5.11 Errors and output

- Sentinels and typed errors keep `Unwrap` chains: `instance.ErrHeld`, `*instance.HeldError`, `supervisor.ErrNoService`, `supervisor.ErrDeclarative`, `*supervisor.ManagerNotRunningError`, `release.ErrNoRelease`, `configuration.ErrNewerVersion`, `*configuration.ConflictError`.
- Output goes to `command.OutOrStdout()` and `ErrOrStderr()`.
- `Execute` owns exit codes: 1 for an error, 3 from `status` when the server is stopped.

### 5.12 Test kit

`lifecycletest` gives programs what the framework uses for its own tests:

- `NewSandbox(t, name)`: a temporary home, cleared XDG and program variables, English output. `ConfigurationFile(name, profile)` names the user file.
- `Run(t, program, arguments...)` returns stdout, stderr and the exit code.
- `Migrations(t, program, directory)` from 5.3.

Update and supervisor fakes stay internal: they depend on seams a program has no reason to touch.

## 6. llm-router on lifecycle

### 6.1 Code

| Today | After |
|---|---|
| `main.go`, `cmd/root.go` | `lifecycle.Execute(cmd.Program(...))` in `main.go`. The program value lives in `cmd/program.go` |
| `cmd/serve.go` | `Serve`: logger, `server.New`, `server.Run(ctx, run.Ready)` |
| `internal/config` keys, `Load`, `xdg.go`, `expand.go`, `dotenvfile.go` | A typed schema in `internal/config`. `Config` builds from `Values` |
| Legacy `WEB_PORT`, `API_PORT`, `NO_AUTH` comment in `Load` | Migration 1 |
| Unprefixed keys | Migration 2: `AddPrefix` |
| `cmd/daemon*.go`, `cmd/service.go`, `cmd/status.go`, `cmd/update.go`, `cmd/config.go`, `cmd/owner_*.go`, version command | Deleted |
| `internal/version`, `internal/updater`, `internal/systemservice`, `internal/instance` | Deleted. `luaplugin` imports `lifecycle/version` |
| `internal/i18n` detection and moved keys | Deleted. Catalogs stay |
| `backupDatabase` | `BeforeUpdate` |
| Dashboard probe in `status` | `Hooks.Status` |
| `DB_PATH + ".lock"` | `InstanceLock` |
| `POST /api/llm-router/shutdown`, `requestShutdown`, tests, OpenAPI entry | Deleted |
| `cmd/passwd`, `cmd/logs` | Program commands reading `ContextOf` |

### 6.2 Dev stack on `daemon`

Today `scripts/start`, `stop`, `restart` and `status` keep a second process manager for the backend, about 1,000 lines:

- `start` spawns `serve` with no output, writes a pidfile, sleeps 200 ms and reports success. It never checks readiness. A startup crash is silent, and the first request after `make restart` can get a 502.
- `stop` posts the shutdown route, waits 45 s, sends SIGTERM, and on Windows terminates a job object. Liveness is a PID plus an executable path match.
- `status`, `smoke` and `install` match PIDs against the pidfile.

The backend moves to `daemon`. The scripts keep vite, the port checks and the build.

| Target | Flow |
|---|---|
| `make start` | Check the ports. Build to a staging file and move it into place with `release.Swap`. Run `passwd --generate --if-absent`. Start vite. Run `<binary> daemon start` with `LLM_ROUTER_PROFILE=development` and the dev variables. It returns once the backend is ready, or fails with its log tail |
| `make stop` | `<binary> daemon stop`, then stop vite. Graceful on Windows too, through the stop event |
| `make restart` | Build and swap first, then `<binary> daemon restart`. A build failure leaves the old backend running |
| `SCOPE=backend` | Only the `daemon` step |
| `make status` | `<binary> daemon status` for the backend. The vite and port rows stay |
| `smoke`, `install` | `<binary> daemon status` and its exit code |

The dev binary moves from the temp directory to the dev state directory. The pidfile keeps only vite. The start parameters file stays for `make restart`. The Windows job object code stays for vite only, because `bun` starts `node` children. `scripts/shared` imports `lifecycle/directories` and `lifecycle/release` and drops its `xdg.go` and `expand.go` mirrors.

### 6.3 Release

llm-router `v1.0.0`. Breaking for users:

| Change | Carried by |
|---|---|
| Setting names gain `LLM_ROUTER_` | Migration 2 for files. A warning for process variables |
| `ENV_FILE` becomes `LLM_ROUTER_CONFIGURATION_FILE` | Changelog |
| `LLM_ROUTER_LANG` becomes `LLM_ROUTER_LANGUAGE` | Changelog |
| `POST /api/llm-router/shutdown` is removed | Changelog. Dev only |
| Packages ship a header-only configuration file | llm-packages change merged only after llm-router `v1.0.0` is released: a `v0.x` binary would put the databases in the service user's home |

Fixes: dev builds use the dev profile, child processes inherit no file values, a killed Windows daemon ends its children. Feature: `status` and `version` show the installation.

## 7. Phases

Each phase ends with `go vet`, `go test`, `go test -race` and `gofmt -l` clean. CI runs Linux, macOS and Windows, and vets FreeBSD with `GOOS`.

| Phase | Content |
|---|---|
| 0. Repository | Done |
| 1. Leaves | Done |
| 2. Configuration | Done |
| 3. Running | Done |
| 4. Update | Done: the end-to-end update test runs a copy of the test binary against a fake releases server |
| 5. Framework | Done. The human tags `v0.1.0` |
| 6. llm-router | Done in the working tree, with a local `replace` of the library until `v0.1.0` exists |
| 7. llm-packages | Done in the working tree, with a local `replace`. Merge after llm-router `v1.0.0` is released |

## 8. Checks

| Check | How |
|---|---|
| Migration of real files | Fixtures from a dev file, a package file and a NixOS file of llm-router `v0.x` reach `latest.env` |
| Read-only file | A NixOS file under a read-only mount serves with migrated values |
| Old daemon, new binary | An old `v0.x` server runs. The new `update` stops it and starts the new one. Linux and Windows |
| Installation kinds | Scoop on Windows, APT and systemd on Debian, APK and OpenRC on Alpine, pkg on FreeBSD, `make install`, `make start`, a container |
| Profile | `make start` opens `*.dev.sqlite3`. A release binary opens the production files |
| Child environment | The daemon child and package manager commands see no file values |
| Dev stack | `make start`, `make restart`, `make stop`, `SCOPE=backend`, `make smoke-test` on Windows and Linux. A startup crash fails `make start` with the log tail. A build error in `make restart` keeps the old backend |
| Graceful stop | `daemon stop` on Linux and Windows logs `Server shuts down gracefully` with source `signal` and runs the shutdown hooks |
| Output | Golden English and Russian output of every framework command |

## 9. Decisions

- Name: `lifecycle`.
- Breaking changes are accepted. Migrations carry configuration files across them.
- Supervisors in v0.1.0: systemd, OpenRC, rc.d, NixOS.
- One translation system. The framework owns its English and Russian text.
- Commands use cobra.
- Every framework and setting variable carries the program prefix.
- `daemon stop` is graceful. The shutdown route is deleted.
