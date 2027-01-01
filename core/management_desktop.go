package core

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DesktopSessionProvider exposes discoverable local histories. Read is bound
// to the enumerated record, never a pathname supplied by an HTTP client.
type DesktopSessionProvider interface {
	DesktopSessions(context.Context) ([]DesktopThread, error)
}

type DesktopThread struct {
	Source, ID, Name, Workspace string
	Updated                     time.Time
	// A nonempty ResumeID means the configured CLI can resume this exact
	// conversation in its configured work directory.
	ResumeID, ResumeDir string
	PromptsOnly         bool
	Read                func(context.Context, int) ([]HistoryEntry, error)
}

func (d DesktopThread) key() string {
	return fmt.Sprintf("desktop-%x", sha256.Sum256([]byte(d.Source+"\x00"+d.ID)))
}

type desktopIndex struct {
	mu    sync.Mutex
	until time.Time
	rows  []DesktopThread
	err   error
}

func (e *Engine) desktopThreads(ctx context.Context) ([]DesktopThread, error) {
	provider, ok := e.agent.(DesktopSessionProvider)
	if !ok {
		return nil, nil
	}
	cache := &e.desktop
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if time.Now().Before(cache.until) {
		return cache.rows, cache.err
	}
	rows, err := provider.DesktopSessions(ctx)
	if ctx.Err() != nil {
		return cache.rows, ctx.Err()
	}
	if err == nil || len(cache.rows) == 0 {
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Updated.Equal(rows[j].Updated) {
				return rows[i].ID < rows[j].ID
			}
			return rows[i].Updated.After(rows[j].Updated)
		})
		cache.rows = rows
	}
	cache.err = err
	cache.until = time.Now().Add(30 * time.Second)
	return cache.rows, err
}

func (m *ManagementServer) desktopEnabled(e *Engine) bool {
	_, ok := e.agent.(DesktopSessionProvider)
	return m.token != "" && ok && e.ApplicationEnabled()
}

// Prefer a live AI-NPC session to a duplicate CLI transcript.
func (m *ManagementServer) desktopRows(ctx context.Context, e *Engine) ([]DesktopThread, error) {
	if !m.desktopEnabled(e) {
		return nil, nil
	}
	all, err := e.desktopThreads(ctx)
	known := e.sessions.HiddenAgentSessionIDs()
	for _, session := range e.sessions.AllSessions() {
		if id := session.GetAgentSessionID(); id != "" {
			known[id] = struct{}{}
		}
	}
	rows := make([]DesktopThread, 0, len(all))
	for _, d := range all {
		if _, exists := known[d.ID]; exists {
			continue
		}
		rows = append(rows, d)
	}
	return rows, err
}

func (d DesktopThread) canResume(e *Engine) bool {
	wd, ok := e.agent.(interface{ GetWorkDir() string })
	return d.ResumeID != "" && (d.ResumeDir == "" || (ok && d.ResumeDir == wd.GetWorkDir()))
}

func desktopRow(e *Engine, d DesktopThread) map[string]any {
	return map[string]any{
		"id": d.key(), "agent_type": e.agent.Name(), "name": d.Name, "session_key": "",
		"desktop_project": d.Workspace, "desktop_source": d.Source, "can_resume": d.canResume(e), "prompts_only": d.PromptsOnly,
		"created_at": d.Updated, "updated_at": d.Updated, "active": false, "live": false,
		"history_count": 0, "last_message": nil, "status_unknown": true,
	}
}

func (m *ManagementServer) desktopDetail(w http.ResponseWriter, r *http.Request, e *Engine, project, rest string) {
	if !m.desktopEnabled(e) {
		mgmtError(w, 404, "session not found")
		return
	}
	id, resume := strings.CutSuffix(rest, "/resume")
	if (resume && r.Method != "POST") || (!resume && r.Method != "GET") {
		mgmtError(w, 405, "unsupported session operation")
		return
	}
	threads, _ := m.desktopRows(r.Context(), e)
	for _, d := range threads {
		if d.key() != id {
			continue
		}
		if resume && !d.canResume(e) {
			mgmtError(w, 409, "history only")
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("history_limit"))
		if limit <= 0 || limit > 500 {
			limit = 200
		}
		history, err := d.Read(r.Context(), limit)
		if err != nil {
			mgmtError(w, 502, "could not read desktop history")
			return
		}
		row := desktopRow(e, d)
		if history == nil {
			history = []HistoryEntry{}
		}
		row["history"], row["history_count"] = history, len(history)
		if resume {
			key := "bridge:web-admin:" + project + ":" + id
			session := e.sessions.SwitchToAgentSession(key, d.ResumeID, e.agent.Name(), d.Name)
			session.mu.Lock()
			if len(session.History) == 0 {
				session.History = append([]HistoryEntry(nil), history...)
			}
			session.mu.Unlock()
			e.sessions.Save()
			row["id"], row["active"], row["session_key"] = session.ID, true, key
			row["can_resume"], row["status_unknown"] = false, false
		}
		sessionJSON(w, r, row)
		return
	}
	mgmtError(w, 404, "desktop session unavailable")
}
