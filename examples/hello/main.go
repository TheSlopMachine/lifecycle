// Command hello is the reference program of lifecycle: a small HTTP
// server with typed settings, a configuration migration, its own text and
// one command of its own.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/TheSlopMachine/lifecycle"
	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/text"
)

// Build stamp, set with -ldflags "-X main.Version=v1.0.0 ...".
var (
	Version   = "dev"
	Commit    = "unknown"
	BuildTime = "unknown"
)

var settings = configuration.NewSchema()

var (
	host     = configuration.Add(settings, configuration.Host("HOST", "localhost", configuration.Description("hello.key.host")))
	port     = configuration.Add(settings, configuration.Port("PORT", 8080, configuration.Description("hello.key.port")))
	greeting = configuration.Add(settings, configuration.Text("GREETING", "Hello", configuration.Description("hello.key.greeting")))
)

// migrations carry old configuration files to the current shape. Version
// 1 gave every key the HELLO_ prefix; version 2 renamed the message key.
var migrations = []configuration.Migration{
	{Version: 1, Summary: "Prefix every key with HELLO_", Steps: []configuration.Step{configuration.AddPrefix()}},
	{Version: 2, Summary: "Rename HELLO_MESSAGE to HELLO_GREETING", Steps: []configuration.Step{
		configuration.Rename("HELLO_MESSAGE", "HELLO_GREETING"),
	}},
}

var catalog = text.Catalog{
	text.English: {
		"hello.summary":      "hello - the reference program of lifecycle",
		"hello.key.host":     "listen address",
		"hello.key.port":     "listen port",
		"hello.key.greeting": "first word of every answer",
		"hello.greet.short":  "Print the greeting for a name",
	},
	text.Russian: {
		"hello.summary":      "hello - эталонная программа lifecycle",
		"hello.key.host":     "адрес прослушивания",
		"hello.key.port":     "порт прослушивания",
		"hello.key.greeting": "первое слово каждого ответа",
		"hello.greet.short":  "Показать приветствие для имени",
	},
}

func program() lifecycle.Program {
	return lifecycle.Program{
		Name:        "hello",
		Summary:     "hello.summary",
		Repository:  "TheSlopMachine/lifecycle",
		HomebrewTap: "theslopmachine/packages",
		Build:       lifecycle.Build{Version: Version, Commit: Commit, Time: BuildTime},
		Settings:    settings,
		Migrations:  migrations,
		Text:        catalog,
		Serve:       serve,
		Commands:    []lifecycle.Command{{Group: lifecycle.GroupRun, New: newGreetCommand}},
	}
}

func main() {
	lifecycle.Execute(program())
}

func serve(ctx context.Context, run lifecycle.Run) error {
	address := configuration.JoinHostPort(host.From(run.Values), port.From(run.Values))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	word := greeting.From(run.Values)
	server := &http.Server{
		Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			fmt.Fprintf(writer, "%s, %s\n", word, request.URL.Query().Get("name"))
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := run.Ready(listener.Addr().String()); err != nil {
		return err
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		return err
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newGreetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "greet NAME",
		Short: text.T("hello.greet.short"),
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			current := lifecycle.ContextOf(command)
			fmt.Fprintf(current.Output, "%s, %s\n", greeting.From(current.Values()), arguments[0])
			return nil
		},
	}
}
