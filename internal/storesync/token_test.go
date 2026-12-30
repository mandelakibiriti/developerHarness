package storesync

import (
	"testing"

	"github.com/devex/harness/internal/config"
)

// The environment wins over the local remotes file, so CI and scripts keep working.
func TestTokensPreferTheEnvironment(t *testing.T) {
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
