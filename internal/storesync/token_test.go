package storesync

import (
	"path/filepath"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/localdb"
)

// The environment wins over the local remotes file, so CI and scripts keep working.
func TestTokensPreferTheEnvironment(t *testing.T) {
	t.Setenv("HARNESS_SECRET_FILE", t.TempDir()+"/none") // not the user's own
	s, p := &config.Store{Token: "saved"}, &config.Planner{Token: "hsu_saved"}
	t.Setenv(TokenEnv, "")
	t.Setenv(PlannerTokenEnv, "")
	if StoreToken(s) != "saved" || PlannerToken(p) != "hsu_saved" {
		t.Fatal("the saved token is used when nothing is exported")
	}
	t.Setenv(TokenEnv, "env")
	t.Setenv(PlannerTokenEnv, "hsu_env")
	if StoreToken(s) != "env" || PlannerToken(p) != "hsu_env" || StoreToken(nil) != "env" {
		t.Fatal("an exported token wins")
	}
}

// With nothing exported or saved, the store token comes from this machine's secret.
func TestStoreTokenFromTheSecret(t *testing.T) {
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(t.TempDir(), "secret"))
	t.Setenv(TokenEnv, "")
	if StoreToken(&config.Store{}) != "" {
		t.Fatal("no secret, no token")
	}
	sec, err := localdb.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := localdb.ParseSecret(sec)
	if StoreToken(&config.Store{}) != localdb.StoreToken(b) || StoreToken(&config.Store{Token: "saved"}) != "saved" {
		t.Fatal("the secret's token is the last fallback")
	}
}
