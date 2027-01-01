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
	id         string
	created    time.Time
	sources    map[string][]recentSession
	rows       []recentSession
	partial    bool
	refreshing bool
}

type recentSessionCache struct {
	refresh sync.Mutex
	mu      sync.Mutex
	pages   []recentSessionSnapshot
}

type recentSessionPage struct {
	Refreshing bool            `json:"refreshing,omitempty"`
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

	limit := recentPageSize
	if offset == 0 {
		if requested, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && requested > limit {
			limit = min(requested, 600)
		}
	}
	end := min(offset+limit, len(snapshot.rows))
	page := recentSessionPage{Sessions: snapshot.rows[offset:end], Partial: snapshot.partial, Refreshing: snapshot.refreshing}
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
	if time.Since(previous.created) < 2*time.Second {
		return previous
	}

	m.mu.RLock()
	engines := maps.Clone(m.engines)
	m.mu.RUnlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	next := recentSessionSnapshot{sources: make(map[string][]recentSession)}
	type result struct {
		name                string
		rows                []recentSession
		refreshing, partial bool
		err                 error
	}
	completed := make(chan result, len(engines))
	pending := make(map[string]bool)
	for project, engine := range engines {
		if !engine.ApplicationEnabled() {
			continue
		}
		pending[project] = true
		go func() {
			var r result
			r.name = project
			if idx, ok := engine.agent.(ExternalSessionIndexer); ok {
				if external, ok := engine.agent.(ExternalSessionProvider); ok && external.ExternalSessionsEnabled() {
					page, err := idx.ListExternalIndex(ctx)
					r.rows = externalRecentRows(project, page.Sessions)
					r.err, r.refreshing, r.partial = err, page.Refreshing, page.Partial
					completed <- r
					return
				}
			}
			r.rows, r.err = collectRecentSessions(ctx, project, engine)
			desktop, err := m.desktopRows(ctx, engine)
			if err != nil {
				r.partial = true
			}
			for _, d := range desktop {
				r.rows = append(r.rows, recentSession{ID: d.key(), Project: project, Name: d.Name, UpdatedAt: d.Updated, StatusUnknown: true, DesktopProject: d.Workspace})
			}
			completed <- r
		}()
	}
	for len(pending) > 0 {
		select {
		case r := <-completed:
			delete(pending, r.name)
			next.refreshing = next.refreshing || r.refreshing
			next.partial = next.partial || r.partial || r.err != nil
			if r.err != nil {
				slog.Debug("recent sessions source unavailable", "project", r.name, "error", r.err)
				r.rows = mergeRecentFallback(r.rows, previous.sources[r.name])
			}
			next.sources[r.name] = r.rows
		case <-ctx.Done():
			next.partial = true
			for name := range pending {
				next.sources[name] = mergeRecentFallback(nil, previous.sources[name])
			}
			pending = nil
		}
	}
	for _, rows := range next.sources {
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

	if ctx.Err() == context.Canceled {
		return next
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	next.id, next.created = rand.Text(), time.Now()
	cache.pages = append([]recentSessionSnapshot{next}, cache.pages...)
	if len(cache.pages) > 36 {
		cache.pages = cache.pages[:36:36]
	}
	return next
}

func collectRecentSessions(ctx context.Context, project string, engine *Engine) ([]recentSession, error) {
	if provider, ok := engine.agent.(ExternalSessionProvider); ok && provider.ExternalSessionsEnabled() {
		threads, err := recentExternalThreads(ctx, provider)
		return externalRecentRows(project, threads), err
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

func externalRecentRows(project string, threads []ExternalSession) []recentSession {
	rows := make([]recentSession, 0, len(threads))
	known := make(map[string]int, len(threads))
	for _, thread := range threads {
		row := recentSession{ID: thread.ID, Project: project, Name: thread.Name, UpdatedAt: time.Unix(thread.UpdatedAt, 0), Busy: thread.Busy, StatusUnknown: thread.StatusUnknown}
		if i, ok := known[row.ID]; ok {
			old := rows[i]
			if old.UpdatedAt.After(row.UpdatedAt) {
				row = old
			}
			row.Busy = old.Busy || thread.Busy
			rows[i] = row
		} else {
			known[row.ID] = len(rows)
			rows = append(rows, row)
		}
	}
	return rows
}

// Only reuse missing entries. A partial refresh must never overwrite current
// activity with stale flags, or present unverifiable activity as idle.
func mergeRecentFallback(fresh, saved []recentSession) []recentSession {
	seen := make(map[string]bool, len(fresh))
	for _, row := range fresh {
		seen[row.ID] = true
	}
	for _, row := range saved {
		if seen[row.ID] {
			continue
		}
		row.Busy, row.Live, row.Active, row.StatusUnknown = false, false, false, true
		fresh = append(fresh, row)
	}
	return fresh
}
