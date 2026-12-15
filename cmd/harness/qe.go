package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/qe"
)

// cmdQE runs the project's tests and records the result for the Quality tab
// (`harness qe run`), or lists the tests proposed before the code (`harness qe list`).
func cmdQE(args []string) {
	if len(args) == 0 || (args[0] != "run" && args[0] != "list") {
		fatal(fmt.Errorf("usage: harness qe run | list"))
	}
	fs := flag.NewFlagSet("qe", flag.ExitOnError)
	configPath := fs.String("config", "harness.json", "path to harness.json")
	fs.Parse(args[1:])
	cfg, root, cfgPath := gateProject(*configPath)

	props, err := qe.LoadProposals(root)
	fatal(err)
	if args[0] == "list" {
		last, _ := qe.ReadLatest(root)
		rows, unplanned := qe.Join(props, last)
		for _, r := range rows {
			fmt.Printf("%-9s %s  %s\n", r.Status, r.ID, r.What)
		}
		for _, t := range unplanned {
			fmt.Printf("%-9s %s  (not proposed)\n", t.Status, t.Name)
		}
		if len(rows)+len(unplanned) == 0 {
			fmt.Println("no tests proposed yet: open the Quality tab and press Propose tests")
		}
		return
	}

	res, err := qe.Run(context.Background(), root)
	fatal(err)
	fatal(qe.WriteLatest(root, res))
	appendRuntimeEvent(cfg, cfgPath, events.Event{Ev: "qe-run", Data: res.Point()})
	rows, unplanned := qe.Join(props, res)
	fmt.Printf("%d tests: %d passed, %d failed, %d skipped; coverage %.1f%% across %d module(s)\n",
		res.Total, res.Passed, res.Failed, res.Skipped, res.Coverage, res.Modules)
	pending := 0
	for _, r := range rows {
		if r.Status == "proposed" {
			pending++
		}
	}
	fmt.Printf("%d proposed test(s) not written yet, %d test(s) nobody proposed\n", pending, len(unplanned))
	if res.Failed > 0 {
		os.Exit(1)
	}
}
