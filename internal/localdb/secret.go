package localdb

// --- One secret: the store token and the backup key, from one string only the user knows ---
//
// The secret is 32 random bytes, written "hs1_" + 64 hex characters, kept in a 0600 file in the
// user's config folder (like backup.key). It never leaves the machine. Two values come from it with
// HKDF-SHA256, each for one purpose and neither reversible to the secret or to the other:
//
//	store token  sent to the store as the Bearer token; the store need only keep its SHA-256
//	backup key   encrypts backups here; never sent
//
// So whoever runs the store, or reads its database or settings, can neither read a backup nor learn
// the secret. Entering the secret on a new machine signs in and opens every backup made with it.

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const secretPrefix = "hs1_"

// SecretPath is where the secret is kept: HARNESS_SECRET_FILE, else <user config dir>/harness/secret.
func SecretPath() string {
	if p := os.Getenv("HARNESS_SECRET_FILE"); p != "" {
		return p
	}
	return filepath.Join(filepath.Dir(KeyPath()), "secret")
}

// ParseSecret checks a secret's form and returns its 32 bytes.
func ParseSecret(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	b, err := hex.DecodeString(strings.TrimPrefix(s, secretPrefix))
	if !strings.HasPrefix(s, secretPrefix) || err != nil || len(b) != 32 {
		return nil, errors.New("a secret is hs1_ followed by 64 hex characters")
	}
	return b, nil
}

// ReadSecret returns the secret's bytes, or nil (and no error) when there is none.
func ReadSecret() ([]byte, error) {
	b, err := os.ReadFile(SecretPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseSecret(string(b))
}

// NewSecret makes and saves a secret, and returns it written out. It refuses when one exists:
// replacing it would strand the backups made with it.
func NewSecret() (string, error) {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return "", err
	}
	s := secretPrefix + hex.EncodeToString(k)
	return s, writeSecret(s, false)
}

// ImportSecret saves a secret made on another machine. replace allows overwriting a different one.
func ImportSecret(s string, replace bool) error {
	if _, err := ParseSecret(s); err != nil {
		return err
	}
	return writeSecret(strings.TrimSpace(s), replace)
}

// ShowSecret returns the saved secret written out, for copying to a safe place or another machine.
func ShowSecret() (string, error) {
	b, err := ReadSecret()
	if err != nil || b == nil {
		return "", errors.Join(err, errors.New("no secret yet"))
	}
	return secretPrefix + hex.EncodeToString(b), nil
}

func writeSecret(s string, replace bool) error {
	p := SecretPath()
	if old, err := os.ReadFile(p); err == nil {
		if strings.TrimSpace(string(old)) == s {
			return nil
		}
		if !replace {
			return errors.New("there is already a different secret at " + p + ": backups made with it would no longer open here")
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".secret-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(s + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func derive(secret []byte, purpose string) []byte {
	k, err := hkdf.Key(sha256.New, secret, nil, "harness/"+purpose+"/v1", 32)
	if err != nil {
		panic(err) // only for a length HKDF cannot give; 32 always works
	}
	return k
}

// StoreToken is the Bearer token for the store, from the secret.
func StoreToken(secret []byte) string { return hex.EncodeToString(derive(secret, "store-auth")) }

// StoreTokenHash is what the store keeps: HARNESS_STORE_TOKEN_SHA256 for that token.
func StoreTokenHash(secret []byte) string {
	h := sha256.Sum256([]byte(StoreToken(secret)))
	return hex.EncodeToString(h[:])
}

// BackupKey encrypts backups, from the secret.
func BackupKey(secret []byte) []byte { return derive(secret, "backup") }

// SealKey is the key a new backup is made with: the secret's backup key, else backup.key (made the
// first time), as before there were secrets.
func SealKey() ([]byte, error) {
	s, err := ReadSecret()
	if err != nil {
		return nil, err
	}
	if s != nil {
		return BackupKey(s), nil
	}
	return Key(true)
}

// OpenKeys are the keys a backup may have been made with: the secret's, then the older backup.key.
func OpenKeys() ([][]byte, error) {
	var keys [][]byte
	s, err := ReadSecret()
	if err != nil {
		return nil, err
	}
	if s != nil {
		keys = append(keys, BackupKey(s))
	}
	if k, err := Key(false); err == nil {
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		return nil, errors.New("no secret and no backup key on this machine: import the secret you made the backup with")
	}
	return keys, nil
}

// UnsealAny opens an archive with whichever of keys it was made with.
func UnsealAny(keys [][]byte, project string, b []byte) (Archive, error) {
	var err error
	for _, k := range keys {
		var a Archive
		if a, err = Unseal(k, project, b); err == nil {
			return a, nil
		}
	}
	return Archive{}, err
}
