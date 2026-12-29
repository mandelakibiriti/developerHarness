package store

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/localdb"
)

// The page opens what Go sealed: the same bytes, key and additional data, checked with the page's own script.
func TestBackupPageOpensWhatGoSealed(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	key := []byte(strings.Repeat("k", 32))
	a := localdb.Archive{Project: "shop", Chats: []json.RawMessage{json.RawMessage(`{"text":"hello needle"}`), json.RawMessage(`{"text":"other"}`)},
		Events: []json.RawMessage{json.RawMessage(`{"ev":"gate","name":"needle"}`)}}
	sealed, err := localdb.Seal(key, a)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "b.hbk")
	os.WriteFile(file, sealed, 0o600)
	script := `const fs=require('fs'),h=require(process.argv[1]);
(async()=>{const buf=fs.readFileSync(process.argv[2]);const out={};
 const a=await h.openBackup(buf,'shop',process.argv[3]);out.chats=a.chats.length;out.hits=h.search(a,'NEEDLE').map(x=>x.kind);
 for (const [name,proj,key] of [['wrongkey','shop','00'.repeat(32)],['wrongproject','blog',process.argv[3]],['badkey','shop','zz'],['notbackup','shop',process.argv[3]]]) {
  try{await h.openBackup(name==='notbackup'?Buffer.from('plain text, not a backup at all'):buf,proj,key);out[name]='opened'}catch(e){out[name]='refused'}}
 console.log(JSON.stringify(out))})()`
	js, _ := filepath.Abs("view/backup.js")
	out, err := exec.Command(node, "-e", script, js, file, hex.EncodeToString(key)).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if got["chats"] != float64(2) || strings.Join(toStrings(got["hits"]), ",") != "chats,events" {
		t.Errorf("opened wrongly: %s", out)
	}
	for _, k := range []string{"wrongkey", "wrongproject", "badkey", "notbackup"} {
		if got[k] != "refused" {
			t.Errorf("%s should be refused: %s", k, out)
		}
	}
}

func toStrings(v any) (s []string) {
	for _, x := range v.([]any) {
		s = append(s, x.(string))
	}
	return
}
