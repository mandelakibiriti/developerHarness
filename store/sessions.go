package store

import (
	"context"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	pb "github.com/devex/harness/store/storev1"
)

// Agent sessions: what the local harness's top-bar sessions ran with, spent
// and passed. No task text, labels or conversations reach the store.

const sessionSchema = `
CREATE TABLE IF NOT EXISTS agent_sessions (
  seq {SEQ}, project TEXT NOT NULL, id TEXT NOT NULL, agent TEXT NOT NULL, via TEXT NOT NULL, model TEXT NOT NULL,
  started_at TEXT NOT NULL, ended_at TEXT NOT NULL, tokens_in BIGINT NOT NULL, tokens_out BIGINT NOT NULL,
  cache_read BIGINT NOT NULL, cache_write BIGINT NOT NULL, cost_usd DOUBLE PRECISION NOT NULL, tokens_reported {BOOL} NOT NULL,
  evals INTEGER NOT NULL, evals_passed INTEGER NOT NULL, updated_at TEXT NOT NULL, UNIQUE(project, id));
CREATE INDEX IF NOT EXISTS agent_sessions_by_start ON agent_sessions(started_at);
CREATE TABLE IF NOT EXISTS app_agent_sessions (
  seq {SEQ}, user_id TEXT NOT NULL, project TEXT NOT NULL, id TEXT NOT NULL, agent TEXT NOT NULL, via TEXT NOT NULL, model TEXT NOT NULL,
  started_at TEXT NOT NULL, ended_at TEXT NOT NULL, tokens_in BIGINT NOT NULL, tokens_out BIGINT NOT NULL,
  cache_read BIGINT NOT NULL, cache_write BIGINT NOT NULL, cost_usd DOUBLE PRECISION NOT NULL, tokens_reported {BOOL} NOT NULL,
  evals INTEGER NOT NULL, evals_passed INTEGER NOT NULL, updated_at TEXT NOT NULL, UNIQUE(user_id, project, id));
CREATE INDEX IF NOT EXISTS app_agent_sessions_by_user ON app_agent_sessions(user_id, started_at)`

// Sessions have an owner. The store token's sessions (owner "") are the
// admin's own and live in agent_sessions; each account's, sent with its sync
// token, live in app_agent_sessions under its user id. Nobody sees another
// owner's sessions: not the admin, not another account.
type owner string

// scope returns the table and the condition that select one owner's rows.
func (o owner) scope() (table, cond string, args []any) {
	if o == "" {
		return "agent_sessions", "", nil
	}
	return "app_agent_sessions", " AND user_id = ?", []any{string(o)}
}

const (
	maxSessions     = 500 // per request, and per list
	defaultDays     = 30
	maxDays         = 366
	maxSessionUSD   = 1e6
	maxSessionToken = 1 << 50
)

var (
	sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	agentRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	viaRe       = regexp.MustCompile(`^[\pL\pN ()._:/+-]{0,80}$`)
	modelIDRe   = regexp.MustCompile(`^([A-Za-z0-9._:/@#+][A-Za-z0-9._:/@#+-]{0,199})?$`)
)

// utc normalizes an RFC 3339 time to UTC, whole seconds, so stored times sort
// as text and their first ten characters are the UTC day.
func utc(s string) (string, bool) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return "", false
	}
	return t.UTC().Format(time.RFC3339), true
}

func validSession(x *pb.AgentSession) bool {
	start, ok := utc(x.StartedAt)
	if !ok || !sessionIDRe.MatchString(x.Id) || !agentRe.MatchString(x.Agent) || !viaRe.MatchString(x.Via) || !modelIDRe.MatchString(x.Model) {
		return false
	}
	if x.EndedAt != "" {
		end, ok := utc(x.EndedAt)
		if !ok || end < start {
			return false
		}
	}
	for _, n := range []int64{x.TokensIn, x.TokensOut, x.CacheRead, x.CacheWrite} {
		if n < 0 || n > maxSessionToken {
			return false
		}
	}
	return x.CostUsd >= 0 && x.CostUsd < maxSessionUSD && x.Evals >= 0 && x.EvalsPassed >= 0 && x.EvalsPassed <= x.Evals
}

