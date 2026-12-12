# lifecycle

A composable framework for single-binary Go command-line tools and servers.

Start with `lifecycle.New(name)` and attach only the features your program needs:

| Feature / Method | Gives |
|---|---|
| `Build`, `Summary`, `Text`, `Root`, `Command`, `Group`, `Use` | Command tree, `version`, installation detection, XDG/profile layout, translations, and localized help. |
| `Configure(schema).Migrations(...)` | `config` (interactive menu, `init`, `get`, `set`, `unset`, `list`, `migrate`), typed dotenv resolution, migrations, and scope detection. |
| `Serve(run).Lock(...).Status(...)` | `serve` and `status`, graceful shutdown signals, Windows child containment, and instance locking. |
| `Serve(run).Daemon()` | `daemon` (`start`, `stop`, `restart`, `status`, `enable`, `disable`) and systemd, OpenRC, FreeBSD rc.d, and NixOS supervisors. |
| `Update(repository).HomebrewTap(...).Before(...)` | `update` (`--check`, `--force`) via GitHub releases or package managers, plus `update-agent` when `Daemon()` is enabled. |

Configuration files migrate to the current version on their own. Packages built by [llm-packages](https://github.com/TheSlopMachine/llm-packages) work without extra setup.

## Start (CLI tool)

```go
func main() {
    app := lifecycle.New("greet").
        Build(lifecycle.Build{Version: Version, Commit: Commit, Time: BuildTime}).
        Summary("Print a greeting")

    app.Configure(settings)

    app.Root(func(command *cobra.Command) {
        command.Use = "greet [NAME]"
        command.Args = cobra.MaximumNArgs(1)
        command.RunE = lifecycle.Action(greet)
    })

    app.Execute()
}
```

## Start (server with daemon)

```go
var settings = configuration.NewSchema()

var port = configuration.Add(settings, configuration.Port("PORT", 8080))

func main() {
    app := lifecycle.New("hello").
        Build(lifecycle.Build{Version: Version, Commit: Commit, Time: BuildTime})

    app.Configure(settings)
    app.Serve(serve).Daemon()
    app.Update("you/hello")

    app.Execute()
}
```

`examples/greet` (pure CLI) and `examples/hello` (server with daemon) are complete programs with tests. The design is in [docs/PLAN.md](docs/PLAN.md).
