package storesync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/devex/harness/internal/localdb"
	pb "github.com/devex/harness/store/storev1"
)

// With a secret, sessions reach the store only sealed: nothing readable leaves, the store keeps the
// summary, and only the secret opens it again.
func TestSessionsGoSealedWithASecret(t *testing.T) {
	root, cfg, _, rec := setup(t)
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(t.TempDir(), "secret"))
	if _, err := localdb.NewSecret(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	os.WriteFile(filepath.Join(root, ".harness", "sessions.json"), []byte(`[
	 {"id":"a1","agent":"claude","model":"model-name-xyz","task":"secret-task","started":"`+now.Add(-time.Hour).Format(time.RFC3339)+`",
	  "ended":"`+now.Format(time.RFC3339)+`","tokens":{"in":100,"out":20,"cost_usd":0.5,"reported":true}},
	 {"id":"b2","agent":"opencode","model":"m2","started":"`+now.Add(-40*24*time.Hour).Format(time.RFC3339)+`","tokens":{"in":1,"out":1}}]`), 0o600)

	if _, err := Sync(context.Background(), root, cfg); err != nil {
		t.Fatal(err)
	}
	c, _ := client(cfg.Store)
	if r, err := c.ListSessions(context.Background(), connect.NewRequest(&pb.ListSessionsRequest{Project: "shop"})); err != nil || len(r.Msg.Sessions) != 0 {
		t.Fatalf("no plain sessions with a secret: %v %d", err, len(r.Msg.Sessions))
	}
	st, err := SendSealed(context.Background(), root, cfg)
	if err != nil || st.Sessions != 2 || st.Seq == 0 {
		t.Fatalf("send: %+v %v", st, err)
	}
	if bytes.Contains(rec.bodies.Bytes(), []byte("model-name-xyz")) || bytes.Contains(rec.bodies.Bytes(), []byte("secret-task")) {
		t.Fatal("something readable reached the store")
	}
	sm, seq, err := ReadSealed(context.Background(), root, cfg)
	if err != nil || seq != st.Seq || sm.Totals.Sessions != 2 || sm.Totals.TokensIn != 101 || sm.Totals.CostUSD != 0.5 || len(sm.Days) != 1 || sm.Sessions[0].Id != "a1" {
		t.Fatalf("read back: %+v %d %v", sm.Totals, seq, err)
	}
	// a second send is newer; the store then refuses the older blob, and a reader refuses an older seq
	st2, err := SendSealed(context.Background(), root, cfg)
	if err != nil || st2.Seq <= st.Seq {
		t.Fatalf("second send: %+v %v", st2, err)
	}
	s := ReadSealedState(root)
	s.Seen = st2.Seq + 1000 // as if a newer one had been read on this machine
	WriteSealedState(root, s)
	if _, _, err := ReadSealed(context.Background(), root, cfg); err == nil {
		t.Fatal("an older summary than one already read was accepted")
	}
	// another secret cannot open it
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(t.TempDir(), "other"))
	localdb.NewSecret()
	WriteSealedState(root, SealedState{})
	if _, _, err := ReadSealed(context.Background(), root, cfg); err == nil {
		t.Fatal("another secret opened it")
	}
}

func TestSealedNeedsASecret(t *testing.T) {
	root, cfg, _, _ := setup(t)
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(t.TempDir(), "none"))
	if _, err := SendSealed(context.Background(), root, cfg); err == nil {
		t.Fatal("no secret, nothing sealed")
	}
	if ReadSealedState(root).Error == "" {
		t.Fatal("the failure is recorded for Settings")
	}
}
