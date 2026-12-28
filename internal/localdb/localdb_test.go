package localdb

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The cluster is made, mirrors the history files (once, however often it
// runs), finds a chat by its words, and stops.
func TestTheHistoryDatabaseMirrorsTheFiles(t *testing.T) {
	bin := Bin()
	if bin == "" {
		t.Skip("no Postgres installed")
	}
	home := t.TempDir()
	write := func(name, s string) {
		f, _ := os.OpenFile(filepath.Join(home, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString(s)
		f.Close()
	}
	write("chats.jsonl", `{"call":"c1","t":"2026-12-28T10:00:00Z","purpose":"chat","provider":"nvidia","model":"m","mode":"architect","messages":[{"role":"user","content":"How do I shard the todo database?"}],"reply":"By user id."}`+"\n")
	write("events.jsonl", `{"t":"2026-12-28T10:00:01Z","ev":"llm-usage","tool":"llm"}`+"\n"+`{"t":"2026-12-28T10:00:02Z","ev":"spec-gen`) // a line still being written
	ctx := context.Background()
	d, err := Open(ctx, bin, filepath.Join(home, "pg"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Stop(); err != nil {
			t.Error(err)
		}
	})
	c, e, err := d.Mirror(ctx, home)
	if err != nil || c != 1 || e != 1 {
		t.Fatalf("mirror: %d chats, %d events, %v", c, e, err)
	}
	write("events.jsonl", `erated"}`+"\n")
	if c, e, err = d.Mirror(ctx, home); err != nil || c != 0 || e != 1 {
		t.Fatalf("second mirror: %d chats, %d events, %v", c, e, err)
	}
	got, err := d.Chats(ctx, "shard", 10)
	if err != nil || len(got) != 1 || got[0].Asked != "How do I shard the todo database?" || got[0].Turns != 1 {
		t.Fatalf("search: %+v %v", got, err)
	}
	if none, _ := d.Chats(ctx, "kubernetes", 10); len(none) != 0 {
		t.Errorf("found %d for a word no chat has", len(none))
	}
	chats, events, err := d.Export(ctx)
	if err != nil || len(chats) != 1 || len(events) != 2 {
		t.Errorf("export: %d %d %v", len(chats), len(events), err)
	}
}
