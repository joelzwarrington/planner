// Command plannerd is a server that syncs planner's tasks and events.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"joelw.dev/planner/cmd/internal/command"
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/db"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/server"
	"joelw.dev/planner/internal/theme"
)

const shutdownTimeout = 15 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := command.Execute(ctx, newCommand(), theme.Default()); err != nil {
		os.Exit(1)
	}
}

func newCommand() *cobra.Command {
	var addr, publicURL, database string
	config := server.Config{SignupCode: os.Getenv("PLANNERD_SIGNUP_CODE")}
	cmd := &cobra.Command{
		Use:   "plannerd",
		Short: "Sync planner's tasks and events between computers",
		Long: `Sync planner's tasks and events between computers.

It serves HTTP, so use a proxy that adds HTTPS unless it's only for this computer.

Environment variables:
  PLANNERD_SIGNUP_CODE  code that's needed to create an account
  OTEL_*                where to export telemetry to, such as OTEL_EXPORTER_OTLP_ENDPOINT`,
		Example:       `  plannerd --url https://planner.example.com --client-ip-header X-Forwarded-For`,
		Version:       planner.Version(),
		Args:          command.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var err error
			if config.URL, err = api.ParseURL(publicURL); err != nil {
				return fmt.Errorf("--url: %w", err)
			}
			return serve(cmd.Context(), addr, database, config)
		},
	}
	cmd.PersistentFlags().StringVar(&database, "db", "plannerd.db", "database file, created if it doesn't exist")
	flags := cmd.Flags()
	flags.StringVar(&addr, "addr", "localhost:8080", "address to listen on")
	flags.StringVar(&publicURL, "url", "http://localhost:8080", "address that users connect to")
	flags.StringVar(&config.PasskeyDomain, "passkey-domain", "", "domain that passkeys belong to, if not the host of --url but one that it's in")
	flags.IntVar(&config.MaxUsers, "max-users", 100, "number of accounts that can be created")
	flags.StringVar(&config.ClientIPHeader, "client-ip-header", "", "header that your proxy sets to the client's IP address, for rate limits")
	cmd.AddCommand(&cobra.Command{
		Use:   "backup <file>",
		Short: "Copy the database to a new file, even while the server is running",
		Args:  command.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return db.Backup(cmd.Context(), database, args[0])
		},
	})
	return cmd
}

func serve(ctx context.Context, addr, database string, config server.Config) (err error) {
	logger, shutdownTelemetry, err := server.SetupTelemetry(ctx, os.Stderr)
	if err != nil {
		return err
	}
	// This has to be last, to export what happens while shutting down.
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if e := shutdownTelemetry(ctx); e != nil {
			fmt.Fprintln(os.Stderr, "plannerd: exporting telemetry:", e)
		}
	}()

	store, err := db.Open(ctx, database)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	config.Logger = logger
	handler, err := server.New(store, config)
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	logger.InfoContext(ctx, "listening", "address", listener.Addr().String(), "url", config.URL)

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(stopCtx)
}
