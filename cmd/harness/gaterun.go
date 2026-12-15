package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/gate"
)

// cmdGateSub handles `harness gate run|list|propose|approve`. Gates are files in
// standards/gates: anyone may propose one, only a person at a terminal approves it,
// and run takes no command, so an agent cannot swap in a weaker check.
func cmdGateSub(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "run":
		gateRun(args[1:])
	case "list":
		gateList(args[1:])
	case "propose":
		gatePropose(args[1:])
	case "approve":
		gateApprove(args[1:])
	default:
		return false
	}
	return true
}

func gateProject(configPath string) (*config.Config, string, string) {
	wd, err := os.Getwd()
	fatal(err)
	cfgPath := upwards(wd, configPath)
	cfg, root := loadRoot(cfgPath)
	return cfg, root, cfgPath
}

// gateRun runs the named gates, or all of them. Exit: 0 all pass, 1 any fail,
// 3 none failed but one is unknown (could not say; never treated as green).
func gateRun(args []string) {
	fs := flag.NewFlagSet("gate run", flag.ExitOnError)
	name := fs.String("name", "", "gate id (default: every approved gate)")
	fresh := fs.Bool("fresh", false, "ignore a remembered verdict and run again")
	tail := fs.Int("tail", 30, "lines of output to show on a failure")
	configPath := fs.String("config", "harness.json", "path to harness.json")
	fs.Parse(args)
	cfg, root, cfgPath := gateProject(*configPath)
	defs, err := gate.List(root, false)
	fatal(err)
	want := fs.Args()
	if *name != "" {
		want = append(want, *name)
	}
	for _, w := range want {
		if !slices.ContainsFunc(defs, func(d gate.Def) bool { return d.ID == w }) {
			fatal(fmt.Errorf("no approved gate %q (see `harness gate list`). Gates take no command here: propose one with `harness gate propose --id %s --command \"…\"` and ask the human to approve it", w, w))
		}
	}
	if len(defs) == 0 {
		fatal(fmt.Errorf("this project has no approved gates: run `harness setup`, then `harness gate approve`"))
	}
	worst := gate.Pass
	for _, d := range defs {
		if len(want) > 0 && !slices.Contains(want, d.ID) {
			continue
		}
		v := runOne(cfg, root, cfgPath, d, *fresh, *tail)
		if v == gate.Fail || (v == gate.Unknown && worst == gate.Pass) {
			worst = v
		}
	}
	syncInBackground(cfg, cfgPath)
	os.Exit(verdictExit(worst))
}

func runOne(cfg *config.Config, root, cfgPath string, d gate.Def, fresh bool, tail int) gate.Verdict {
	key, kerr := gate.Key(root, d)
	if kerr == nil && !fresh {
		if v, ok := gate.Lookup(readLog(root), key); ok {
			// a distinct event: a re-served verdict is not a new pass for promotion to count
			appendRuntimeEvent(cfg, cfgPath, events.Event{Ev: "gate-cache", Data: map[string]any{"name": d.ID, "key": key, "result": string(v)}})
			fmt.Printf("gate %s: %s (remembered, nothing it depends on changed; --fresh to force)\n", d.ID, v)
			return v
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), d.Timeout)
	defer cancel()
	start := time.Now()
	res := gate.Run(ctx, filepath.Join(root, d.Cwd), []string{"sh", "-c", d.Command})
	secs := time.Since(start).Seconds()

	data := map[string]any{"name": d.ID, "result": string(res.Verdict), "seconds": secs, "command": d.Command}
	if kerr == nil {
		// files edited while the check ran: the verdict belongs to neither tree
		if after, err := gate.Key(root, d); err != nil || after != key {
			kerr = fmt.Errorf("files changed while the gate ran")
		}
	}
	logFile := filepath.Join(root, ".harness", "gates", d.ID+".log")
	if kerr == nil {
		data["key"] = key
		logFile = gate.LogPath(root, key)
	} else {
		data["note"] = "not remembered: " + kerr.Error()
	}
	if res.Err != "" {
		data["error"] = res.Err
	}
	if os.MkdirAll(filepath.Dir(logFile), 0o755) == nil && os.WriteFile(logFile, []byte(res.Output), 0o600) == nil {
		data["output"] = logFile
	}
	appendRuntimeEvent(cfg, cfgPath, events.Event{Ev: "gate", Data: data})

	fmt.Printf("gate %s: %s in %.1fs", d.ID, res.Verdict, secs)
	if res.Err != "" {
		fmt.Printf(" (%s)", res.Err)
	}
	fmt.Println()
	if res.Verdict != gate.Pass {
		lines := strings.Split(strings.TrimRight(res.Output, "\n"), "\n")
		fmt.Println(strings.Join(lines[max(0, len(lines)-tail):], "\n"))
		fmt.Println("full output:", logFile)
	}
	return res.Verdict
}

