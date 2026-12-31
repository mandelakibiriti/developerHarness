package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"connectrpc.com/connect"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/localdb"
	"github.com/devex/harness/internal/storesync"
	pb "github.com/devex/harness/store/storev1"
	"github.com/devex/harness/store/storev1/storev1connect"
)

// handleRemotes is Settings › Remotes: where this install sends backups and agent sessions. They are
// kept in the local remotes file, never harness.json. Tokens go in and are never sent back out.
//
//	GET    /api/remotes                       {store, planner, file, inRepo}
//	PUT    /api/remotes  {kind, url?, project?, token?, bypass?, every?}  an empty field keeps the saved one
//	DELETE /api/remotes?kind=store|planner
//	POST   /api/remotes/import                copy harness.json's blocks into the local file
//	POST   /api/remotes/test?kind=store|planner  one call that needs the token, changing nothing
//	POST   /api/remotes/send                  the sealed session summary now, and a backup if anything changed
//	GET    /api/remotes/sessions              the store's sealed summary, opened here with the secret
func (rt *Runtime) handleRemotes(w http.ResponseWriter, r *http.Request) {
	var err error
	switch {
	case r.URL.Path == "/api/remotes/test" && r.Method == http.MethodPost:
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if err := rt.testRemote(ctx, r.URL.Query().Get("kind")); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	case r.URL.Path == "/api/remotes/send" && r.Method == http.MethodPost:
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rt.sendToStore(ctx))
		return
	case r.URL.Path == "/api/remotes/sessions" && r.Method == http.MethodGet:
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		sm, seq, err := storesync.ReadSealed(ctx, rt.root, rt.cfg)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"seq": seq, "summary": sm})
		return
	case r.URL.Path == "/api/remotes/import" && r.Method == http.MethodPost:
		err = rt.editLocal(func(lp *config.LocalProject, raw *config.Config) error {
			if raw.Store == nil && raw.Planner == nil {
				return errors.New("harness.json has no store or planner block")
			}
			if raw.Store != nil && lp.Store == nil {
				lp.Store = &config.Remote{URL: raw.Store.URL, Project: raw.Store.Project}
			}
			if raw.Planner != nil && lp.Planner == nil {
				lp.Planner = &config.Remote{URL: raw.Planner.URL, Project: raw.Planner.Project}
			}
			return nil
		})
	case r.URL.Path != "/api/remotes":
		http.NotFound(w, r)
		return
	case r.Method == http.MethodPut:
		var in struct {
			Kind, URL, Project, Token, Bypass string
			Every                             *string // nil keeps the saved one
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		err = rt.editLocal(func(lp *config.LocalProject, _ *config.Config) error {
			slot, err := remoteSlot(lp, in.Kind)
			if err != nil {
				return err
			}
			if err := storesync.CheckSavedToken(in.Kind, in.Token); err != nil {
				return err
			}
			r := config.Remote{URL: in.URL, Project: in.Project, Token: in.Token, Bypass: in.Bypass}
			// an empty field keeps what is saved: the form starts empty, so nothing saved is put back in it
			if old := *slot; old != nil {
				r.URL, r.Project = keep(in.URL, old.URL), keep(in.Project, old.Project)
				r.Token, r.Bypass, r.Every = keep(in.Token, old.Token), keep(in.Bypass, old.Bypass), old.Every
			}
			if r.URL == "" {
				return errors.New("add the address (https://…)")
			}
			if in.Every != nil {
				r.Every = *in.Every
			}
			*slot = &r
			return nil
		})
	case r.Method == http.MethodDelete:
		err = rt.editLocal(func(lp *config.LocalProject, _ *config.Config) error {
			slot, err := remoteSlot(lp, r.URL.Query().Get("kind"))
			if err == nil {
				*slot = nil
			}
			return err
		})
	case r.Method != http.MethodGet:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rt.writeRemotes(w)
}

