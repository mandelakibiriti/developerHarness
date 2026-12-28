package store

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/devex/harness/internal/gate"
	pb "github.com/devex/harness/store/storev1"
	"github.com/devex/harness/store/storev1/storev1connect"
	"github.com/devex/harness/web"
)

const (
	maxBody     = 4 << 20 // bytes per request
	maxItems    = 500
	maxVerdicts = 1000 // per request; the client sends in batches of this size

	// MinToken is the shortest token the server accepts.
	MinToken = 24
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)

// ValidName reports whether s can name a project or an item.
func ValidName(s string) bool { return nameRe.MatchString(s) }

//go:embed view
var viewFS embed.FS

var page = template.Must(template.New("page.html").Funcs(viewFuncs).ParseFS(viewFS, "view/page.html", "view/shell.html"))

// Server is the API and the HTML view.
type Server struct {
	storev1connect.UnimplementedStandardsServiceHandler
	db *db
	http.Handler
}

// New opens the database: a Postgres URL, or the path of a SQLite file. Every request except /healthz needs token:
// `Authorization: Bearer` for the API, or the browser's password prompt (any user name).
func New(dsn, token string) (*Server, error) {
	if len(token) < MinToken {
		return nil, fmt.Errorf("the store token must be at least %d characters", MinToken)
	}
	d, err := openDB(dsn)
	if err != nil {
		return nil, err
	}
	s := &Server{db: d}
	app := newAppAPI(d, token)
	mux := http.NewServeMux()
	api, h := storev1connect.NewStandardsServiceHandler(s, connect.WithReadMaxBytes(maxBody))
	mux.Handle(api, h)
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /p/{project}", s.project)
	asset := func(route, ctype string, read func() ([]byte, error)) {
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, _ *http.Request) {
			b, err := read()
			if err != nil {
				fail(w, err)
				return
			}
			w.Header().Set("Content-Type", ctype)
			w.Write(b)
		})
	}
	asset("/markdown.js", "text/javascript", func() ([]byte, error) { return web.FS.ReadFile("markdown.js") })
	asset("/view.js", "text/javascript", func() ([]byte, error) { return viewFS.ReadFile("view/view.js") })
	asset("/view.css", "text/css", func() ([]byte, error) { return viewFS.ReadFile("view/view.css") })
	asset("/admin", "text/html; charset=utf-8", func() ([]byte, error) { return viewFS.ReadFile("view/admin.html") })
	asset("/admin.js", "text/javascript", func() ([]byte, error) { return viewFS.ReadFile("view/admin.js") })
	mux.HandleFunc("PUT /api/backups/{project}", s.putBackup)
	mux.HandleFunc("GET /api/backups/{project}", s.listBackups)
	mux.HandleFunc("GET /api/backups/{project}/{id}", s.getBackup)
	mux.HandleFunc("GET /api/admin/users", jsonAPI(app.adminUsers))
	mux.HandleFunc("POST /api/admin/invite", jsonAPI(app.adminInvite))
	mux.HandleFunc("POST /api/admin/user", jsonAPI(app.adminAction))

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	root.Handle("/", authed(token, app, mux))
	// The planner signs people in with their own accounts, not the store token.
	pub := http.NewServeMux()
	static := func(route, ctype, file string) {
		pub.HandleFunc("GET "+route, func(w http.ResponseWriter, _ *http.Request) {
			b, err := viewFS.ReadFile(file)
			if err != nil {
				fail(w, err)
				return
			}
			w.Header().Set("Content-Type", ctype)
			w.Write(b)
		})
	}
	static("/app.css", "text/css", "view/view.css")
	planner, err := plannerHandler()
	if err != nil {
		return nil, err
	}
	pub.Handle("/planner/", planner)
	pub.Handle("GET /planner", http.RedirectHandler("/planner/", http.StatusMovedPermanently))
	pub.HandleFunc("POST /api/app/prelogin", jsonAPI(app.prelogin))
	pub.HandleFunc("POST /api/app/login", jsonAPI(app.login))
	pub.HandleFunc("POST /api/app/logout", jsonAPI(app.logout))
	pub.HandleFunc("GET /api/app/me", jsonAPI(app.me))
	pub.HandleFunc("POST /api/app/invite", jsonAPI(app.inviteCheck))
	pub.HandleFunc("POST /api/app/register", jsonAPI(app.register))
	pub.HandleFunc("POST /api/app/recover/start", jsonAPI(app.recoverStart))
	pub.HandleFunc("POST /api/app/recover/key", jsonAPI(app.recoverKey))
	pub.HandleFunc("POST /api/app/recover/finish", jsonAPI(app.recoverFinish))
	pub.HandleFunc("POST /api/app/passphrase", jsonAPI(app.changePassphrase))
	pub.HandleFunc("POST /api/app/login/code", jsonAPI(app.loginCode))
	pub.HandleFunc("GET /api/app/agents", jsonAPI(app.agents))
	pub.HandleFunc("GET /api/app/tokens", jsonAPI(app.tokens))
	pub.HandleFunc("POST /api/app/tokens", jsonAPI(app.newToken))
	pub.HandleFunc("POST /api/app/tokens/revoke", jsonAPI(app.revokeToken))
	pub.HandleFunc("POST /api/app/2fa/setup", jsonAPI(app.totpSetup))
	pub.HandleFunc("POST /api/app/2fa/enable", jsonAPI(app.totpEnable))
	pub.HandleFunc("POST /api/app/2fa/disable", jsonAPI(app.totpDisable))
	pub.HandleFunc("GET /api/app/vault", jsonAPI(app.vault))
	pub.HandleFunc("PUT /api/app/vault", jsonAPI(app.vault))
	for _, p := range []string{"/planner", "/planner/", "/app.css", "/api/app/"} {
		root.Handle(p, headers(pub))
	}
	s.Handler = root
	return s, nil
}

