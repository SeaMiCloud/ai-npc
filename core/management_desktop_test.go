package core

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type desktopTestAgent struct{ stubAgent }

func (*desktopTestAgent) DesktopSessions(context.Context) ([]DesktopThread, error) {
	read := func(context.Context, int) ([]HistoryEntry, error) {
		return []HistoryEntry{{Role: "user", Content: "original history"}}, nil
	}
	return []DesktopThread{
		{Source: "editor", ID: "older", Workspace: "root/sub", Name: "previous", Updated: time.Unix(123, 0), Read: read},
		{Source: "editor", ID: "newer", Workspace: "root", Name: "newest", Updated: time.Unix(456, 0), Read: read, ResumeID: "newer"},
	}, nil
}

func TestManagementDesktopHistoryAndResume(t *testing.T) {
	_, server, e := testManagementServer(t, "tok")
	e.agent = &desktopTestAgent{}
	endpoint := server.URL + "/api/v1/projects/test-project/sessions"
	var page struct{ Sessions []struct{ ID, Name string } }
	list := func() {
		resp := mgmtGet(t, endpoint, "tok")
		if !resp.OK || json.Unmarshal(resp.Data, &page) != nil || len(page.Sessions) != 2 {
			t.Fatal(string(resp.Data))
		}
	}
	list()
	if page.Sessions[0].Name != "newest" {
		t.Fatal("out of order")
	}
	id := page.Sessions[0].ID
	detail := mgmtGet(t, endpoint+"/"+id, "tok")
	var row struct {
		History []HistoryEntry
		ID      string
	}
	if !detail.OK || json.Unmarshal(detail.Data, &row) != nil || len(row.History) != 1 || len(e.sessions.AllSessions()) != 0 {
		t.Fatal("reading changed local sessions")
	}
	if mgmtGet(t, endpoint+"/desktop-invalid", "tok").OK || mgmtPost(t, endpoint+"/"+page.Sessions[1].ID+"/resume", "tok", map[string]any{}).OK {
		t.Fatal("unknown or read-only session accepted")
	}
	recent := mgmtGet(t, server.URL+"/api/v1/recent-sessions", "tok")
	var result recentSessionPage
	if !recent.OK || json.Unmarshal(recent.Data, &result) != nil || len(result.Sessions) != 2 || !result.Sessions[0].StatusUnknown || result.Sessions[0].ID != id {
		t.Fatal(string(recent.Data))
	}
	bound := mgmtPost(t, endpoint+"/"+id+"/resume", "tok", map[string]any{})
	if !bound.OK || json.Unmarshal(bound.Data, &row) != nil || e.sessions.FindByID(row.ID) == nil || e.sessions.FindByID(row.ID).GetAgentSessionID() != "newer" {
		t.Fatal("missing binding")
	}
	list()
}

func TestManagementDesktopHistoryRequiresAuth(t *testing.T) {
	_, server, e := testManagementServer(t, "")
	e.agent = &desktopTestAgent{}
	resp := mgmtGet(t, server.URL+"/api/v1/projects/test-project/sessions", "")
	var page struct{ Sessions []any }
	if !resp.OK || json.Unmarshal(resp.Data, &page) != nil || len(page.Sessions) != 0 {
		t.Fatal("private histories exposed")
	}
}