func gateList(args []string) {
	fs := flag.NewFlagSet("gate list", flag.ExitOnError)
	configPath := fs.String("config", "harness.json", "path to harness.json")
	fs.Parse(args)
	_, root, _ := gateProject(*configPath)
	for _, proposed := range []bool{false, true} {
		defs, err := gate.List(root, proposed)
		fatal(err)
		for _, d := range defs {
			status := "approved"
			if proposed {
				status = "PROPOSED"
			}
			fmt.Printf("%-9s %-20s %s\n", status, d.ID, d.Command)
		}
	}
}

func gatePropose(args []string) {
	fs := flag.NewFlagSet("gate propose", flag.ExitOnError)
	d := gate.Def{Cache: true}
	fs.StringVar(&d.ID, "id", "", "gate id, e.g. api-contract")
	fs.StringVar(&d.Command, "command", "", "shell command; exit 0 is a pass")
	fs.StringVar(&d.Cwd, "cwd", "", "folder to run in, relative to the project")
	fs.StringVar(&d.Toolchain, "toolchain", "", "command whose output expires a remembered verdict, e.g. \"go version\"")
	fs.StringVar(&d.Why, "why", "", "the outcome this gate protects (markdown)")
	inputs := fs.String("inputs", "", "comma-separated globs the verdict depends on (default: every file)")
	uncached := fs.Bool("no-cache", false, "never remember the verdict (flaky or network checks)")
	fs.DurationVar(&d.Timeout, "timeout", 0, "verdict is unknown after this (default 10m)")
	configPath := fs.String("config", "harness.json", "path to harness.json")
	fs.Parse(args)
	if d.ID == "" || d.Command == "" || d.Why == "" {
		fatal(fmt.Errorf("--id, --command and --why are required"))
	}
	for _, g := range strings.Split(*inputs, ",") {
		if g = strings.TrimSpace(g); g != "" {
			d.Inputs = append(d.Inputs, g)
		}
	}
	d.Cache = !*uncached
	_, root, _ := gateProject(*configPath)
	changed, err := gate.Propose(root, d)
	fatal(err)
	if !changed {
		fmt.Printf("gate %s already says exactly this\n", d.ID)
		return
	}
	fmt.Printf("proposed %s/%s.proposed.md. It does not run until a person types: harness gate approve %s\n", gate.Dir, d.ID, d.ID)
}

func gateApprove(args []string) {
	fs := flag.NewFlagSet("gate approve", flag.ExitOnError)
	configPath := fs.String("config", "harness.json", "path to harness.json")
	fs.Parse(args)
	cfg, root, cfgPath := gateProject(*configPath)
	if !isTerminal() {
		fatal(fmt.Errorf("approving a gate is a human decision: run this yourself in a terminal"))
	}
	if n := approveGates(cfg, root, cfgPath, bufio.NewReader(os.Stdin), fs.Args()); n > 0 {
		syncInBackground(cfg, cfgPath)
	}
}

// approveGates shows each proposal (all of them when ids is empty) next to what it
// replaces and asks.
func approveGates(cfg *config.Config, root, cfgPath string, in *bufio.Reader, ids []string) int {
	proposed, err := gate.List(root, true)
	fatal(err)
	live, err := gate.List(root, false)
	fatal(err)
	n := 0
	for _, d := range proposed {
		if len(ids) > 0 && !slices.Contains(ids, d.ID) {
			continue
		}
		fmt.Printf("\n── gate %s ──\n", d.ID)
		for _, old := range live {
			if old.ID == d.ID {
				fmt.Printf("REPLACES:\n%s\nWITH:\n", old.Markdown())
			}
		}
		fmt.Print(d.Markdown())
		if a := ask(in, "approve this gate? [y/N]"); !strings.EqualFold(a, "y") && !strings.EqualFold(a, "yes") {
			fmt.Println("left as a proposal")
			continue
		}
		fatal(gate.Approve(root, d.ID))
		appendRuntimeEvent(cfg, cfgPath, events.Event{Ev: "gate-approved", Data: map[string]any{"name": d.ID, "sum": d.Sum()}})
		fmt.Println("approved")
		n++
	}
	if n == 0 && len(proposed) == 0 {
		fmt.Println("no proposed gates")
	}
	return n
}

func isTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// ask prints q and returns one trimmed line ("" at end of input).
func ask(in *bufio.Reader, q string) string {
	fmt.Print(q + " ")
	s, _ := in.ReadString('\n')
	return strings.TrimSpace(s)
}

func verdictExit(v gate.Verdict) int {
	switch v {
	case gate.Pass:
		return 0
	case gate.Fail:
		return 1
	}
	return 3
}

// upwards finds the default config in a parent directory, so an agent working in a
// subfolder can still call the gate. An explicit --config path is left alone.
func upwards(from, path string) string {
	if path != "harness.json" {
		return path
	}
	for d := from; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, path)); err == nil {
			return filepath.Join(d, path)
		}
		if filepath.Dir(d) == d {
			return path
		}
	}
}
