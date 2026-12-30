package localdb

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
)

// --- Sealed blobs: one summary the store keeps and cannot read ---
//
// magic (4) | seq (8, big-endian) | nonce (12) | AES-256-GCM over the gzipped bytes. The magic, the
// project and the seq are bound in as additional data: a blob cannot pass as another project's, and
// its seq cannot be changed. The seq is in the clear so the store can keep only the newest.

// SessionsKey encrypts session summaries, from the secret; a key of its own, not the backup key.
func SessionsKey(secret []byte) []byte { return derive(secret, "sessions") }

func blobAD(magic, project string, seq uint64) []byte {
	return binary.BigEndian.AppendUint64([]byte(magic+project), seq)
}

// SealBlob compresses and encrypts plain.
func SealBlob(key []byte, magic, project string, seq uint64, plain []byte) ([]byte, error) {
	if len(magic) != 4 || seq == 0 {
		return nil, errors.New("a sealed blob needs a 4-byte magic and a seq above 0")
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	if _, err := zw.Write(plain); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	out := binary.BigEndian.AppendUint64([]byte(magic), seq)
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out = append(out, nonce...)
	return gcm.Seal(out, nonce, z.Bytes(), blobAD(magic, project, seq)), nil
}

// OpenBlob checks and decrypts a sealed blob made for project, returning its seq.
func OpenBlob(key []byte, magic, project string, b []byte) (uint64, []byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return 0, nil, err
	}
	n := len(magic) + 8 + gcm.NonceSize()
	if len(b) < n+gcm.Overhead() || string(b[:len(magic)]) != magic {
		return 0, nil, errors.New("not a sealed summary")
	}
	seq := binary.BigEndian.Uint64(b[len(magic):])
	z, err := gcm.Open(nil, b[len(magic)+8:n], b[n:], blobAD(magic, project, seq))
	if err != nil {
		return 0, nil, errors.New("this summary does not open with this secret (another secret, another project, or changed)")
	}
	zr, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		return 0, nil, err
	}
	plain, err := io.ReadAll(io.LimitReader(zr, 64<<20))
	return seq, plain, err
}
