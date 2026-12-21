package codex

import (
	"encoding/json"
	"testing"
)

func TestSharedThreadListFiltersBackgroundSessions(t *testing.T) {
	const fixture = `[
    {"id":"00000000-0000-0000-0000-000000000001","name":"Fix navigation","cwd":"C:/repo","source":"vscode","threadSource":"user"},
    {"id":"00000000-0000-0000-0000-000000000002","name":"Fix navigation","cwd":"C:/repo","source":{"subAgent":{"thread_spawn":{"parent_thread_id":"parent"}}}},
    {"id":"00000000-0000-0000-0000-000000000003","name":"Fix navigation","cwd":"C:/repo","threadSource":"guardian_review"},
    {"id":"00000000-0000-0000-0000-000000000004","name":"Fix navigation","cwd":"C:/repo","parentThreadId":"parent"},
    {"id":"00000000-0000-0000-0000-000000000005","name":"Fix navigation","cwd":"C:/repo","source":"vscode","threadSource":"user"},
    {"id":"00000000-0000-0000-0000-000000000006","name":"Fix navigation","cwd":"C:/repo","ephemeral":true}
  ]`
	var threads []sharedThread
	if err := json.Unmarshal([]byte(fixture), &threads); err != nil {
		t.Fatal(err)
	}
	page := visibleSharedThreads(threads)
	if len(page) != 2 || page[0].ID != threads[0].ID || page[1].ID != threads[4].ID {
		t.Fatalf("expected two independent user conversations, got %+v", page)
	}
}