// Close closes the database.
func (s *Server) Close() error { return s.db.Close() }

// headers sets the page policy: scripts and styles from this host only,
// requests to this host only, never framed.
func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if secure(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func authed(token string, app *appAPI, next http.Handler) http.Handler {
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if ok && strings.HasPrefix(got, SyncTokenPrefix) {
			// An account's sync token reaches only that account's sessions.
			o, err := app.db.syncUser(r.Context(), got)
			if err != nil {
				fail(w, err)
				return
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if o == "" {
				http.Error(w, "unknown or revoked sync token", http.StatusUnauthorized)
				return
			}
			if !syncAllowed[r.URL.Path] && !isBackupPath(r.URL.Path) {
				http.Error(w, "a sync token can only send and list its account's agent sessions and backups", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r.WithContext(withOwner(r.Context(), o)))
			return
		}
		if !ok {
			_, got, _ = r.BasicAuth()
			// A browser resends the password by itself, so another site could make it post.
			// Only the API's own clients (Bearer) may write, and the admin page, whose
			// JSON requests carry a header no other site can add without CORS, which this server never grants.
			if r.Method != http.MethodGet && !(strings.HasPrefix(r.URL.Path, "/api/admin/") && r.Header.Get("X-Harness-Admin") == "1" && sameOrigin(r)) {
				got = ""
			}
		}
		sum := sha256.Sum256([]byte(got))
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		if subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			h.Set("WWW-Authenticate", `Basic realm="harness store: any user name, the password is your HARNESS_STORE_TOKEN"`)
			http.Error(w, "missing or wrong token: sign in with any user name and your HARNESS_STORE_TOKEN as the password", http.StatusUnauthorized)
			return
		}
		headers(next).ServeHTTP(w, r)
	})
}

func bad(format string, a ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf(format, a...))
}

// rpcErr logs the detail and tells the caller only what it can act on.
func rpcErr(err error) error {
	if errors.Is(err, errNotFound) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	if errors.Is(err, errDeleted) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	log.Print("store: ", err)
	return connect.NewError(connect.CodeInternal, errors.New("storage error"))
}

