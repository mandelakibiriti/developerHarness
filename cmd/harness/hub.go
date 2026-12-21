package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/devex/harness/internal/hub"
)

// cmdHub serves the machine-wide view until interrupted.
func cmdHub(args []string) {
	def, err := hub.DefaultPath()
	fatal(err)
	fs := flag.NewFlagSet("hub", flag.ExitOnError)
	path := fs.String("config", def, "path to the tool registry")
	fatal(fs.Parse(args))

	cfg, err := hub.Load(*path)
	if errors.Is(err, os.ErrNotExist) {
		fatal(fmt.Errorf("no registry at %s: copy hub.example.json there and edit it", *path))
	}
	fatal(err)
	_, port, err := net.SplitHostPort(cfg.Listen)
	fatal(err)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Addr: cfg.Listen, Handler: hub.Handler(*path, port), ReadHeaderTimeout: 5 * time.Second}
	ln, err := net.Listen("tcp", cfg.Listen)
	fatal(err)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx) // exiting either way
	}()
	fmt.Printf("hub: http://%s\n", cfg.Listen)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		fatal(err)
	}
}
