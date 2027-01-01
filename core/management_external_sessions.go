package core

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ExternalSessionProvider connects a project to conversations owned by a separate runtime.
type ExternalSessionProvider interface {
	ExternalSessionsEnabled() bool
	ListExternalSessions(ctx context.Context, cursor string) (ExternalSessionPage, error)
	ReadExternalSession(ctx context.Context, id string, history bool) (ExternalSession, error)
	InterruptExternalSession(ctx context.Context, id string) error
}

// ExternalWorkspaceCreator writes projects and sessions in the shared runtime.
type ExternalWorkspaceCreator interface {
	CreateExternalProject(ctx context.Context, name, cwd string) (ExternalProject, error)
	CreateExternalSession(ctx context.Context, projectID, cwd string) (ExternalSession, error)
}

// ExternalDraftReader finds empty threads omitted from a runtime's normal listing.
type ExternalDraftReader interface {
	ReadExternalDrafts(ctx context.Context, ids []string) []ExternalSession
}

// ExternalProjectAssigner lets an attached runtime save the requested project
// once a new conversation has been indexed.
type ExternalProjectAssigner interface {
	SetExternalProjectID(id string)
}

type ExternalSession struct {
	StatusUnknown bool                   `json:"status_unknown,omitempty"`
	ID            string                 `json:"id"`
	ProjectID     string                 `json:"project_id,omitempty"`
	UpdatedAt     int64                  `json:"updated_at,omitempty"`
	Name          string                 `json:"name"`
	Cwd           string                 `json:"cwd"`
	Busy          bool                   `json:"busy"`
	History       []HistoryEntry         `json:"history,omitempty"`
	Activity      []ExternalTurnActivity `json:"activity,omitempty"`
}

// ExternalActivityProvider exposes sanitized activity from an external runtime.
type ExternalActivityProvider interface {
	ReadExternalSessionActivity(ctx context.Context, id string) (ExternalSession, error)
}

type ExternalTurnActivity struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Headline string `json:"headline,omitempty"`
	Commands int    `json:"commands"`
	Running  int    `json:"running_commands"`
	Files    int    `json:"files"`
	Searches int    `json:"searches"`
	Tools    int    `json:"tools"`
}

type ExternalModelChoice struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

type ExternalModel struct {
	Model         string   `json:"model"`
	Name          string   `json:"name"`
	DefaultEffort string   `json:"default_effort,omitempty"`
	Efforts       []string `json:"efforts"`
}

type ExternalModelOptions struct {
	Models []ExternalModel     `json:"models"`
	Choice ExternalModelChoice `json:"choice"`
}

type ExternalModelProvider interface {
	ExternalModelOptions(ctx context.Context, id string) (ExternalModelOptions, error)
	SetExternalModel(ctx context.Context, id string, choice ExternalModelChoice) error
}

type ExternalProject struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Roots []string `json:"roots"`
}

// ExternalSessionIndexer separates live metadata from slower history discovery.
type ExternalSessionIndexer interface {
	ListExternalIndex(context.Context) (ExternalSessionPage, error)
}

type ExternalSessionPage struct {
	Refreshing bool              `json:"refreshing,omitempty"`
	Partial    bool              `json:"partial,omitempty"`
	Projects   []ExternalProject `json:"projects,omitempty"`
	Sessions   []ExternalSession `json:"sessions"`
	NextCursor string            `json:"next_cursor,omitempty"`
}

func (m *ManagementServer) externalWorkspaceCreator(w http.ResponseWriter, e *Engine) ExternalWorkspaceCreator {
	if m.token == "" {
		mgmtError(w, http.StatusForbidden, "Creating shared projects and sessions requires a management token")
		return nil
	}
	provider, enabled := e.agent.(ExternalSessionProvider)
	creator, supported := e.agent.(ExternalWorkspaceCreator)
	if !enabled || !supported || !provider.ExternalSessionsEnabled() {
		mgmtError(w, http.StatusNotFound, "Creating shared projects and sessions is unavailable for this application")
		return nil
	}
	return creator
}

func decodeExternalCreation(w http.ResponseWriter, r *http.Request, body any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	decoder.DisallowUnknownFields()
	return decoder.Decode(body) == nil && decoder.Decode(new(any)) == io.EOF
}

