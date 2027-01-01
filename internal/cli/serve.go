package cli

import (
	"context"
	"flag"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/DoNotBugPlz/rally/internal/server"
)

func init() {
	command(&Command{Name: "serve", Summary: "Run the Rally HTTP server", Order: 90, Run: runServe})
}

func runServe(args []string, out io.Writer) error {
	fs := flags("serve", out)
	var cfg server.Config
	fs.StringVar(&cfg.Listen, "listen", "127.0.0.1:8080", "listen address (port 0 picks an ephemeral port)")
	fs.StringVar(&cfg.Data, "data", "", "path to the SQLite database file (required)")
	fs.StringVar(&cfg.Key, "key", "", "server opening key; defaults to RALLY_KEY env var (avoid passing secrets on argv on shared hosts)")
	fs.DurationVar(&cfg.WaitLimit, "wait-limit", 9*time.Minute, "maximum duration to hold a /v1/wait request")
	fs.DurationVar(&cfg.KeepAlive, "keepalive", time.Minute, "interval between keepalive spaces during /v1/wait (0 disables)")
	if err := parse(fs, args); err != nil {
		return err
	}
	keySet := false
	fs.Visit(func(f *flag.Flag) { keySet = keySet || f.Name == "key" })
	if !keySet {
		cfg.Key = os.Getenv("RALLY_KEY")
	}
	if cfg.Key == "" {
		return usageError{"missing server key: pass --key or set RALLY_KEY"}
	}
	if err := required("data", cfg.Data); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, cfg, out)
}
