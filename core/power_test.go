package core

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPowerWaitsForWorkAndStableIdle(t *testing.T) {
	var p powerSchedule
	ctx, ok := p.arm("sleep", 60)
	if !ok {
		t.Fatal("arm")
	}
	if _, ok = p.arm("shutdown", 60); ok {
		t.Fatal("duplicate")
	}
	now := time.Now()
	sample := func(active, known bool, want string) {
		t.Helper()
		now = now.Add(10 * time.Second)
		fire := p.sample(ctx, now, active, known)
		if fire != (want == "executing") || p.Phase != want {
			t.Fatalf("phase %s want %s, fire %v", p.Phase, want, fire)
		}
	}
	for range 10 {
		sample(false, true, "waiting")
	}
	sample(true, true, "running")
	sample(false, true, "countdown")
	sample(true, true, "running")
	sample(false, true, "countdown")
	sample(false, false, "uncertain")
	sample(false, true, "uncertain")
	sample(true, true, "running")
	sample(false, true, "countdown")
	now = now.Add(time.Hour)
	sample(false, true, "uncertain")
	sample(true, true, "running")
	for range 6 {
		sample(false, true, "countdown")
	}
	sample(false, true, "executing")
	if p.sample(ctx, now.Add(time.Second), false, true) {
		t.Fatal("second action")
	}
}
func TestPowerCancelAndPermissions(t *testing.T) {
	m := NewManagementServer(0, "test", nil)
	ctx, _ := m.power.arm("sleep", 60)
	post := func(auth, body string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/power", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		w := httptest.NewRecorder()
		m.wrap(m.handlePower)(w, r)
		if w.Code != want {
			t.Fatalf("%d want %d", w.Code, want)
		}
	}
	post("", "{}", 401)
	post("test", `{"action":"shutdown","delay":60}`, 400)
	post("test", `{"action":"other","delay":60,"confirm":true}`, 400)
	post("test", `{"action":"cancel","confirm":true}`, 200)
	if ctx.Err() == nil || m.power.Phase != "off" {
		t.Fatal("not canceled")
	}
	m.Stop()
	if _, ok := m.power.arm("sleep", 60); ok {
		t.Fatal("armed after stop")
	}
}
func TestPowerActivityTracksQueuedAndCron(t *testing.T) {
	s := &Session{}
	state := &interactiveState{busySession: s}
	e := &Engine{sessions: &SessionManager{}, interactiveStates: map[string]*interactiveState{"x": state}}
	m := NewManagementServer(0, "test", nil)
	m.engines["a"] = e
	m.cronScheduler = &CronScheduler{}
	check := func(want bool) {
		t.Helper()
		busy, ok := m.powerActivity(context.Background(), m.engines, nil)
		if !ok || busy != want {
			t.Fatalf("busy=%v ok=%v", busy, ok)
		}
	}
	check(false)
	gen, _ := s.TryLock()
	check(true)
	s.Unlock(gen)
	state.pendingMessages = []queuedMessage{{}}
	check(true)
	state.pendingMessages = nil
	check(false)
	m.cronScheduler.inFlight.Add(1)
	check(true)
	m.cronScheduler.inFlight.Add(-1)
	check(false)
}