func (s *Server) RecordSessions(ctx context.Context, r *connect.Request[pb.RecordSessionsRequest]) (*connect.Response[pb.RecordSessionsResponse], error) {
	if !ValidName(r.Msg.Project) {
		return nil, bad("bad project name")
	}
	if len(r.Msg.Sessions) > maxSessions {
		return nil, bad("at most %d sessions per request", maxSessions)
	}
	for _, x := range r.Msg.Sessions {
		if !validSession(x) {
			return nil, bad("bad session %q", x.Id)
		}
	}
	o := ownerFrom(ctx)
	if o == "" { // project deletion and its block list belong to the admin's own projects
		if err := s.db.deleted(ctx, r.Msg.Project); err != nil {
			return nil, rpcErr(err)
		}
	}
	n, err := s.db.recordSessions(ctx, o, r.Msg.Project, r.Msg.Sessions)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&pb.RecordSessionsResponse{Saved: n}), nil
}

func (s *Server) ListSessions(ctx context.Context, r *connect.Request[pb.ListSessionsRequest]) (*connect.Response[pb.ListSessionsResponse], error) {
	if r.Msg.Project != "" && !ValidName(r.Msg.Project) {
		return nil, bad("bad project name")
	}
	out, err := s.db.sessions(ctx, ownerFrom(ctx), r.Msg.Project, r.Msg.Days)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(out), nil
}

// recordSessions adds sessions or replaces the stored copy: a session is sent
// again while it runs, and the latest copy is the truth.
func (d *db) recordSessions(ctx context.Context, o owner, project string, xs []*pb.AgentSession) (int32, error) {
	table, _, _ := o.scope()
	cols, vals, key := "", "", "project, id"
	if o != "" {
		cols, vals, key = "user_id,", "?,", "user_id, project, id"
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339)
	var saved int64
	for _, x := range xs {
		start, _ := utc(x.StartedAt)
		end := ""
		if x.EndedAt != "" {
			end, _ = utc(x.EndedAt)
		}
		args := []any{project, x.Id, x.Agent, x.Via, x.Model, start, end, x.TokensIn, x.TokensOut, x.CacheRead, x.CacheWrite, x.CostUsd,
			x.TokensReported, x.Evals, x.EvalsPassed, now}
		if o != "" {
			args = append([]any{string(o)}, args...)
		}
		res, err := tx.ExecContext(ctx, d.q(`INSERT INTO `+table+`(`+cols+`project,id,agent,via,model,started_at,ended_at,tokens_in,tokens_out,
			cache_read,cache_write,cost_usd,tokens_reported,evals,evals_passed,updated_at) VALUES(`+vals+`?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(`+key+`) DO UPDATE SET agent=excluded.agent, via=excluded.via, model=excluded.model,
			started_at=excluded.started_at, ended_at=excluded.ended_at, tokens_in=excluded.tokens_in, tokens_out=excluded.tokens_out,
			cache_read=excluded.cache_read, cache_write=excluded.cache_write, cost_usd=excluded.cost_usd,
			tokens_reported=excluded.tokens_reported, evals=excluded.evals, evals_passed=excluded.evals_passed, updated_at=excluded.updated_at`),
			args...)
		if err != nil {
			return 0, err
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			saved++
		}
	}
	return int32(saved), tx.Commit()
}

