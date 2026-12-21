package providersync

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSyncIfProviderChangedUpdatesRolloutAndSQLite(t *testing.T) {
	home := t.TempDir()
	state := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("model_provider = \"new-provider\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rollout := filepath.Join(home, "sessions", "2026", "01", "rollout-test.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0700); err != nil {
		t.Fatal(err)
	}
	metadata, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]any{"id": "thread-1", "model_provider": "old-provider"}})
	if err := os.WriteFile(rollout, append(metadata, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(home, "sqlite", "state_5.sqlite")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE threads (id TEXT PRIMARY KEY, model_provider TEXT); INSERT INTO threads VALUES ('thread-1', 'old-provider');"); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	result, err := SyncIfProviderChanged(context.Background(), state)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || result.Provider != "new-provider" || result.RolloutFiles != 1 || result.SQLiteRows != 1 || result.BackupDirectory == "" {
		t.Fatalf("unexpected sync result: %+v", result)
	}
	var record struct {
		Payload struct {
			Provider string `json:"model_provider"`
		} `json:"payload"`
	}
	data, _ := os.ReadFile(rollout)
	if err := json.Unmarshal(data, &record); err != nil || record.Payload.Provider != "new-provider" {
		t.Fatalf("rollout provider = %q, err = %v", record.Payload.Provider, err)
	}
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var provider string
	if err := db.QueryRow("SELECT model_provider FROM threads WHERE id='thread-1'").Scan(&provider); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	if provider != "new-provider" {
		t.Fatalf("sqlite provider = %q", provider)
	}
	second, err := SyncIfProviderChanged(context.Background(), state)
	if err != nil || second.Changed {
		t.Fatalf("second sync should be a no-op: %+v, %v", second, err)
	}
}
