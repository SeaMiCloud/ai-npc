package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// The browser uses a public marker, not a transferable console token. The
// actual per-route secret is supplied by the authenticated gateway tunnel.
const gatewayAuthorization = "Bearer npc-session-sso"

var gatewayNonce = regexp.MustCompile(`^[a-f0-9]{48}$`)

func gatewayContext(r *http.Request) string {
	binding := r.Header.Get("X-AIC-Context")
	if !gatewayNonce.MatchString(binding) || r.Header.Get("X-Forwarded-Proto") != "https" || r.Host == "" {
		return ""
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+r.Host {
		return ""
	}
	return r.Host + "/" + binding
}

func (m *NPCManager) validGatewaySession(r *http.Request) bool {
	key := gatewayContext(r)
	if key == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.closed && m.settings.Account && m.settings.Device != "" && time.Now().Before(m.gatewaySessions[key])
}

func (m *NPCManager) rememberGatewaySession(s npcSettings, key string, ttl time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.settings.Account || s.Device == "" || m.settings.Device != s.Device || m.settings.accountHost() != s.accountHost() {
		return false
	}
	if m.gatewaySessions == nil {
		m.gatewaySessions = map[string]time.Time{}
	}
	now := time.Now()
	for k, expires := range m.gatewaySessions {
		if !now.Before(expires) {
			delete(m.gatewaySessions, k)
		}
	}
	if _, ok := m.gatewaySessions[key]; !ok && len(m.gatewaySessions) >= 256 {
		return false
	}
	m.gatewaySessions[key] = now.Add(ttl)
	return true
}

func (m *ManagementServer) gatewayLogin(w http.ResponseWriter, r *http.Request) {
	if !m.npcAvailable(w) {
		return
	}
	key := gatewayContext(r)
	ticket := r.Header.Get("X-AIC-Ticket")
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" || key == "" || !gatewayNonce.MatchString(ticket) || r.Header.Get("Origin") != "https://"+r.Host {
		mgmtError(w, 403, "gateway ticket required")
		return
	}
	npc := m.npc
	npc.mu.Lock()
	s := npc.settings
	npc.mu.Unlock()
	if !s.Account || s.Device == "" {
		mgmtError(w, 403, "account unavailable")
		return
	}
	select {
	case npc.consoleSlots <- struct{}{}:
		defer func() { <-npc.consoleSlots }()
	default:
		mgmtError(w, 429, "busy")
		return
	}
	ttl, err := npc.redeemGatewayTicket(r.Context(), s, ticket, r.Host, r.Header.Get("X-AIC-Context"))
	if err != nil || !npc.rememberGatewaySession(s, key, ttl) {
		mgmtError(w, 403, "gateway authorization failed")
		return
	}
	mgmtJSON(w, 200, map[string]bool{"sso": true})
}

// Redeem over a second authenticated HTTPS connection. The request host
// from the tunnel is an audience check, never the credential destination.
func (m *NPCManager) redeemGatewayTicket(ctx context.Context, s npcSettings, ticket, host, binding string) (time.Duration, error) {
	invalid := errors.New("invalid SSO ticket")
	id, _, ok := strings.Cut(s.Device, ".")
	if !ok || !bindingDevice.MatchString(s.Device) || !validNPCAddress(s.accountHost()+":443") {
		return 0, invalid
	}
	body, _ := json.Marshal(map[string]string{"ticket": ticket, "target": host, "binding": binding})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+s.accountHost()+"/sso/redeem", bytes.NewReader(body))
	if err != nil {
		return 0, invalid
	}
	req.Header.Set("Authorization", "Bearer "+s.Device)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 8 * time.Second, Transport: m.bindTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return 0, invalid
	}
	defer func() { _ = res.Body.Close() }()
	var reply struct {
		ID  string
		TTL int64
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&reply) != nil || reply.ID != id || reply.TTL <= 0 || reply.TTL > 43200 {
		return 0, invalid
	}
	return time.Duration(reply.TTL) * time.Second, nil
}
