package codex

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
)

// Per-agent metadata only. Never attach to a running turn just to render a list.
type sharedIndex struct {
	mu                     sync.Mutex
	history, loaded        []core.ExternalSession
	projects               []core.ExternalProject
	scanning               bool
	retry, liveUntil       time.Time
	scanFailed, liveFailed bool
	liveDone               chan struct{}
	cancel                 context.CancelFunc
}

func (c *sharedIndex) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
}

// One background scan per agent. Publish pages as they arrive, and only
// replace a previously complete index after reaching the last page.
func (a *Agent) scanHistory(ctx context.Context) {
	c := &a.index
	complete := false
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.cancel()
		c.cancel = nil
		c.scanning = false
		c.scanFailed = !complete
		ttl := time.Minute
		if !complete {
			ttl = 10 * time.Second
		}
		c.retry = time.Now().Add(ttl)
	}()
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	projects := listSharedProjects(conn)
	c.mu.Lock()
	if projects != nil {
		c.projects = projects
	}
	cold := len(c.history) == 0
	c.mu.Unlock()
	seen := map[string]bool{}
	var rows []core.ExternalSession
	for cursor := ""; !seen[cursor]; {
		seen[cursor] = true
		page, err := listSharedThreadsPage(conn, cursor)
		if err != nil {
			return
		}
		rows = append(rows, page.Sessions...)
		cursor = page.NextCursor
		if cold || cursor == "" {
			c.mu.Lock()
			c.history = rows[:len(rows):len(rows)]
			c.mu.Unlock()
		}
		if cursor == "" {
			complete = true
			return
		}
	}
}

func (a *Agent) readLoaded(ctx context.Context) ([]core.ExternalSession, error) {
	return a.loadedSessions(ctx, false)
}

// LiveActivity includes child and ephemeral threads hidden by the history UI.
func (a *Agent) LiveActivity(ctx context.Context) (map[string]bool, error) {
	rows, err := a.loadedSessions(ctx, true)
	if err != nil {
		return nil, err
	}
	status := make(map[string]bool, len(rows))
	for _, row := range rows {
		status[row.ID] = row.Busy
	}
	return status, nil
}
func (a *Agent) loadedSessions(ctx context.Context, activity bool) ([]core.ExternalSession, error) {
	ctx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer cancel()
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	var ids []string
	seen := map[string]bool{}
	for cursor := ""; ; {
		if seen[cursor] {
			return nil, errors.New("codex: repeated loaded thread cursor")
		}
		seen[cursor] = true
		var part struct {
			Data       []string
			NextCursor string
		}
		params := map[string]any{"limit": 100}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if err = conn.request("thread/loaded/list", params, &part); err != nil {
			return nil, err
		}
		for _, id := range part.Data {
			if validSharedThreadID(id) {
				ids = append(ids, id)
			}
		}
		cursor = part.NextCursor
		if cursor == "" {
			break
		}
	}
	threads := make([]sharedThread, len(ids))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i, id := range ids {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			thread, e := readSharedThread(conn, id, false)
			if e == nil {
				threads[i] = thread
			}
		})
	}
	wg.Wait()
	for _, thread := range threads {
		if thread.ID == "" {
			return visibleSharedThreads(threads), errors.New("codex: loaded thread metadata incomplete")
		}
	}
	if activity {
		rows := make([]core.ExternalSession, 0, len(threads))
		for i, thread := range threads {
			if thread.ID != ids[i] || (thread.Status.Type != "active" && thread.Status.Type != "idle") {
				return nil, errors.New("codex: uncertain thread status")
			}
			rows = append(rows, thread.externalSession())
		}
		return rows, nil
	}
	return visibleSharedThreads(threads), nil
}

func (c *sharedIndex) snapshotLocked() core.ExternalSessionPage {
	return core.ExternalSessionPage{
		Sessions: mergeIndex(c.history, c.loaded, c.liveFailed),
		Projects: c.projects, Refreshing: c.scanning, Partial: c.liveFailed || c.scanFailed,
	}
}

func mergeIndex(history, loaded []core.ExternalSession, failed bool) []core.ExternalSession {
	out := make([]core.ExternalSession, 0, len(history)+len(loaded))
	seen := make(map[string]bool, len(history)+len(loaded))
	for _, row := range loaded {
		if seen[row.ID] {
			continue
		}
		seen[row.ID] = true
		out = append(out, row)
	}
	for _, row := range history {
		if seen[row.ID] {
			continue
		}
		seen[row.ID] = true
		// A completed scan may be older than the live status. A thread that
		// disappeared from a complete loaded list is no longer running.
		row.Busy = false
		row.StatusUnknown = failed
		out = append(out, row)
	}
	return out
}

func (a *Agent) ListExternalIndex(ctx context.Context) (core.ExternalSessionPage, error) {
	if !a.appServerDynamic {
		return core.ExternalSessionPage{}, errors.New("codex: external sessions disabled")
	}
	c := &a.index
	c.mu.Lock()
	if !c.scanning && time.Now().After(c.retry) {
		scan, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		c.scanning = true
		c.cancel = cancel
		go a.scanHistory(scan)
	}
	if time.Now().After(c.liveUntil) {
		if done := c.liveDone; done != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return core.ExternalSessionPage{}, ctx.Err()
			case <-done:
			}
			c.mu.Lock()
		} else {
			c.liveDone = make(chan struct{})
			c.mu.Unlock()
			live, err := a.readLoaded(ctx)
			c.mu.Lock()
			if ctx.Err() == nil {
				c.liveUntil = time.Now().Add(2 * time.Second)
				c.liveFailed = err != nil
				if err != nil {
					for _, row := range c.loaded {
						row.Busy = false
						row.StatusUnknown = true
						live = append(live, row)
					}
					live = mergeIndex(nil, live, true)
				}
				c.loaded = live
			}
			close(c.liveDone)
			c.liveDone = nil
		}
	}
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		return core.ExternalSessionPage{}, ctx.Err()
	}
	return c.snapshotLocked(), nil
}
