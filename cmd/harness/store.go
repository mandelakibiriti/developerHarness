package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/proc"
	"github.com/devex/harness/internal/storesync"
)

// cmdStore is `harness store sync|status|pull`, the client of harness-store.
func cmdStore(args []string) {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	fs := flag.NewFlagSet("store "+args[0], flag.ExitOnError)
	from := fs.String("from", "", "pull: the project whose gates to propose here")
	configPath := fs.String("config", "harness.json", "path to harness.json")
	fs.Parse(args[1:])
	cfg, root, _ := gateProject(*configPath)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	switch args[0] {
	case "sync":
		st, err := storesync.Sync(ctx, root, cfg)
		fatal(err)
		fmt.Printf("synced %s to %s (revision %s)\n", cfg.Store.Project, cfg.Store.URL, st.Revision)
	case "status":
		fmt.Println(storeStatus(root, cfg))
	case "pull":
		if *from == "" {
			fatal(fmt.Errorf("--from <project> is required"))
		}
		got, err := storesync.Pull(ctx, root, cfg, *from)
		fatal(err)
		fmt.Printf("proposed %d gate(s) from %s: %s\nreview them with: harness gate approve\n", len(got), *from, strings.Join(got, ", "))
	default:
		usage()
		os.Exit(2)
	}
}

func storeStatus(root string, cfg *config.Config) string {
	if cfg.Store == nil {
		return "store: off (nothing leaves this machine)"
	}
	st := storesync.ReadState(root)
	switch {
	case st.At == "":
		return fmt.Sprintf("store: %s as %s, never synced", cfg.Store.URL, cfg.Store.Project)
	case st.Error != "":
		return fmt.Sprintf("store: last sync FAILED at %s: %s (nothing is lost; `harness store sync` retries)", st.At, st.Error)
	}
	return fmt.Sprintf("store: %s as %s, synced %s, revision %s", cfg.Store.URL, cfg.Store.Project, st.At, st.Revision)
}

// syncInBackground starts a detached `harness store sync`, so a slow or dead store
// never delays a gate. The outcome is kept for `harness doctor` and `store status`.
func syncInBackground(cfg *config.Config, cfgPath string) {
	if cfg.Store == nil {
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	abs, err := filepath.Abs(cfgPath)
	if err != nil {
		return
	}
	c := exec.Command(self, "store", "sync", "--config", abs)
	proc.Group(c) // survives this process and its terminal's Ctrl-C
	if c.Start() == nil {
		_ = c.Process.Release()
	}
}
