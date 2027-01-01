package core

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const recentPageSize = 6

type recentSession struct {
	ID             string                `json:"id"`
	Project        string                `json:"project"`
	Name           string                `json:"name"`
	UpdatedAt      time.Time             `json:"updated_at"`
	Busy           bool                  `json:"busy"`
	Active         bool                  `json:"active"`
	Live           bool                  `json:"live"`
	StatusUnknown  bool                  `json:"status_unknown,omitempty"`
	DesktopProject string                `json:"desktop_project,omitempty"`
	Last           *recentMessagePreview `json:"last_message,omitempty"`
}

type recentMessagePreview struct {
	Content string `json:"content"`
}

type recentSessionSnapshot struct {
	id      string
	created time.Time
	sources map[string][]recentSession
	rows    []recentSession
	partial bool
}

type recentSessionCache struct {
	refresh sync.Mutex
	mu      sync.Mutex
	pages   []recentSessionSnapshot
}

type recentSessionPage struct {
	Sessions   []recentSession `json:"sessions"`
	NextCursor string          `json:"next_cursor,omitempty"`
	Partial    bool            `json:"partial,omitempty"`
}

func (m *ManagementServer) handleRecentSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		mgmtError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var snapshot recentSessionSnapshot
	offset := 0
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		id, position, ok := strings.Cut(cursor, ".")
		var positionErr error
		offset, positionErr = strconv.Atoi(position)
		if !ok || id == "" || positionErr != nil || offset < 1 {
			mgmtError(w, http.StatusBadRequest, "invalid recent sessions cursor")
			return
		}
		m.recentSessions.mu.Lock()
		for _, page := range m.recentSessions.pages {
			if page.id == id && time.Since(page.created) < 10*time.Minute {
				snapshot = page
				break
			}
		}
		m.recentSessions.mu.Unlock()
		if snapshot.id == "" || offset >= len(snapshot.rows) {
			mgmtError(w, http.StatusGone, "recent sessions cursor expired")
			return
		}
	} else {
		snapshot = m.refreshRecentSessions(r.Context())
	}

	end := min(offset+recentPageSize, len(snapshot.rows))
	page := recentSessionPage{Sessions: snapshot.rows[offset:end], Partial: snapshot.partial}
	if page.Sessions == nil {
		page.Sessions = []recentSession{}
	}
	if end < len(snapshot.rows) {
		page.NextCursor = fmt.Sprintf("%s.%d", snapshot.id, end)
	}
	sessionJSON(w, r, page)
}

func (m *ManagementServer) refreshRecentSessions(ctx context.Context) recentSessionSnapshot {
	cache := &m.recentSessions
	cache.refresh.Lock()
	defer cache.refresh.Unlock()

	cache.mu.Lock()
	var previous recentSessionSnapshot
	if len(cache.pages) != 0 {
		previous = cache.pages[0]
	}
	cache.mu.Unlock()
	if time.Since(previous.created) < 15*time.Second {
		return previous
	}

	m.mu.RLock()
	engines := maps.Clone(m.engines)
	m.mu.RUnlock()
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	next := recentSessionSnapshot{sources: make(map[string][]recentSession)}
	for project, engine := range engines {
		rows, err := collectRecentSessions(ctx, project, engine)
		desktop, desktopErr := m.desktopRows(ctx, engine)
		if desktopErr != nil {
			next.partial = true
		}
		for _, d := range desktop {
			rows = append(rows, recentSession{ID: d.key(), Project: project, Name: d.Name, UpdatedAt: d.Updated, StatusUnknown: true, DesktopProject: d.Workspace})
		}
		if err != nil {
			next.partial = true
			slog.Debug("recent sessions source unavailable", "project", project, "error", err)
			if saved, ok := previous.sources[project]; ok {
				rows = saved
			}
		}
		next.sources[project] = rows
		next.rows = append(next.rows, rows...)
	}
	sort.Slice(next.rows, func(i, j int) bool {
		a, b := next.rows[i], next.rows[j]
		if a.Busy != b.Busy {
			return a.Busy
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			return a.UpdatedAt.After(b.UpdatedAt)
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.ID < b.ID
	})

	cache.mu.Lock()
	defer cache.mu.Unlock()
	next.id, next.created = rand.Text(), time.Now()
	cache.pages = append([]recentSessionSnapshot{next}, cache.pages...)
	if len(cache.pages) > 12 {
		cache.pages = cache.pages[:12:12]
	}
	return next
}

func collectRecentSessions(ctx context.Context, project string, engine *Engine) ([]recentSession, error) {
	if provider, ok := engine.agent.(ExternalSessionProvider); ok && provider.ExternalSessionsEnabled() {
		threads, err := recentExternalThreads(ctx, provider)
		byID := make(map[string]recentSession, len(threads))
		for _, thread := range threads {
			row := byID[thread.ID]
			updated := time.Unix(thread.UpdatedAt, 0)
			if row.ID == "" || updated.After(row.UpdatedAt) {
				row = recentSession{ID: thread.ID, Project: project, Name: thread.Name, UpdatedAt: updated, Busy: row.Busy}
			}
			row.Busy = row.Busy || thread.Busy
			byID[thread.ID] = row
		}
		rows := make([]recentSession, 0, len(byID))
		for _, row := range byID {
			rows = append(rows, row)
		}
		return rows, err
	}
	keys, active := engine.sessions.SessionKeyMap()
	engine.interactiveMu.Lock()
	live := make(map[string]bool, len(engine.interactiveStates))
	for key := range engine.interactiveStates {
		live[key] = true
	}
	engine.interactiveMu.Unlock()
	var rows []recentSession
	for _, session := range engine.sessions.AllSessions() {
		session.mu.Lock()
		row := recentSession{
			ID: session.ID, Project: project, Name: session.Name, UpdatedAt: session.UpdatedAt,
			Busy: session.busy, Active: active[session.ID], Live: live[keys[session.ID]],
		}
		if n := len(session.History); n > 0 {
			preview := session.History[n-1].Content
			for index := range preview {
				if index >= 200 {
					preview = preview[:index]
					break
				}
			}
			row.Last = &recentMessagePreview{Content: preview}
		}
		session.mu.Unlock()
		rows = append(rows, row)
	}
	return rows, nil
}

func recentExternalThreads(ctx context.Context, provider ExternalSessionProvider) ([]ExternalSession, error) {
	if provider, ok := provider.(interface {
		ListRecentExternalSessions(context.Context) ([]ExternalSession, error)
	}); ok {
		return provider.ListRecentExternalSessions(ctx)
	}
	seen := map[string]bool{}
	var rows []ExternalSession
	for cursor := ""; !seen[cursor]; {
		seen[cursor] = true
		page, err := provider.ListExternalSessions(ctx, cursor)
		if err != nil {
			return rows, err
		}
		rows = append(rows, page.Sessions...)
		cursor = page.NextCursor
		if cursor == "" {
			break
		}
	}
	return rows, nil
}