func (rt *Runtime) writeRemotes(w http.ResponseWriter) {
	raw, _ := config.Raw(rt.configPath)
	view := func(url, project, source, token string, bypass bool) map[string]any {
		return map[string]any{"url": url, "project": project, "source": source, "token": token != "", "bypass": bypass}
	}
	out := map[string]any{"file": homeRel(config.LocalPath()), "inRepo": raw != nil && (raw.Store != nil || raw.Planner != nil)}
	if s := rt.cfg.Store; s != nil {
		v := view(s.URL, s.Project, s.Source, storesync.StoreToken(s), s.Bypass != "")
		switch {
		case os.Getenv(storesync.TokenEnv) != "":
			v["tokenFrom"] = "exported"
		case s.Token != "":
			v["tokenFrom"] = "saved"
		case v["token"] == true:
			v["tokenFrom"] = "secret"
			v["secretFile"] = homeRel(localdb.SecretPath()) // which secret: a preview one or the main one
		}
		v["every"] = s.Every
		st := storesync.ReadSealedState(rt.root)
		v["sealed"] = map[string]any{"on": storesync.SendsSealed(), "at": st.At, "seq": st.Seq, "sessions": st.Sessions, "error": st.Error, "backupAt": st.BackupAt}
		out["store"] = v
	}
	if p := rt.cfg.Planner; p != nil {
		out["planner"] = view(storesync.PlannerURL(p), p.Project, p.Source, storesync.PlannerToken(p), p.Bypass != "")
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// editLocal changes this project's local remotes, saves them, and reloads the config so the change
// applies now, without a restart.
func (rt *Runtime) editLocal(fn func(*config.LocalProject, *config.Config) error) error {
	if rt.configPath == "" {
		return errors.New("no harness.json for this hub")
	}
	lp, err := config.LocalFor(rt.configPath)
	if err != nil {
		return err
	}
	raw, err := config.Raw(rt.configPath)
	if err != nil {
		return err
	}
	if err := fn(&lp, raw); err != nil {
		return err
	}
	if err := config.SaveLocal(rt.configPath, lp); err != nil {
		return err
	}
	fresh, err := config.Load(rt.configPath)
	if err != nil {
		return err
	}
	// shortcut: a plain pointer swap; a sync already running finishes with the old remote.
	rt.cfg.Store, rt.cfg.Planner = fresh.Store, fresh.Planner
	return nil
}

func (rt *Runtime) testRemote(ctx context.Context, kind string) error {
	switch kind {
	case "store":
		hc, base, err := storesync.HTTP(rt.cfg.Store, 20*time.Second)
		if err != nil {
			return err
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/health", nil)
		res, err := hc.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		switch res.StatusCode {
		case http.StatusOK:
			return nil
		case http.StatusNotFound: // past the token check, so the token works
			return errors.New("the token works, but this store is older and cannot keep sealed sessions: redeploy it from master")
		}
		if res.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("the store answered 401: it does not accept the token from %s. With a secret, its HARNESS_STORE_TOKEN_SHA256 must be `harness secret show store-hash`, and the deployment redeployed after setting it", storesync.StoreTokenSource(rt.cfg.Store))
		}
		return fmt.Errorf("the store answered %s", res.Status)
	case "planner":
		hc, base, err := storesync.PlannerHTTP(rt.cfg.Planner, 20*time.Second)
		if err != nil {
			return err
		}
		// no sessions: checks the address and token, and records nothing
		_, err = storev1connect.NewStandardsServiceClient(hc, base).RecordSessions(ctx,
			connect.NewRequest(&pb.RecordSessionsRequest{Project: rt.cfg.Planner.Project}))
		return err
	}
	return errors.New("kind must be store or planner")
}

func remoteSlot(lp *config.LocalProject, kind string) (**config.Remote, error) {
	switch kind {
	case "store":
		return &lp.Store, nil
	case "planner":
		return &lp.Planner, nil
	}
	return nil, errors.New("kind must be store or planner")
}

func keep(in, old string) string {
	if in == "" {
		return old
	}
	return in
}
