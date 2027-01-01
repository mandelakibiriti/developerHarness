package qe

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const stream = `{"Action":"run","Package":"m/a","Test":"TestOk"}
{"Action":"pass","Package":"m/a","Test":"TestOk","Elapsed":0.5}
{"Action":"run","Package":"m/a","Test":"TestBad"}
{"Action":"fail","Package":"m/a","Test":"TestBad","Elapsed":0.1}
{"Action":"skip","Package":"m/a","Test":"TestSkip","Elapsed":0}
{"Action":"fail","Package":"m/a","Elapsed":0.7}
{"Action":"fail","Package":"m/b","Elapsed":0}
not json
`

func TestParseStreamCountsEachTestOnceAndFlagsBrokenPackages(t *testing.T) {
	got := parseStream(strings.NewReader(stream))
	by := map[string]Test{}
	for _, x := range got {
		by[x.Name] = x
	}
	if by["TestOk"].Status != "pass" || by["TestBad"].Status != "fail" || by["TestSkip"].Status != "skip" {
		t.Fatalf("%+v", got)
	}
	if by["TestOk"].Secs != 0.5 {
		t.Fatal("seconds lost")
	}
	// m/a already has a named failure; only m/b failed with no test to blame.
	if len(got) != 4 || by["m/b (package did not run)"].Status != "fail" {
		t.Fatalf("%+v", got)
	}
}

func TestCoverageIsStatementWeighted(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.out")
	os.WriteFile(p, []byte("mode: set\na.go:1.1,2.2 3 1\na.go:3.1,4.2 1 0\n"), 0o644)
	if c := coverage(p); c != 75 {
		t.Fatal(c)
	}
	if c := coverage(filepath.Join(t.TempDir(), "none")); c != 0 {
		t.Fatal(c)
	}
}