func (s *Server) Publish(ctx context.Context, r *connect.Request[pb.PublishRequest]) (*connect.Response[pb.PublishResponse], error) {
	if !ValidName(r.Msg.Project) {
		return nil, bad("bad project name")
	}
	if n := len(r.Msg.Items); n == 0 || n > maxItems {
		return nil, bad("want 1 to %d items, got %d", maxItems, n)
	}
	seen := map[string]bool{}
	for _, it := range r.Msg.Items {
		k := it.Kind.String() + "/" + it.Id
		if seen[k] {
			return nil, bad("%s appears twice", k)
		}
		seen[k] = true
		switch it.Kind {
		case pb.Kind_KIND_GATE:
			if _, err := gate.Parse(it.Id, it.Markdown); err != nil {
				return nil, bad("%v", err)
			}
		case pb.Kind_KIND_RULES:
			if !ValidName(it.Id) {
				return nil, bad("bad rules id %q", it.Id)
			}
		default:
			return nil, bad("item %q has no kind", it.Id)
		}
	}
	if err := s.db.deleted(ctx, r.Msg.Project); err != nil {
		return nil, rpcErr(err)
	}
	rev, created, err := s.db.publish(ctx, r.Msg.Project, r.Msg.Items)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&pb.PublishResponse{Revision: rev, Created: created}), nil
}

func (s *Server) GetStandards(ctx context.Context, r *connect.Request[pb.GetStandardsRequest]) (*connect.Response[pb.GetStandardsResponse], error) {
	out, err := s.db.standards(ctx, r.Msg.Project, r.Msg.Revision)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(out), nil
}

func (s *Server) ListProjects(ctx context.Context, _ *connect.Request[pb.ListProjectsRequest]) (*connect.Response[pb.ListProjectsResponse], error) {
	ps, err := s.db.projects(ctx)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&pb.ListProjectsResponse{Projects: ps}), nil
}

func (s *Server) RecordVerdicts(ctx context.Context, r *connect.Request[pb.RecordVerdictsRequest]) (*connect.Response[pb.RecordVerdictsResponse], error) {
	if !ValidName(r.Msg.Project) {
		return nil, bad("bad project name")
	}
	if len(r.Msg.Verdicts) > maxVerdicts {
		return nil, bad("at most %d verdicts per request", maxVerdicts)
	}
	for _, v := range r.Msg.Verdicts {
		_, terr := time.Parse(time.RFC3339, v.At)
		if v.Id == "" || !ValidName(v.Gate) || terr != nil || (v.Result != "pass" && v.Result != "fail" && v.Result != "unknown") {
			return nil, bad("bad verdict %q", v.Id)
		}
	}
	if err := s.db.deleted(ctx, r.Msg.Project); err != nil {
		return nil, rpcErr(err)
	}
	n, err := s.db.record(ctx, r.Msg.Project, r.Msg.Verdicts)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&pb.RecordVerdictsResponse{Added: n}), nil
}

func (s *Server) ListVerdicts(ctx context.Context, r *connect.Request[pb.ListVerdictsRequest]) (*connect.Response[pb.ListVerdictsResponse], error) {
	vs, err := s.db.verdicts(ctx, r.Msg.Project, r.Msg.Gate, r.Msg.Limit)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&pb.ListVerdictsResponse{Verdicts: vs}), nil
}

func (s *Server) RecordRuns(ctx context.Context, r *connect.Request[pb.RecordRunsRequest]) (*connect.Response[pb.RecordRunsResponse], error) {
	if !ValidName(r.Msg.Project) {
		return nil, bad("bad project name")
	}
	if len(r.Msg.Runs) > maxVerdicts {
		return nil, bad("at most %d runs per request", maxVerdicts)
	}
	for _, x := range r.Msg.Runs {
		_, terr := time.Parse(time.RFC3339, x.At)
		if x.Id == "" || !ValidName(x.Task) || !ValidName(x.HarnessVersion) || terr != nil ||
			x.Score < 0 || x.Score > 100 || x.Seconds < 0 || x.TokensIn < 0 || x.TokensOut < 0 || x.GuardBlocks < 0 {
			return nil, bad("bad run %q", x.Id)
		}
	}
	if err := s.db.deleted(ctx, r.Msg.Project); err != nil {
		return nil, rpcErr(err)
	}
	n, err := s.db.recordRuns(ctx, r.Msg.Project, r.Msg.Runs)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&pb.RecordRunsResponse{Added: n}), nil
}

