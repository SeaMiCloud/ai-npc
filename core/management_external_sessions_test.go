package core

import (
	"context"
	"encoding/json"
	"testing"
)

type externalSessionTestAgent struct{ stubAgent }

func (*externalSessionTestAgent) ExternalSessionsEnabled() bool { return true }
func (*externalSessionTestAgent) ListExternalSessions(_ context.Context, cursor string) (ExternalSessionPage, error) {
	return ExternalSessionPage{Sessions: []ExternalSession{{ID: "alpha", Cwd: "/one"}, {ID: "beta", Cwd: "/two"}}, NextCursor: cursor}, nil
}
func (*externalSessionTestAgent) ReadExternalSession(_ context.Context, id string, history bool) (ExternalSession, error) {
	session := ExternalSession{ID: id, Name: id, Cwd: "/" + id, Busy: id == "alpha"}
	if history {
		session.History = []HistoryEntry{{Role: "user", Content: id}}
	}
	return session, nil
}

func (*externalSessionTestAgent) InterruptExternalSession(_ context.Context, _ string) error {
	return nil
}

func TestMgmt_ExternalSessionsUseSeparateBindings(t *testing.T) {
	_, server, e := testManagementServer(t, "tok")
	e.agent = &externalSessionTestAgent{}
	endpoint := server.URL + "/api/v1/projects/test-project/external-sessions"
	listed := mgmtGet(t, endpoint+"?cursor=next", "tok")
	var page ExternalSessionPage
	if !listed.OK || json.Unmarshal(listed.Data, &page) != nil || len(page.Sessions) != 2 || page.NextCursor != "next" {
		t.Fatalf("list: %s", listed.Data)
	}
	keys := map[string]string{}
	for _, id := range []string{"alpha", "beta", "alpha"} {
		bound := mgmtPost(t, endpoint+"/"+id, "tok", map[string]any{})
		var result struct {
			Key    string          `json:"session_key"`
			ID     string          `json:"session_id"`
			Thread ExternalSession `json:"thread"`
		}
		if !bound.OK || json.Unmarshal(bound.Data, &result) != nil || result.Thread.ID != id || len(result.Thread.History) != 1 || result.Thread.History[0].Content != id {
			t.Fatalf("attach %s: %s (%s)", id, bound.Data, bound.Error)
		}
		saved := e.sessions.FindByID(result.ID)
		if saved == nil || saved.GetAgentSessionID() != id || e.sessions.ActiveSessionID(result.Key) != result.ID {
			t.Fatalf("wrong binding for %s", id)
		}
		if key := keys[id]; key != "" && key != result.Key {
			t.Fatalf("unstable key for %s", id)
		}
		keys[id] = result.Key
	}
	if keys["alpha"] == keys["beta"] {
		t.Fatal("projects share state")
	}
}
