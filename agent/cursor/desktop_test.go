package cursor

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
)

func TestDesktopIndexAndChunkedHistory(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "state.vscdb")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
 CREATE TABLE composerHeaders(composerId TEXT, lastUpdatedAt INTEGER,createdAt INTEGER,isArchived INTEGER,isSubagent INTEGER,value TEXT);
 CREATE TABLE cursorDiskKV(key TEXT PRIMARY KEY,value TEXT);
 INSERT INTO composerHeaders VALUES
 ('one',23000,1000,0,0,'{"name":"test","workspaceIdentifier":{"uri":{"fsPath":"/repo/child"}}}'),
 ('empty',23000,1000,0,0,'{}'),('sub',24000,1000,0,1,'{}'),('archived',24000,1000,1,0,'{}');
 INSERT INTO cursorDiskKV VALUES
 ('composerConvHeaders:one:000000','[{"bubbleId":"u","type":1}]'),
 ('composerConvHeaders:one:000001','[{"bubbleId":"a","type":2}]'),
 ('bubbleId:one:u','{"text":"hello"}'),('bubbleId:one:a','{"text":"world"}');
 `)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	excluded := map[string]bool{}
	index, err := cursorDesktopIndex(t.Context(), dbPath, excluded)
	if err != nil || len(index) != 1 || !excluded["archived"] || !excluded["sub"] || index["one"].Workspace != "/repo/child" {
		t.Fatalf("%v: %v", len(index), err)
	}
	history, err := index["one"].Read(t.Context(), 10)
	if err != nil || len(history) != 2 || history[0].Content != "hello" || history[1].Role != "assistant" {
		t.Fatal(history, err)
	}
	latest, err := index["one"].Read(t.Context(), 1)
	if err != nil || len(latest) != 1 || latest[0].Content != "world" {
		t.Fatal(latest, err)
	}
}

func TestDesktopTranscriptsSkipSubagents(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "project", "agent-transcripts", "one")
	if err := os.MkdirAll(filepath.Join(dir, "subagents"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"one.jsonl", "subagents/sub.jsonl", "ignored.md"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(`{"role":"user","message":{"content":[{"type":"text","text":"context <user_query>test</user_query>"}]}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows := map[string]core.DesktopThread{}
	if err := addCursorTranscripts(t.Context(), base, rows); err != nil || len(rows) != 1 || rows["one"].Name != "test" {
		t.Fatal(len(rows), err)
	}
}

// Explicit local smoke test. Never prints workspace names or conversation text.
func TestDesktopInstalledIndex(t *testing.T) {
	if os.Getenv("AI_NPC_TEST_LOCAL_HISTORY") != "1" {
		t.Skip("opt-in")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	start := time.Now()
	home, _ := os.UserHomeDir()
	excluded := map[string]bool{}
	rows, err := cursorDesktopIndex(ctx, cursorGlobalDB(home), excluded)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("index rows", len(rows), time.Since(start))
	if err := addCursorTranscripts(ctx, filepath.Join(home, ".cursor", "projects"), rows); err != nil {
		t.Fatal(err)
	}
	for id := range excluded {
		delete(rows, id)
	}
	t.Log("unique records", len(rows), time.Since(start))
	read := 0
	for _, d := range rows {
		h, err := d.Read(ctx, 10)
		if err != nil {
			t.Log("detail error", err)
			continue
		}
		if len(h) > 0 {
			read++
		}
		if read >= 12 {
			break
		}
	}
	if read == 0 {
		t.Fatal("no readable records")
	}
	t.Log("readable samples", read)
}