// sessions lists the newest sessions and adds up each UTC day, over the last
// `days` days by start.
func (d *db) sessions(ctx context.Context, o owner, project string, days int32) (*pb.ListSessionsResponse, error) {
	if days <= 0 {
		days = defaultDays
	}
	days = min(days, maxDays)
	since := time.Now().UTC().AddDate(0, 0, -int(days)+1).Format("2006-01-02")
	table, cond, oargs := o.scope()
	where, args := "started_at >= ?"+cond, append([]any{since}, oargs...)
	if project != "" {
		where, args = where+" AND project = ?", append(args, project)
	}
	out := &pb.ListSessionsResponse{}
	rows, err := d.QueryContext(ctx, d.q(`SELECT project,id,agent,via,model,started_at,ended_at,tokens_in,tokens_out,cache_read,cache_write,
		cost_usd,tokens_reported,evals,evals_passed FROM `+table+` WHERE `+where+` ORDER BY started_at DESC, seq DESC LIMIT `+strconv.Itoa(maxSessions)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		x := &pb.AgentSession{}
		var p string
		if err := rows.Scan(&p, &x.Id, &x.Agent, &x.Via, &x.Model, &x.StartedAt, &x.EndedAt, &x.TokensIn, &x.TokensOut, &x.CacheRead,
			&x.CacheWrite, &x.CostUsd, &x.TokensReported, &x.Evals, &x.EvalsPassed); err != nil {
			return nil, err
		}
		out.Sessions = append(out.Sessions, &pb.ProjectSession{Project: p, Session: x})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	drows, err := d.QueryContext(ctx, d.q(`SELECT substr(started_at,1,10) AS day, COUNT(*), SUM(tokens_in+tokens_out+cache_read+cache_write),
		SUM(cost_usd), SUM(evals), SUM(evals_passed) FROM `+table+` WHERE `+where+` GROUP BY substr(started_at,1,10) ORDER BY day DESC`), args...)
	if err != nil {
		return nil, err
	}
	defer drows.Close()
	for drows.Next() {
		day := &pb.SessionDay{}
		if err := drows.Scan(&day.Day, &day.Sessions, &day.Tokens, &day.CostUsd, &day.Evals, &day.EvalsPassed); err != nil {
			return nil, err
		}
		out.Days = append(out.Days, day)
	}
	return out, drows.Err()
}

// --- HTML view ---

// sessionTotals adds up a span of days.
type sessionTotals struct {
	Sessions    int32
	Tokens      int64
	CostUSD     float64
	Evals       int32
	EvalsPassed int32
}

// sessionPage is the command-center part of a page: today, the span, each
// day and the newest sessions.
type sessionPage struct {
	Days  int32
	Today sessionTotals
	Span  sessionTotals
	ByDay []*pb.SessionDay
	List  []*pb.ProjectSession
	Chart template.HTML
}

func (d *db) sessionPage(ctx context.Context, project string) (*sessionPage, error) {
	r, err := d.sessions(ctx, "", project, defaultDays) // the command center pages are the admin's own
	if err != nil {
		return nil, err
	}
	p := &sessionPage{Days: defaultDays, ByDay: r.Days, List: r.Sessions}
	today := time.Now().UTC().Format("2006-01-02")
	for _, day := range r.Days {
		t := sessionTotals{day.Sessions, day.Tokens, day.CostUsd, day.Evals, day.EvalsPassed}
		if day.Day == today {
			p.Today = t
		}
		p.Span.Sessions += t.Sessions
		p.Span.Tokens += t.Tokens
		p.Span.CostUSD += t.CostUSD
		p.Span.Evals += t.Evals
		p.Span.EvalsPassed += t.EvalsPassed
	}
	p.Chart = tokenChart(r.Days, int(defaultDays), time.Now())
	if len(p.List) > 100 {
		p.List = p.List[:100]
	}
	return p, nil
}

// viewFuncs format session numbers for the page.
var viewFuncs = map[string]any{
	"tok": func(n int64) string {
		switch {
		case n >= 1_000_000:
			return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
		case n >= 1_000:
			return strconv.FormatFloat(float64(n)/1e3, 'f', 1, 64) + "k"
		}
		return strconv.FormatInt(n, 10)
	},
	"usd": func(v float64) string {
		if v > 0 && v < 0.01 {
			return "<$0.01"
		}
		return "$" + strconv.FormatFloat(v, 'f', 2, 64)
	},
	"plural": func(n int32, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},
	"dur": func(start, end string) string {
		a, err1 := time.Parse(time.RFC3339, start)
		b, err2 := time.Parse(time.RFC3339, end)
		if err1 != nil || err2 != nil {
			return "running"
		}
		m := int(b.Sub(a).Minutes())
		if m < 1 {
			return "<1 min"
		}
		if m < 60 {
			return strconv.Itoa(m) + " min"
		}
		return strconv.Itoa(m/60) + " h " + strconv.Itoa(m%60) + " min"
	},
	"hm": func(s string) string {
		return strings.Replace(strings.TrimSuffix(s, "Z"), "T", " ", 1)[:min(16, len(s))]
	},
	"tokens": func(x *pb.AgentSession) int64 { return x.TokensIn + x.TokensOut + x.CacheRead + x.CacheWrite },
}