func (m *ManagementServer) handleExternalProjectCreate(w http.ResponseWriter, r *http.Request, e *Engine) {
	if r.Method != http.MethodPost {
		mgmtError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	creator := m.externalWorkspaceCreator(w, e)
	if creator == nil {
		return
	}
	var req struct {
		Name string `json:"name"`
		Cwd  string `json:"cwd"`
	}
	if !decodeExternalCreation(w, r, &req) || strings.TrimSpace(req.Cwd) == "" {
		mgmtError(w, http.StatusBadRequest, "An existing project directory is required")
		return
	}
	project, err := creator.CreateExternalProject(r.Context(), strings.TrimSpace(req.Name), strings.TrimSpace(req.Cwd))
	if err != nil {
		mgmtError(w, http.StatusBadRequest, err.Error())
		return
	}
	mgmtJSON(w, http.StatusOK, project)
}

func (m *ManagementServer) handleExternalSessionCreate(w http.ResponseWriter, r *http.Request, project string, e *Engine) {
	creator := m.externalWorkspaceCreator(w, e)
	if creator == nil {
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		Cwd       string `json:"cwd"`
	}
	if !decodeExternalCreation(w, r, &req) {
		mgmtError(w, http.StatusBadRequest, "Invalid shared session request")
		return
	}
	req.Cwd, req.ProjectID = strings.TrimSpace(req.Cwd), strings.TrimSpace(req.ProjectID)
	if (req.ProjectID == "") == (req.Cwd == "") || len(req.ProjectID) > 100 {
		mgmtError(w, http.StatusBadRequest, "Select a shared project or an existing project directory")
		return
	}
	thread, err := creator.CreateExternalSession(r.Context(), req.ProjectID, req.Cwd)
	if err != nil {
		mgmtError(w, http.StatusBadRequest, err.Error())
		return
	}
	if thread.ID == "" || thread.Cwd == "" {
		mgmtError(w, http.StatusBadGateway, "The external runtime did not return the new session")
		return
	}
	m.bindExternalSession(w, r, project, e, thread, true)
}

func (m *ManagementServer) handleExternalSessions(w http.ResponseWriter, r *http.Request, project string, e *Engine, threadID string) {
	provider, ok := e.agent.(ExternalSessionProvider)
	if !ok || !provider.ExternalSessionsEnabled() {
		mgmtError(w, http.StatusNotFound, "external sessions are unavailable for this project")
		return
	}
	if threadID == "" {
		if r.Method == http.MethodPost {
			m.handleExternalSessionCreate(w, r, project, e)
			return
		}
		if r.Method != http.MethodGet {
			mgmtError(w, http.StatusMethodNotAllowed, "GET or POST only")
			return
		}
		cursor := r.URL.Query().Get("cursor")
		var page ExternalSessionPage
		var err error
		if idx, ok := provider.(ExternalSessionIndexer); ok && cursor == "" && r.URL.Query().Get("index") == "1" {
			page, err = idx.ListExternalIndex(r.Context())
		} else {
			page, err = provider.ListExternalSessions(r.Context(), cursor)
		}
		if err != nil {
			mgmtError(w, http.StatusBadGateway, err.Error())
			return
		}
		if drafts, ok := e.agent.(ExternalDraftReader); ok {
			ids := e.sessions.externalDraftIDs(page.Sessions)
			if cursor == "" && !page.Refreshing && len(ids) > 0 {
				page.Sessions = append(drafts.ReadExternalDrafts(r.Context(), ids), page.Sessions...)
			}
		}
		if page.Sessions == nil {
			page.Sessions = []ExternalSession{}
		}
		sessionJSON(w, r, page)
		return
	}
	threadID, interrupt := strings.CutSuffix(threadID, "/interrupt")
	threadID, models := strings.CutSuffix(threadID, "/models")
	if (interrupt && models) || strings.Contains(threadID, "/") || threadID == "" || len(threadID) > 100 {
		mgmtError(w, http.StatusBadRequest, "invalid external session ID")
		return
	}
	if models {
		handleExternalModelOptions(w, r, e, threadID)
		return
	}
	if interrupt {
		if r.Method != http.MethodPost {
			mgmtError(w, http.StatusMethodNotAllowed, "POST only")
			return
		}
		if err := provider.InterruptExternalSession(r.Context(), threadID); err != nil {
			mgmtError(w, http.StatusBadGateway, err.Error())
			return
		}
		mgmtOK(w, "interrupt requested")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		mgmtError(w, http.StatusMethodNotAllowed, "GET or POST only")
		return
	}
	var thread ExternalSession
	var err error
	if activity, ok := e.agent.(ExternalActivityProvider); ok && r.Method == http.MethodGet && r.URL.Query().Get("activity") == "1" {
		thread, err = activity.ReadExternalSessionActivity(r.Context(), threadID)
	} else {
		thread, err = provider.ReadExternalSession(r.Context(), threadID, r.Method == http.MethodPost)
	}
	if err != nil {
		mgmtError(w, http.StatusBadGateway, err.Error())
		return
	}
	if thread.ID != threadID || thread.Cwd == "" {
		mgmtError(w, http.StatusBadGateway, "the external runtime did not return the selected session")
		return
	}
	if r.Method == http.MethodGet {
		sessionJSON(w, r, thread)
		return
	}
	m.bindExternalSession(w, r, project, e, thread, false)
}

func (m *ManagementServer) bindExternalSession(w http.ResponseWriter, r *http.Request, project string, e *Engine, thread ExternalSession, draft bool) {
	// A stable key per project and thread keeps concurrent turns and approvals isolated.
	key := fmt.Sprintf("bridge:web-admin:%s:external-%x", project, sha256.Sum256([]byte(thread.ID)))
	projectID := ""
	if draft {
		projectID = thread.ProjectID
	}
	session := e.sessions.switchToAgentSession(key, thread.ID, e.agent.Name(), thread.Name, draft, projectID)
	// Render the remote history directly. The local session continues to track messages sent through ai-npc.
	sessionJSON(w, r, map[string]any{"session_id": session.ID, "session_key": key, "thread": thread})
}

func handleExternalModelOptions(w http.ResponseWriter, r *http.Request, e *Engine, threadID string) {
	provider, ok := e.agent.(ExternalModelProvider)
	if !ok {
		mgmtError(w, http.StatusNotFound, "model switching is unavailable for this runtime")
		return
	}
	switch r.Method {
	case http.MethodGet:
		options, err := provider.ExternalModelOptions(r.Context(), threadID)
		if err != nil {
			mgmtError(w, http.StatusBadGateway, "could not load the available models")
			return
		}
		mgmtJSON(w, http.StatusOK, options)
	case http.MethodPut:
		var choice *ExternalModelChoice
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&choice); err != nil || choice == nil || decoder.Decode(new(any)) != io.EOF {
			mgmtError(w, http.StatusBadRequest, "invalid model selection")
			return
		}
		if err := provider.SetExternalModel(r.Context(), threadID, *choice); err != nil {
			mgmtError(w, http.StatusBadRequest, "the selected model or effort could not be applied")
			return
		}
		mgmtJSON(w, http.StatusOK, choice)
	default:
		mgmtError(w, http.StatusMethodNotAllowed, "GET or PUT only")
	}
}
