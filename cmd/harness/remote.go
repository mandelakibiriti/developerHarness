package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/storesync"
)

// cmdRemote is `harness remote list|set|remove|import`: where this install sends backups and agent
// sessions, kept in the local remotes file (config.LocalPath), never in harness.json or the repo.
// Tokens are read from stdin (--token -) so they stay out of shell history and off the screen.
func cmdRemote(args []string) {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	fs := flag.NewFlagSet("remote "+args[0], flag.ExitOnError)
	url := fs.String("url", "", "set: the remote's address (https)")
	project := fs.String("project", "", "set: the name this project goes by there")
	token := fs.String("token", "", "set: - to read the token from stdin; empty keeps the saved one")
	bypass := fs.String("bypass", "", "set: - to read a Vercel bypass secret from stdin; empty keeps the saved one")
	configPath := fs.String("config", "harness.json", "path to harness.json")
	kind := ""
	rest := args[1:]
	if args[0] != "list" && args[0] != "import" {
		if len(rest) == 0 || (rest[0] != "store" && rest[0] != "planner") {
			fatal(fmt.Errorf("say which remote: store or planner"))
		}
		kind, rest = rest[0], rest[1:]
	}
	fs.Parse(rest)
	_, _, cfgPath := gateProject(*configPath)
	lp, err := config.LocalFor(cfgPath)
	fatal(err)
	slot := func(k string) **config.Remote {
		if k == "store" {
			return &lp.Store
		}
		return &lp.Planner
	}
	switch args[0] {
	case "list":
		for _, k := range []string{"store", "planner"} {
			if r := *slot(k); r != nil {
				fmt.Printf("%-8s %s as %s · token %s\n", k, r.URL, r.Project, saved(r.Token))
			} else {
				fmt.Printf("%-8s not set\n", k)
			}
		}
		fmt.Println("kept in", config.LocalPath())
		return
	case "set":
		cur := *slot(kind)
		r := &config.Remote{}
		if cur != nil {
			*r = *cur
		}
		if *url != "" {
			r.URL = *url
		}
		if *project != "" {
			r.Project = *project
		}
		in := bufio.NewReader(os.Stdin)
		if *token == "-" {
			r.Token = readLine(in)
			fatal(storesync.CheckSavedToken(kind, r.Token))
		}
		if *bypass == "-" {
			r.Bypass = readLine(in)
		}
		*slot(kind) = r
	case "remove":
		*slot(kind) = nil
	case "import":
		raw, err := config.Raw(cfgPath)
		fatal(err)
		if raw.Store == nil && raw.Planner == nil {
			fmt.Println("harness.json has no store or planner block: nothing to import")
			return
		}
		if raw.Store != nil && lp.Store == nil {
			lp.Store = &config.Remote{URL: raw.Store.URL, Project: raw.Store.Project}
		}
		if raw.Planner != nil && lp.Planner == nil {
			lp.Planner = &config.Remote{URL: raw.Planner.URL, Project: raw.Planner.Project}
		}
	default:
		usage()
		os.Exit(2)
	}
	fatal(config.SaveLocal(cfgPath, lp))
	fmt.Println("saved to", config.LocalPath())
	if args[0] == "import" {
		fmt.Println("now delete the store and planner blocks from harness.json, then add tokens with `harness remote set store --token -`")
	}
	fmt.Println("restart the harness (harness down && harness up) for it to take effect")
}

func readLine(in *bufio.Reader) string {
	s, _ := in.ReadString('\n')
	return strings.TrimSpace(s)
}

func saved(s string) string {
	if s == "" {
		return "not saved (from the environment, if set)"
	}
	return "saved"
}
