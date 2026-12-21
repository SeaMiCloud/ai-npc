package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

type sharedWorkspaceTestAgent struct {
	stubAgent
	project ExternalProject
	thread  ExternalSession
	listed  []ExternalSession
}

func (a *sharedWorkspaceTestAgent) ExternalSessionsEnabled() bool { return true }

func (a *sharedWorkspaceTestAgent) ListExternalSessions(context.Context, string) (ExternalSessionPage, error) {
	return ExternalSessionPage{Sessions: a.listed}, nil
}

func (a *sharedWorkspaceTestAgent) ReadExternalSession(context.Context, string, bool) (ExternalSession, error) {
	return a.thread, nil
}

func (a *sharedWorkspaceTestAgent) InterruptExternalSession(context.Context, string) error {
	return nil
}

func (a *sharedWorkspaceTestAgent) CreateExternalProject(_ context.Context, name, cwd string) (ExternalProject, error) {
	a.project = ExternalProject{ID: "native-project", Name: name, Roots: []string{cwd}}
	return a.project, nil
}

func (a *sharedWorkspaceTestAgent) CreateExternalSession(_ context.Context, projectID, _ string) (ExternalSession, error) {
	a.thread = ExternalSession{ID: "native-thread", Name: "native-thread", ProjectID: projectID, Cwd: a.project.Roots[0]}
	return a.thread, nil
}

func (a *sharedWorkspaceTestAgent) ReadExternalDrafts(_ context.Context, ids []string) []ExternalSession {
	if len(ids) == 1 && ids[0] == a.thread.ID {
		return []ExternalSession{a.thread}
	}
	return nil
}

func TestSharedWorkspaceCreationUsesExistingBindingAndKeepsDraftAcrossRestart(t *testing.T) {
	agent := &sharedWorkspaceTestAgent{}
	engine := NewEngine("test-project", agent, nil, "", LangEnglish)
	store := filepath.Join(t.TempDir(), "sessions.json")
	engine.sessions = NewSessionManager(store)
	management := NewManagementServer(0, "fixture-secret", nil)
	management.RegisterEngine("test-project", engine)
	handler := management.buildHandler(http.NewServeMux())
	const prefix = "/api/v1/projects/test-project/"
	call := func(method, path, body, token string, status int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, prefix+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		if recorder.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, recorder.Code, recorder.Body.String())
		}
		var result mgmtResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	call(http.MethodPost, "external-projects", `{"name":"Workspace","cwd":"/repo"}`, "", http.StatusUnauthorized)
	call(http.MethodPost, "external-projects", `{"name":"Workspace","cwd":"/repo"}`, "fixture-secret", http.StatusOK)
	call(http.MethodPost, "external-sessions", `{"project_id":"native-project","cwd":"/other"}`, "fixture-secret", http.StatusBadRequest)
	created := call(http.MethodPost, "external-sessions", `{"project_id":"native-project"}`, "fixture-secret", http.StatusOK)
	engine.sessions = NewSessionManager(store)
	page := call(http.MethodGet, "external-sessions", "", "fixture-secret", http.StatusOK)
	var list ExternalSessionPage
	if err := json.Unmarshal(page, &list); err != nil || len(list.Sessions) != 1 || list.Sessions[0].ID != agent.thread.ID || list.Sessions[0].ProjectID != agent.project.ID {
		t.Fatalf("expected the created project session after reloading the session store, got %s", page)
	}
	bound := call(http.MethodPost, "external-sessions/native-thread", "", "fixture-secret", http.StatusOK)
	if string(created) != string(bound) {
		t.Fatalf("binding changed when reopening the same thread: %s / %s", created, bound)
	}
	if items := engine.sessions.AllSessions(); len(items) != 1 || items[0].externalProjectForThread(agent.thread.ID) != agent.project.ID {
		t.Fatal("the pending native project assignment was not retained after reopening")
	}
	agent.listed = []ExternalSession{agent.thread}
	call(http.MethodGet, "external-sessions", "", "fixture-secret", http.StatusOK)
	if pending := engine.sessions.externalDraftIDs(nil); len(pending) != 0 {
		t.Fatalf("native list already contains the thread, still tracking drafts: %v", pending)
	}
}