func (s *Server) GetInsights(ctx context.Context, _ *connect.Request[pb.GetInsightsRequest]) (*connect.Response[pb.GetInsightsResponse], error) {
	out, err := s.db.insights(ctx)
	if err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(out), nil
}

func (s *Server) DeleteProject(ctx context.Context, r *connect.Request[pb.DeleteProjectRequest]) (*connect.Response[pb.DeleteProjectResponse], error) {
	if !ValidName(r.Msg.Project) {
		return nil, bad("bad project name")
	}
	out, err := s.db.deleteProject(ctx, r.Msg.Project)
	if err != nil {
		return nil, rpcErr(err)
	}
	log.Printf("store: deleted project %q (%d revisions, %d verdicts, %d runs, %d sessions)", r.Msg.Project, out.Revisions, out.Verdicts, out.Runs, out.Sessions)
	return connect.NewResponse(out), nil
}

func (s *Server) AllowProject(ctx context.Context, r *connect.Request[pb.AllowProjectRequest]) (*connect.Response[pb.AllowProjectResponse], error) {
	if !ValidName(r.Msg.Project) {
		return nil, bad("bad project name")
	}
	if err := s.db.allow(ctx, r.Msg.Project); err != nil {
		return nil, rpcErr(err)
	}
	return connect.NewResponse(&pb.AllowProjectResponse{}), nil
}

// --- HTML view ---

type viewGate struct {
	gate.Def
	Stat gateStat
}

type view struct {
	Projects []*pb.Project
	Insights *pb.GetInsightsResponse
	Project  string
	Revision string
	At       string
	Gates    []viewGate
	Rules    []*pb.Item
	Verdicts []*pb.Verdict
	Sessions *sessionPage
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, errNotFound) {
		http.Error(w, "no such project", http.StatusNotFound)
		return
	}
	log.Print("store: ", err)
	http.Error(w, "storage error", http.StatusInternalServerError)
}

func render(w http.ResponseWriter, v view) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := page.Execute(w, v); err != nil {
		log.Print("store: ", err)
	}
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ps, err := s.db.projects(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	ins, err := s.db.insights(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	sp, err := s.db.sessionPage(r.Context(), "")
	if err != nil {
		fail(w, err)
		return
	}
	render(w, view{Projects: ps, Insights: ins, Sessions: sp})
}

func (s *Server) project(w http.ResponseWriter, r *http.Request) {
	ctx, name := r.Context(), r.PathValue("project")
	std, err := s.db.standards(ctx, name, "")
	if err != nil {
		fail(w, err)
		return
	}
	stats, err := s.db.stats(ctx, name)
	if err != nil {
		fail(w, err)
		return
	}
	v := view{Project: name, Revision: std.Revision, At: std.CreatedAt}
	for _, it := range std.Items {
		if it.Kind != pb.Kind_KIND_GATE {
			v.Rules = append(v.Rules, it)
			continue
		}
		d, err := gate.Parse(it.Id, it.Markdown)
		if err != nil {
			fail(w, err)
			return
		}
		v.Gates = append(v.Gates, viewGate{d, stats[it.Id]})
	}
	if v.Verdicts, err = s.db.verdicts(ctx, name, "", 50); err != nil {
		fail(w, err)
		return
	}
	if v.Sessions, err = s.db.sessionPage(ctx, name); err != nil {
		fail(w, err)
		return
	}
	render(w, v)
}
