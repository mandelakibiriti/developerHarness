package storesync

import (
	"os"
	"testing"
)

// never the user's own secret or remotes: a test that expects "no token" must not find theirs
func TestMain(m *testing.M) {
	tmp, _ := os.MkdirTemp("", "storesync-test-")
	os.Setenv("HARNESS_SECRET_FILE", tmp+"/secret")
	os.Setenv("HARNESS_LOCAL_CONFIG", tmp+"/remotes.json")
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}
