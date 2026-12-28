package localdb

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestABackupOpensOnlyWithItsKeyAndProject(t *testing.T) {
	t.Setenv("HARNESS_BACKUP_KEY_FILE", filepath.Join(t.TempDir(), "backup.key"))
	key, err := Key(true)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := Key(false); string(again) != string(key) {
		t.Fatal("the key changed between reads")
	}
	a := Archive{Project: "shop", Chats: []json.RawMessage{json.RawMessage(`{"call":"c1","reply":"secret plan"}`)}}
	b, err := Seal(key, a)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret plan") {
		t.Fatal("the archive is not encrypted")
	}
	got, err := Unseal(key, "shop", b)
	if err != nil || len(got.Chats) != 1 || !strings.Contains(string(got.Chats[0]), "secret plan") {
		t.Fatalf("unseal: %v %+v", err, got)
	}
	if _, err := Unseal(key, "other", b); err == nil {
		t.Error("opened as another project's backup")
	}
	other := make([]byte, 32)
	if _, err := Unseal(other, "shop", b); err == nil {
		t.Error("opened with another key")
	}
}