func TestProposalsRoundTripAndNeverOverwrite(t *testing.T) {
	root := t.TempDir()
	p := Proposal{ID: "TestCheckoutPays", What: "A customer can pay.", Covers: "docs/prd.md", Kind: "e2e"}
	if err := Save(root, p); err != nil {
		t.Fatal(err)
	}
	if err := Save(root, Proposal{ID: "TestCheckoutPays", What: "other"}); err == nil {
		t.Fatal("overwrote a proposal")
	}
	for _, bad := range []string{"", "../x", "a b", "a/b"} {
		if Save(root, Proposal{ID: bad, What: "x"}) == nil {
			t.Fatalf("accepted id %q", bad)
		}
	}
	got, err := LoadProposals(root)
	if err != nil || len(got) != 1 || got[0] != p {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestHumanizeAndDocs(t *testing.T) {
	if h := humanize("TestHandlerRefusesToRunUnconfigured"); h != "Handler refuses to run unconfigured" {
		t.Fatal(h)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a_test.go"), []byte("package a\n\nimport \"testing\"\n\n// TestX proves x works.\n// More detail.\nfunc TestX(t *testing.T) {}\n\nfunc TestY(t *testing.T) {}\n"), 0o644)
	d := docs(dir)
	if d["TestX"] != "proves x works." || d["TestY"] != "" {
		t.Fatalf("%q", d)
	}
}

func TestRunRecordsPassFailAndCoverageOfARealModule(t *testing.T) {
	root := t.TempDir()
	w := func(name, body string) { os.WriteFile(filepath.Join(root, name), []byte(body), 0o644) }
	w("go.mod", "module m\n\ngo 1.21\n")
	w("a.go", "package m\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Unused() int { return 1 }\n")
	w("a_test.go", "package m\n\nimport \"testing\"\n\n// TestAdd adds two numbers.\nfunc TestAdd(t *testing.T) { if Add(1, 2) != 3 { t.Fatal() } }\n\nfunc TestBroken(t *testing.T) { t.Fatal(\"no\") }\n")
	res, err := Run(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 || res.Passed != 1 || res.Failed != 1 {
		t.Fatalf("%+v", res)
	}
	if res.Coverage <= 0 || res.Coverage >= 100 {
		t.Fatalf("coverage %v", res.Coverage)
	}
	var add Test
	for _, x := range res.Tests {
		if x.Name == "TestAdd" {
			add = x
		}
	}
	if add.What != "adds two numbers." || add.Status != "pass" {
		t.Fatalf("%+v", add)
	}
	// what ran, where, and how it ended, so the tab can show it
	if len(res.Runs) != 1 || res.Runs[0].Dir != "." || res.Runs[0].Exit != 1 || !strings.HasPrefix(res.Runs[0].Command, "go test -json") {
		t.Fatalf("%+v", res.Runs)
	}
	for _, x := range res.Tests {
		if x.Name == "TestBroken" && (!strings.Contains(x.Output, "no") || x.Module != ".") {
			t.Fatalf("%+v", x)
		}
	}
}

const outStream = `{"Action":"output","Package":"m/a","Test":"TestBad","Output":"=== RUN   TestBad\n"}
{"Action":"output","Package":"m/a","Test":"TestBad","Output":"    a_test.go:9: want 2, got 3\n"}
{"Action":"fail","Package":"m/a","Test":"TestBad","Elapsed":0.1}
{"ImportPath":"m/b","Action":"build-output","Output":"b.go:3:1: syntax error\n"}
{"Action":"output","Package":"m/b","Output":"FAIL\tm/b [build failed]\n"}
{"Action":"fail","Package":"m/b","Elapsed":0}
`

func TestParseStreamKeepsEachTestsOutput(t *testing.T) {
	by := map[string]Test{}
	for _, x := range parseStream(strings.NewReader(outStream)) {
		by[x.Name] = x
	}
	if !strings.Contains(by["TestBad"].Output, "want 2, got 3") {
		t.Fatalf("%q", by["TestBad"].Output)
	}
	if o := by["m/b (package did not run)"].Output; !strings.Contains(o, "syntax error") || !strings.Contains(o, "build failed") {
		t.Fatalf("%q", o)
	}
	if got := tail(strings.Repeat("x", maxOutput+10), maxOutput); len(got) > maxOutput+len("…\n") || !strings.HasPrefix(got, "…") {
		t.Fatalf("not trimmed: %d", len(got))
	}
}

func TestRunWithoutAGoModuleSaysSo(t *testing.T) {
	if _, err := Run(context.Background(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "no Go module") {
		t.Fatal(err)
	}
}

func TestStatusJoinsProposalsToResults(t *testing.T) {
	res := Result{Tests: []Test{{Name: "TestA", Status: "pass"}, {Name: "TestB/sub", Parent: "TestB", Status: "fail", Output: "boom", Module: "sub"}, {Name: "TestC", Status: "pass"}}}
	props := []Proposal{{ID: "TestA"}, {ID: "TestB"}, {ID: "TestNotBuilt"}}
	rows, unplanned := Join(props, res)
	want := []string{"pass", "fail", "proposed"}
	for i, r := range rows {
		if r.Status != want[i] {
			t.Fatalf("%d %+v", i, r)
		}
	}
	if rows[1].Output != "boom" || rows[1].Module != "sub" {
		t.Fatalf("output not joined: %+v", rows[1])
	}
	if len(unplanned) != 1 || unplanned[0].Name != "TestC" {
		t.Fatalf("%+v", unplanned)
	}
}

func TestProposalWithoutCoversOrKindKeepsOnlyItsText(t *testing.T) {
	root := t.TempDir()
	if err := Save(root, Proposal{ID: "TestBare", What: "Just the text."}); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadProposals(root)
	if len(got) != 1 || got[0].What != "Just the text." {
		t.Fatalf("%+v", got)
	}
	// a file written by hand with an empty header must read the same way
	os.WriteFile(filepath.Join(dir(root), "TestHand.md"), []byte("---\n---\n\nBy hand.\n"), 0o644)
	got, _ = LoadProposals(root)
	if got[0].ID != "TestBare" || got[1].What != "By hand." {
		t.Fatalf("%+v", got)
	}
}
