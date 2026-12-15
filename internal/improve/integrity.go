package improve

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// TestFingerprint hashes every test file under dir (paths and contents), or
// returns "" when there are none. `improve begin` records it and `improve end`
// compares: an agent that edits the test it is graded on has not passed it.
func TestFingerprint(dir string, isTest func(rel string) bool) (string, error) {
	var rels []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !d.Type().IsRegular() {
			return err
		}
		if rel, _ := filepath.Rel(dir, p); isTest(filepath.ToSlash(rel)) {
			rels = append(rels, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil || len(rels) == 0 {
		return "", err
	}
	sort.Strings(rels)
	h := sha256.New()
	for _, rel := range rels {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		h.Write([]byte(rel + "\x00"))
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
