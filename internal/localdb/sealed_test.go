package localdb

import (
	"bytes"
	"testing"
)

func TestSealedBlobs(t *testing.T) {
	s := bytes.Repeat([]byte{7}, 32)
	key := SessionsKey(s)
	if bytes.Equal(key, BackupKey(s)) {
		t.Fatal("sessions have a key of their own")
	}
	b, err := SealBlob(key, "HSS1", "p", 42, []byte(`{"x":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if seq, plain, err := OpenBlob(key, "HSS1", "p", b); err != nil || seq != 42 || string(plain) != `{"x":1}` {
		t.Fatalf("round trip: %d %q %v", seq, plain, err)
	}
	if _, _, err := OpenBlob(key, "HSS1", "other", b); err == nil {
		t.Error("another project's summary opened")
	}
	if _, _, err := OpenBlob(BackupKey(s), "HSS1", "p", b); err == nil {
		t.Error("opened with another key")
	}
	moved := append([]byte(nil), b...)
	moved[11]++ // the seq
	if _, _, err := OpenBlob(key, "HSS1", "p", moved); err == nil {
		t.Error("a changed seq opened")
	}
	if bytes.Contains(b, []byte(`"x"`)) {
		t.Error("the summary is readable")
	}
}
