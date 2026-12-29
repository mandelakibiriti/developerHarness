package store

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func seedStore(t *testing.T, path string) {
	t.Helper()
	d, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, q := range []string{
		`INSERT INTO revisions(project,revision,created_at,items) VALUES('shop','r1','2026-12-01','[]'),('shop','r2','2026-12-02','[1]')`,
		`INSERT INTO verdicts(project,id,gate,result,key,seconds,at,remembered) VALUES('shop','v1','unit','pass','k',1.5,'2026-12-01',1)`,
		`INSERT INTO runs(project,id,task,version,pass,score,seconds,tokens_in,tokens_out,tampered,guard_blocks,at) VALUES('shop','r1','t','v',1,90,2,3,4,0,0,'2026-12-01')`,
		`INSERT INTO tombstones(project,at) VALUES('old','2026-12-01')`,
		`INSERT INTO agent_sessions(seq,project,id,agent,via,model,started_at,ended_at,tokens_in,tokens_out,cache_read,cache_write,cost_usd,tokens_reported,evals,evals_passed,updated_at)
		 VALUES(41,'shop','s1','claude','cli','m','2026-12-01','',1,2,3,4,0.5,1,2,2,'2026-12-01')`,
	} {
		if _, err := d.Exec(d.q(q)); err != nil {
			t.Fatal(err, q)
		}
	}
	if _, err := d.Exec(d.q(`INSERT INTO backups(owner,project,at,size,data) VALUES('','shop','2026-12-01',3,?)`), []byte{0, 1, 255}); err != nil {
		t.Fatal(err)
	}
}

func rowCount(t *testing.T, path, table string) (n int) {
	t.Helper()
	d, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return
}

func TestMigrateCopiesTheStoreIntoAnEmptyDatabaseOnce(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "old.db"), filepath.Join(dir, "new.db")
	seedStore(t, from)

	var out bytes.Buffer
	if err := Migrate(from, to, false, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "DRY RUN") || rowCount(t, to, "revisions") != 0 {
		t.Fatalf("a dry run must not write:\n%s", out.String())
	}
	out.Reset()
	if err := Migrate(from, to, true, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for table, want := range map[string]int{"revisions": 2, "verdicts": 1, "runs": 1, "tombstones": 1, "agent_sessions": 1, "backups": 1} {
		if got := rowCount(t, to, table); got != want {
			t.Errorf("%s: %d rows, want %d\n%s", table, got, want, out.String())
		}
	}
	d, _ := openDB(to)
	defer d.Close()
	var data []byte
	var rev, project string
	var remembered, seq int
	d.QueryRow(`SELECT data FROM backups`).Scan(&data)
	d.QueryRow(`SELECT revision FROM revisions ORDER BY seq DESC LIMIT 1`).Scan(&rev)
	d.QueryRow(`SELECT remembered FROM verdicts`).Scan(&remembered)
	d.QueryRow(`SELECT seq, project FROM agent_sessions`).Scan(&seq, &project)
	if !bytes.Equal(data, []byte{0, 1, 255}) || rev != "r2" || remembered != 1 || seq == 41 || project != "shop" {
		t.Errorf("rows changed on the way: %v %q %d seq %d %q", data, rev, remembered, seq, project)
	}
	if rowCount(t, from, "revisions") != 2 {
		t.Error("the source must be left as it was")
	}
	if err := Migrate(from, to, true, &out); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("a second apply must be refused, got %v", err)
	}
	if rowCount(t, to, "revisions") != 2 {
		t.Error("the refused run changed the target")
	}
	if err := Migrate(from, from, false, &out); err == nil {
		t.Error("the same database twice should be refused")
	}
}
