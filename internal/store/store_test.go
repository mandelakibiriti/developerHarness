package store

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/devex/harness/internal/store/storetest"
	pb "github.com/devex/harness/internal/store/storev1"
	"github.com/devex/harness/internal/store/storev1/storev1connect"
)

const tok = "unit-token-unit-token-unit-token"

type bearer struct{}

func (bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+tok)
	return http.DefaultTransport.RoundTrip(r)
}

func start(t *testing.T) (storev1connect.StandardsServiceClient, *httptest.Server) {
	t.Helper()
	s, err := New(storetest.DSN(t), tok)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s)
	t.Cleanup(func() { srv.Close(); s.Close() })
	return storev1connect.NewStandardsServiceClient(&http.Client{Transport: bearer{}}, srv.URL), srv
}

func run(id, task, version string, pass bool, score float64) *pb.Run {
	return &pb.Run{Id: id, Task: task, HarnessVersion: version, Pass: pass, Score: score, Seconds: 10, At: "2026-01-02T03:04:05Z"}
}

func verdict(id, gate, result, key string, remembered bool) *pb.Verdict {
	return &pb.Verdict{Id: id, Gate: gate, Result: result, Key: key, Seconds: 2, At: "2026-01-02T03:04:05Z", Remembered: remembered}
}

func TestInsightsPoolProjectsAndFlagFlakyGates(t *testing.T) {
	c, _ := start(t)
	ctx := context.Background()
	for _, p := range []string{"a", "b"} {
		if _, err := c.RecordVerdicts(ctx, connect.NewRequest(&pb.RecordVerdictsRequest{Project: p, Verdicts: []*pb.Verdict{
			verdict("1", "unit", "pass", "k-"+p, false),
			verdict("2", "unit", "fail", "k-"+p, false), // same tree, both answers: flaky
			verdict("3", "unit", "pass", "k-"+p, true),
			verdict("4", "lint", "fail", "l-"+p, false),
		}})); err != nil {
			t.Fatal(err)
		}
	}
	for i, p := range []string{"a", "b"} {
		if _, err := c.RecordRuns(ctx, connect.NewRequest(&pb.RecordRunsRequest{Project: p, Runs: []*pb.Run{
			run("r1", "t", "v1", true, 80), run("r2", "t", "v1", false, 40), run("r3", "t", "v2", true, 90+float64(i))}})); err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.GetInsights(ctx, connect.NewRequest(&pb.GetInsightsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	g := map[string]*pb.GateInsight{}
	for _, x := range got.Msg.Gates {
		g[x.Gate] = x
	}
	if u := g["unit"]; u == nil || u.Projects != 2 || u.Ran != 4 || u.Failed != 2 || u.Reused != 2 || u.Flaky != 2 {
		t.Fatalf("unit: %+v", u)
	}
	if l := g["lint"]; l == nil || l.Failed != 2 || l.Flaky != 0 {
		t.Fatalf("lint: %+v", l)
	}
	v := map[string]*pb.VersionInsight{}
	for _, x := range got.Msg.Versions {
		v[x.HarnessVersion] = x
	}
	if a := v["v1"]; a == nil || a.Runs != 4 || a.Passed != 2 || a.Projects != 2 || a.MeanScore != 60 {
		t.Fatalf("v1: %+v", a)
	}
	if b := v["v2"]; b == nil || b.Runs != 2 || b.MeanScore != 90.5 {
		t.Fatalf("v2: %+v", b)
	}
}

func TestResendingAddsNothing(t *testing.T) {
	c, _ := start(t)
	ctx := context.Background()
	req := &pb.RecordRunsRequest{Project: "a", Runs: []*pb.Run{run("r1", "t", "v1", true, 1)}}
	for want := int32(1); want >= 0; want-- {
		r, err := c.RecordRuns(ctx, connect.NewRequest(req))
		if err != nil || r.Msg.Added != want {
			t.Fatalf("added %v, want %d (%v)", r, want, err)
		}
	}
}

func TestDeletingAProjectRemovesItsInfluenceAndOnlyIts(t *testing.T) {
	c, _ := start(t)
	ctx := context.Background()
	pub := func(p string) {
		if _, err := c.Publish(ctx, connect.NewRequest(&pb.PublishRequest{Project: p, Items: []*pb.Item{{Kind: pb.Kind_KIND_RULES, Id: "r", Markdown: "x " + p}}})); err != nil {
			t.Fatal(err)
		}
		c.RecordVerdicts(ctx, connect.NewRequest(&pb.RecordVerdictsRequest{Project: p, Verdicts: []*pb.Verdict{verdict("1", "unit", "fail", "k", false)}}))
		c.RecordRuns(ctx, connect.NewRequest(&pb.RecordRunsRequest{Project: p, Runs: []*pb.Run{run("r", "t", "v"+p, false, 0)}}))
	}
	pub("stale")
	pub("good")
	r, err := c.DeleteProject(ctx, connect.NewRequest(&pb.DeleteProjectRequest{Project: "stale"}))
	if err != nil || r.Msg.Revisions != 1 || r.Msg.Verdicts != 1 || r.Msg.Runs != 1 {
		t.Fatalf("%v %v", r, err)
	}
	if _, err := c.GetStandards(ctx, connect.NewRequest(&pb.GetStandardsRequest{Project: "stale"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("standards survived: %v", err)
	}
	ins, _ := c.GetInsights(ctx, connect.NewRequest(&pb.GetInsightsRequest{}))
	if len(ins.Msg.Versions) != 1 || ins.Msg.Versions[0].HarnessVersion != "vgood" || ins.Msg.Gates[0].Projects != 1 {
		t.Fatalf("the deleted project still counts: %+v", ins.Msg)
	}
	if _, err := c.DeleteProject(ctx, connect.NewRequest(&pb.DeleteProjectRequest{Project: "stale"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("deleting twice: %v", err)
	}
	if _, err := c.DeleteProject(ctx, connect.NewRequest(&pb.DeleteProjectRequest{Project: "../x"})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("bad name: %v", err)
	}
}

func TestBadRunsAreRefused(t *testing.T) {
	c, _ := start(t)
	for name, r := range map[string]*pb.Run{
		"score over 100": run("1", "t", "v", true, 101),
		"no id":          run("", "t", "v", true, 1),
		"bad version":    run("1", "t", "v 1; drop", true, 1),
		"bad time":       {Id: "1", Task: "t", HarnessVersion: "v", At: "yesterday"},
	} {
		if _, err := c.RecordRuns(context.Background(), connect.NewRequest(&pb.RecordRunsRequest{Project: "p", Runs: []*pb.Run{r}})); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHomePageShowsPooledInsights(t *testing.T) {
	c, srv := start(t)
	ctx := context.Background()
	c.Publish(ctx, connect.NewRequest(&pb.PublishRequest{Project: "p", Items: []*pb.Item{{Kind: pb.Kind_KIND_RULES, Id: "r", Markdown: "x"}}}))
	c.RecordRuns(ctx, connect.NewRequest(&pb.RecordRunsRequest{Project: "p", Runs: []*pb.Run{run("1", "t", "abc123", true, 70)}}))
	r, _ := http.NewRequest("GET", srv.URL+"/", nil)
	r.SetBasicAuth("x", tok)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for n, _ := res.Body.Read(buf); n > 0; n, _ = res.Body.Read(buf) {
		b.Write(buf[:n])
	}
	if res.StatusCode != 200 || !strings.Contains(b.String(), "abc123") {
		t.Fatalf("%d %s", res.StatusCode, b.String())
	}
}
