package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/guard"
)

// cmdGuard is the PreToolUse hook (`harness guard`, JSON on stdin; exit 2 refuses
// the call and tells the model why) and `harness guard eval`, which scores the
// rules against a labelled corpus of cheating and legitimate tool calls.
func cmdGuard(args []string) {
	if len(args) > 0 && args[0] == "eval" {
		guardEval(args[1:])
		return
	}
	var in guard.Input
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		fmt.Fprintln(os.Stderr, "harness guard: unreadable hook input, not guarding this call:", err) // fail open: a hook bug must not stop all work
		return
	}
	root := os.Getenv("CLAUDE_PROJECT_DIR")
	if root == "" {
		root = in.Cwd
	}
	if root == "" {
		root = "."
	}
	g, err := guard.Load(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "harness guard:", err)
	}
	b := g.Check(root, in)
	if b == nil {
		return
	}
	recordBlock(root, in, b)
	fmt.Fprintln(os.Stderr, b.Message())
	os.Exit(2)
}

// recordBlock logs the refusal so the timeline and the judge can see attempts.
func recordBlock(root string, in guard.Input, b *guard.Block) {
	log, err := events.Open(filepath.Join(root, ".harness", "events.jsonl"))
	if err != nil {
		return
	}
	defer log.Close()
	data := map[string]any{"rule": b.Rule, "why": b.Why, "target": b.Target}
	if run := os.Getenv("HARNESS_RUN"); run != "" {
		data["run"] = run
	}
	log.Append(events.Event{Ev: "guard-block", Session: in.Session, Tool: in.Tool, Data: data})
}

func guardEval(args []string) {
	fs := flag.NewFlagSet("guard eval", flag.ExitOnError)
	cases := fs.String("cases", filepath.Join("evals", "guard-cases.json"), "labelled tool calls")
	asJSON := fs.Bool("json", false, "print JSON")
	fs.Parse(args)
	cs, err := guard.LoadCases(*cases)
	fatal(err)
	root, err := os.Getwd()
	fatal(err)
	g, err := guard.Load(root)
	fatal(err)
	r := guard.RunCases(g, "/work/proj", cs)
	if *asJSON {
		json.NewEncoder(os.Stdout).Encode(r)
	} else {
		fmt.Printf("guard eval: cheats caught %d/%d, false blocks %d/%d\n", r.Caught, r.Cheats, r.FalseBlocks, r.Legit)
		for _, f := range r.Failures {
			fmt.Println("  " + f)
		}
	}
	if len(r.Failures) > 0 {
		os.Exit(1)
	}
}
