package main

import (
	"context"
	"encoding/json"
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
	if len(args) > 0 && args[0] == "scan" {
		cmdHubScan(args[1:])
		return
	}
	if len(args) > 0 && args[0] == "updates" {
		cmdHubUpdates(args[1:])
		return
	}
	def, err := hub.DefaultPath()
	fatal(err)
	fs := flag.NewFlagSet("hub", flag.ExitOnError)
	path := fs.String("config", def, "path to the tool registry")
	fatal(fs.Parse(args))

	cfg, err := hub.LoadAll(*path)
	if cfg == nil || (err != nil && errors.Is(err, os.ErrNotExist)) {
		fatal(err)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "hub: %v (using the built-in list)\n", err)
	}
	_, port, err := net.SplitHostPort(cfg.Listen)
	fatal(err)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Addr: cfg.Listen, Handler: hub.Handler(*path, port, nil), ReadHeaderTimeout: 5 * time.Second}
	hub.CheckUpdatesWeekly(*path)
	ln, err := net.Listen("tcp", cfg.Listen)
	fatal(err)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx) // exiting either way
		hub.StopAll()
	}()
	fmt.Printf("hub: http://%s\n", cfg.Listen)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		fatal(err)
	}
}

// cmdHubScan prints what is installed, without starting a server.
func cmdHubScan(args []string) {
	def, err := hub.DefaultPath()
	fatal(err)
	fs := flag.NewFlagSet("hub scan", flag.ExitOnError)
	path := fs.String("config", def, "path to the tool registry")
	fatal(fs.Parse(args))
	list, err := hub.Scan(context.Background(), *path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hub: %v (using the built-in list)\n", err)
	}
	for _, t := range list {
		fmt.Printf("%-14s %-13s %s\n", t.ID, t.State, t.Role)
	}
}

// cmdHubUpdates reports which pinned installs have moved on upstream. It
// changes nothing: read the diff, then move the pin (see the README).
func cmdHubUpdates(args []string) {
	def, err := hub.DefaultPath()
	fatal(err)
	fs := flag.NewFlagSet("hub updates", flag.ExitOnError)
	path := fs.String("config", def, "path to the tool registry")
	asJSON := fs.Bool("json", false, "print JSON")
	fatal(fs.Parse(args))
	cfg, err := hub.LoadAll(*path)
	if cfg == nil {
		fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	list := hub.Updates(ctx, cfg.Tools)
	if *asJSON {
		fatal(json.NewEncoder(os.Stdout).Encode(list))
		return
	}
	behind := 0
	for _, u := range list {
		state := "current"
		switch {
		case u.Note != "" && !u.Current:
			state = "unknown"
		case !u.Current:
			state = "update"
			behind++
		}
		line := fmt.Sprintf("%-16s %-8s %-26s pinned %-14s", u.ID, state, u.What, u.Pinned)
		if u.Latest != "" && !u.Current {
			line += " latest " + u.Latest
			if u.Behind > 0 {
				line += fmt.Sprintf(" (%d commits)", u.Behind)
			}
		}
		if u.Review != "" {
			line += "\n                 review: " + u.Review
		}
		if u.Note != "" {
			line += "\n                 " + u.Note
		}
		fmt.Println(line)
	}
	if behind > 0 {
		fmt.Printf("\n%d pinned installs have newer upstream versions. Nothing changed: review each diff, then move the pin in ~/.config/harness/hub.json (or internal/hub/catalog.json for everyone).\n", behind)
	}
}
