package localdb

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// --- Backups: compressed, then encrypted on this machine ---
//
// An archive is "HBK1", a 12-byte nonce, then AES-256-GCM over the gzipped
// JSON {made, project, chats, events}. The project name is bound in as
// additional data, so an archive cannot pass as another project's. The key
// never leaves the machine: lose it and the backups cannot be read.

const magic = "HBK1"

// Archive is what a backup holds: the raw chats.jsonl and events.jsonl lines.
type Archive struct {
	Made    time.Time         `json:"made"`
	Project string            `json:"project"`
	Chats   []json.RawMessage `json:"chats"`
	Events  []json.RawMessage `json:"events"`
}

// KeyPath is where the backup key is kept: HARNESS_BACKUP_KEY_FILE, else the
// user's config folder (not the project, so it is never committed).
func KeyPath() string {
	if p := os.Getenv("HARNESS_BACKUP_KEY_FILE"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "harness", "backup.key")
}

// Key reads the backup key, making one the first time when create is set.
func Key(create bool) ([]byte, error) {
	p := KeyPath()
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) && create {
		k := make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
			return nil, err
		}
		return k, nil
	}
	if err != nil {
		return nil, err
	}
	k, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(k) != 32 {
		return nil, errors.New("the backup key at " + p + " is not 64 hex characters")
	}
	return k, nil
}

// Seal compresses and encrypts an archive.
func Seal(key []byte, a Archive) ([]byte, error) {
	var z bytes.Buffer
	gz := gzip.NewWriter(&z)
	if err := json.NewEncoder(gz).Encode(a); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte(magic), nonce...)
	return gcm.Seal(out, nonce, z.Bytes(), []byte(magic+a.Project)), nil
}

// Unseal decrypts and decompresses an archive made for project.
func Unseal(key []byte, project string, b []byte) (Archive, error) {
	var a Archive
	gcm, err := newGCM(key)
	if err != nil {
		return a, err
	}
	n := len(magic) + gcm.NonceSize()
	if len(b) < n || string(b[:len(magic)]) != magic {
		return a, errors.New("not a harness backup")
	}
	plain, err := gcm.Open(nil, b[len(magic):n], b[n:], []byte(magic+project))
	if err != nil {
		return a, errors.New("this backup does not open with this key (another key, or another project's backup)")
	}
	gz, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		return a, err
	}
	err = json.NewDecoder(io.LimitReader(gz, 512<<20)).Decode(&a)
	return a, err
}

func newGCM(key []byte) (cipher.AEAD, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(c)
}
