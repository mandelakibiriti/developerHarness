package localdb

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func secretEnv(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(d, "secret"))
	t.Setenv("HARNESS_BACKUP_KEY_FILE", filepath.Join(d, "backup.key"))
	return d
}

// The derivations are fixed: change them and every backup made with a secret stops opening.
func TestSecretDerivationsAreStable(t *testing.T) {
	s := bytes.Repeat([]byte{7}, 32)
	tok, key := StoreToken(s), hex.EncodeToString(BackupKey(s))
	if tok == key || len(tok) != 64 || strings.Contains(tok, hex.EncodeToString(s)) {
		t.Fatalf("the token and key must differ and not show the secret: %s %s", tok, key)
	}
	// RFC 5869 HKDF-SHA256, no salt; checked against an independent implementation
	if tok != "0cb3587dea36857a381399eb551a96f2d625b634af63c4f457cc9b98ab53a401" ||
		key != "985bd16721eb6b3ab877a71163018850fa2f64cdfd0f9d9aaf1a9017907e0ca1" ||
		StoreTokenHash(s) != "f2498f6fb25dbb77b32fb5848de558e64a2bde8fae01dbfaab3ec0bded308159" {
		t.Fatalf("derivation changed: %s %s", tok, key)
	}
}

func TestSecretLifecycle(t *testing.T) {
	secretEnv(t)
	if s, err := ReadSecret(); s != nil || err != nil {
		t.Fatal("no secret at first")
	}
	s1, err := NewSecret()
	if err != nil || !strings.HasPrefix(s1, "hs1_") || len(s1) != 68 {
		t.Fatalf("new: %q %v", s1, err)
	}
	if fi, _ := os.Stat(SecretPath()); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("the secret file is only the user's: %v", fi.Mode())
	}
	if _, err := NewSecret(); err == nil {
		t.Fatal("a second new secret would strand backups")
	}
	if shown, _ := ShowSecret(); shown != s1 {
		t.Fatal("show returns the same secret")
	}
	other := "hs1_" + strings.Repeat("ab", 32)
	if err := ImportSecret(other, false); err == nil {
		t.Fatal("import over a different secret needs replace")
	}
	if err := ImportSecret(s1, false); err != nil {
		t.Fatal("importing the same secret again is fine")
	}
	for _, bad := range []string{"", "hs1_xyz", strings.Repeat("ab", 32), "hs1_" + strings.Repeat("ab", 31)} {
		if err := ImportSecret(bad, true); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// A backup made before the secret (with backup.key) still opens after it; one made with the secret
// opens on a new machine with only the secret.
func TestBackupsOpenWithTheSecretOrTheOldKey(t *testing.T) {
	secretEnv(t)
	a := Archive{Made: time.Unix(1, 0).UTC(), Project: "p"}
	k, _ := SealKey() // no secret yet: makes backup.key
	old, err := Seal(k, a)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := NewSecret()
	k2, _ := SealKey()
	if bytes.Equal(k, k2) {
		t.Fatal("with a secret, new backups use its key")
	}
	fresh, _ := Seal(k2, a)
	keys, err := OpenKeys()
	if err != nil || len(keys) != 2 {
		t.Fatalf("keys: %d %v", len(keys), err)
	}
	for _, b := range [][]byte{old, fresh} {
		if _, err := UnsealAny(keys, "p", b); err != nil {
			t.Fatal(err)
		}
	}
	// a new machine: only the secret
	secretEnv(t)
	if err := ImportSecret(s, false); err != nil {
		t.Fatal(err)
	}
	keys, _ = OpenKeys()
	if _, err := UnsealAny(keys, "p", fresh); err != nil {
		t.Fatal("the secret alone opens its backups:", err)
	}
	if _, err := UnsealAny(keys, "p", old); err == nil {
		t.Fatal("a backup.key backup needs backup.key")
	}
}
