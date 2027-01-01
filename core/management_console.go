package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Until a device has an owner, the existing management secret is the proof
// required to configure it. Never let an arbitrary first visitor claim it.
func (m *ManagementServer) consoleMode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		mgmtError(w, 405, "GET only")
		return
	}
	result := map[string]string{"mode": "bridge"}
	if m.npc != nil && m.token != "" {
		s := m.npc.Status()
		if s.Account {
			// This endpoint is public. Only advertise the registration host.
			result["account_host"] = s.AccountHost
			result["mode"] = "setup"
			if s.Paired {
				result["mode"] = "account"
			}
		}
	}
	mgmtJSON(w, 200, result)
}

func (m *NPCManager) authenticateConsole(header string) (paired, valid bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.settings.Account || m.settings.Device == "" {
		return false, false
	}
	key, ok := strings.CutPrefix(header, "Bearer ")
	return true, ok && time.Now().Before(m.consoleSessions[key])
}

func (m *NPCManager) issueConsoleSession(s npcSettings) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.settings.Account || m.settings.Device == "" || m.settings.Device != s.Device || m.settings.accountHost() != s.accountHost() {
		return ""
	}
	if m.consoleSessions == nil {
		m.consoleSessions = make(map[string]time.Time)
	}
	now := time.Now()
	for key, expires := range m.consoleSessions {
		if !expires.After(now) {
			delete(m.consoleSessions, key)
		}
	}
	if len(m.consoleSessions) >= 64 {
		return ""
	}
	key := "npc-session-" + rand.Text()
	m.consoleSessions[key] = now.Add(12 * time.Hour)
	return key
}

func (m *ManagementServer) consoleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		mgmtError(w, 405, "POST only")
		return
	}
	m.local.revoke(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if m.npc != nil {
		m.npc.mu.Lock()
		if r.Header.Get("Authorization") == gatewayAuthorization {
			delete(m.npc.gatewaySessions, gatewayContext(r))
		}
		delete(m.npc.consoleSessions, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		m.npc.mu.Unlock()
	}
	mgmtJSON(w, 200, true)
}

type consoleCredentials struct {
	Account string `json:"account"`
	Code    string `json:"code,omitempty"`
}

func (m *ManagementServer) consoleLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !m.npcAvailable(w) {
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
		mgmtError(w, 400, "invalid request")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) || (u.Scheme != "https" && u.Scheme != "http") {
			mgmtError(w, 403, "invalid origin")
			return
		}
	}
	var in consoleCredentials
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		mgmtError(w, 400, "invalid request")
		return
	}
	in.Account = strings.TrimSpace(in.Account)
	login := r.URL.Path == "/api/v1/auth/login"
	if in.Account == "" || len(in.Account) > 254 || (login && len(in.Code) != 6) || (!login && in.Code != "") {
		mgmtError(w, 400, "invalid credentials")
		return
	}
	npc := m.npc
	npc.mu.Lock()
	s := npc.settings
	npc.mu.Unlock()
	if !s.Account || s.Device == "" {
		mgmtError(w, 403, "account login unavailable")
		return
	}
	select {
	case npc.consoleSlots <- struct{}{}:
		defer func() { <-npc.consoleSlots }()
	default:
		mgmtError(w, 429, "busy")
		return
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if err := verifyConsole(r.Context(), client, s, in); err != nil {
		mgmtError(w, 403, "account verification failed")
		return
	}
	if !login {
		mgmtJSON(w, 200, true)
		return
	}
	session := npc.issueConsoleSession(s)
	if session == "" {
		mgmtError(w, 403, "session unavailable")
		return
	}
	mgmtJSON(w, 200, map[string]string{"session": session})
}

func verifyConsole(ctx context.Context, client *http.Client, s npcSettings, in consoleCredentials) error {
	path := "/device-code"
	if in.Code != "" {
		path = "/device-login"
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://"+s.accountHost()+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.Device)
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	fail := errors.New("invalid gateway verification")
	if res.StatusCode != 200 {
		return fail
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 1024))
	if in.Code == "" {
		var sent bool
		if dec.Decode(&sent) != nil || !sent {
			return fail
		}
	} else {
		id, _, ok := strings.Cut(s.Device, ".")
		var result struct{ ID string }
		if !ok || id == "" || dec.Decode(&result) != nil || result.ID != id {
			return fail
		}
	}
	return nil
}
