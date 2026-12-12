// Command greet is a pure CLI example of lifecycle: a root command and
// typed configuration, without Serve or Daemon.
package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle"
	"github.com/TheSlopMachine/lifecycle/configuration"
)

var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
)

var settings = configuration.NewSchema()

var greeting = configuration.Add(settings, configuration.Text("GREETING", "Hello"))

func program() *lifecycle.Program {
	app := lifecycle.New("greet").
		Build(lifecycle.Build{Version: Version, Commit: Commit, Time: BuildTime}).
		Summary("Print a greeting")

	app.Configure(settings)

	app.Root(func(command *cobra.Command) {
		command.Use = "greet [NAME]"
		command.Args = cobra.MaximumNArgs(1)
		command.RunE = lifecycle.Action(func(_ context.Context, current *lifecycle.Context, arguments []string) error {
			target := "world"
			if len(arguments) > 0 {
				target = arguments[0]
			}
			fmt.Fprintf(current.Output, "%s, %s\n", greeting.From(current.Values()), target)
			return nil
		})
	})

	return app
}

func main() {
	program().Execute()
}
