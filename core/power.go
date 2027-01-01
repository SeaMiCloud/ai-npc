package core

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// LiveActivityProvider must return a fresh, complete snapshot, including idle
// threads. A missing previously busy thread is not evidence of completion.
type LiveActivityProvider interface {
	LiveActivity(context.Context) (map[string]bool, error)
}
type powerStatus struct {
	Phase     string   `json:"phase"`
	Action    string   `json:"action"`
	Delay     int      `json:"delay"`
	Remaining int      `json:"remaining"`
	Actions   []string `json:"actions"`
}
type powerSchedule struct {
	sync.Mutex
	powerStatus
	cancel         context.CancelFunc
	closed         bool
	deadline, last time.Time
}

func (p *powerSchedule) stop(closing bool) {
	p.Lock()
	defer p.Unlock()
	if closing {
		p.closed = true
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	if p.Phase != "executing" {
		p.powerStatus = powerStatus{Phase: "off"}
	}
}
func (p *powerSchedule) arm(action string, delay int) (context.Context, bool) {
	p.Lock()
	defer p.Unlock()
	if p.closed || p.cancel != nil || p.Phase == "executing" {
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.powerStatus = powerStatus{Action: action, Delay: delay, Phase: "waiting"}
	p.deadline = time.Time{}
	p.last = time.Time{}
	return ctx, true
}

// A data gap disarms the countdown. Require new evidence of work before
// accepting an idle result again, including after sleep or lost connectivity.
func (p *powerSchedule) sample(ctx context.Context, now time.Time, busy, known bool) bool {
	p.Lock()
	defer p.Unlock()
	if ctx.Err() != nil || p.closed || p.cancel == nil {
		return false
	}
	gap := !p.last.IsZero() && (now.Before(p.last) || now.Sub(p.last) > 20*time.Second)
	p.last = now
	p.Remaining = 0
	switch {
	case !known || gap:
		p.Phase = "uncertain"
	case busy:
		p.Phase = "running"
	case p.Phase == "running":
		p.Phase = "countdown"
		p.deadline = now.Add(time.Duration(p.Delay) * time.Second)
		p.Remaining = p.Delay
	case p.Phase == "countdown":
		if !now.Before(p.deadline) {
			p.Phase = "executing"
			p.cancel()
			p.cancel = nil
			return true
		}
		p.Remaining = int(p.deadline.Sub(now).Seconds()) + 1
	}
	return false
}
func (m *ManagementServer) handlePower(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if m.token == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || r.URL.RawQuery != "" {
		mgmtError(w, 403, "authorization_required")
		return
	}
	p := &m.power
	if r.Method != "GET" && r.Method != "POST" {
		mgmtError(w, 405, "method")
		return
	}
	var req struct {
		Action  string
		Delay   int
		Confirm bool
	}
	if r.Method == "POST" {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		d.DisallowUnknownFields()
		if r.Header.Get("Content-Type") != "application/json" || d.Decode(&req) != nil || d.Decode(new(any)) != io.EOF || !req.Confirm {
			mgmtError(w, 400, "confirmation_required")
			return
		}
		if req.Action == "cancel" {
			p.stop(false)
		}
	}
	caps := powerActions(r.Context())
	if r.Method == "POST" && req.Action != "cancel" {
		if !slices.Contains(caps, req.Action) || req.Delay < 60 || req.Delay > 3600 {
			mgmtError(w, 400, "invalid_action_or_delay")
			return
		}
		ctx, ok := p.arm(req.Action, req.Delay)
		if !ok {
			mgmtError(w, 409, "already_armed")
			return
		}
		go m.watchPower(ctx, req.Action, platformPower)
	}
	p.Lock()
	s := p.powerStatus
	p.Unlock()
	if s.Phase == "" {
		s.Phase = "off"
	}
	s.Actions = caps
	mgmtJSON(w, 200, s)
}
func powerActions(parent context.Context) []string {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	return platformActions(ctx)
}
func (m *ManagementServer) watchPower(ctx context.Context, action string, execute func(string) error) {
	m.mu.RLock()
	engines := maps.Clone(m.engines)
	m.mu.RUnlock()
	previous := map[*Engine]map[string]bool{}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 10*time.Second)
		m.power.Lock()
		due := m.power.Phase == "countdown" && !time.Now().Before(m.power.deadline)
		m.power.Unlock()
		if due && !slices.Contains(powerActions(check), action) {
			cancel()
			m.power.Lock()
			if ctx.Err() == nil {
				m.power.Phase = "failed"
				m.power.cancel()
				m.power.cancel = nil
			}
			m.power.Unlock()
			return
		}
		busy, known := m.powerActivity(check, engines, previous)
		known = known && check.Err() == nil
		cancel()
		if m.power.sample(ctx, time.Now(), busy, known) {
			err := execute(action)
			m.power.Lock()
			m.power.Phase = "off"
			if err != nil {
				m.power.Phase = "failed"
			}
			m.power.Unlock()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (m *ManagementServer) powerActivity(ctx context.Context, engines map[string]*Engine, previous map[*Engine]map[string]bool) (bool, bool) {
	if len(engines) == 0 {
		return false, false
	}
	busy := false
	for _, e := range engines {
		if e == nil || e.sessions == nil {
			return false, false
		}
		provider, ok := e.agent.(ExternalSessionProvider)
		if !ok || !provider.ExternalSessionsEnabled() {
			if _, monitored := previous[e]; monitored {
				return false, false
			}
			continue
		}
		live, ok := e.agent.(LiveActivityProvider)
		if !ok {
			return false, false
		}
		rows, err := live.LiveActivity(ctx)
		if err != nil || rows == nil {
			return false, false
		}
		for id, active := range previous[e] {
			if _, found := rows[id]; active && !found {
				return false, false
			}
		}
		previous[e] = rows
		for _, active := range rows {
			busy = busy || active
		}
	}
	m.mu.RLock()
	same := maps.Equal(m.engines, engines)
	m.mu.RUnlock()
	if !same {
		return false, false
	}
	if m.cronScheduler != nil && m.cronScheduler.inFlight.Load() > 0 {
		busy = true
	}
	for _, e := range engines {
		if e.hasPowerWork() {
			busy = true
		}
	}
	return busy, true
}
func (e *Engine) hasPowerWork() bool {
	for _, s := range e.sessions.AllSessions() {
		if s.Busy() {
			return true
		}
	}
	e.interactiveMu.Lock()
	states := maps.Clone(e.interactiveStates)
	e.interactiveMu.Unlock()
	for _, s := range states {
		s.mu.Lock()
		busy := len(s.pendingMessages) > 0 || s.pending != nil || s.pendingUserInput != nil || s.busySession != nil && s.busySession.Busy()
		s.mu.Unlock()
		if busy {
			return true
		}
	}
	return false
}
