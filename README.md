# lifecycle

A framework for single-binary Go servers with a command line.

A program declares its name, settings, configuration migrations and server. It gets these commands:

| Command | Does |
|---|---|
| `serve` | Runs the server in the foreground. |
| `daemon` | Runs the server in the background, or through systemd, OpenRC or FreeBSD rc.d. |
| `config` | Reads, edits and migrates the configuration file. |
| `status` | Shows whether the server runs and how it is installed. |
| `update` | Installs the latest GitHub release, or upgrades through the package manager. |
| `version` | Prints the version, commit and build time. |

Configuration files migrate to the current version on their own. Packages built by [llm-packages](https://github.com/TheSlopMachine/llm-packages) work without extra setup.

## Start

```go
var settings = configuration.NewSchema()

var port = configuration.Add(settings, configuration.Port("PORT", 8080))

func main() {
    lifecycle.Execute(lifecycle.Program{
        Name:       "hello",
        Repository: "you/hello",
        Build:      lifecycle.Build{Version: Version, Commit: Commit, Time: BuildTime},
        Settings:   settings,
        Serve:      serve,
    })
}
```

`examples/hello` is a complete program with its tests. The design is in [docs/PLAN.md](docs/PLAN.md).
