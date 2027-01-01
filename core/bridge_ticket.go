package core

import (
	"crypto/rand"
	"net/http"
	"time"
)

// Browser clients cannot set Authorization on a WebSocket upgrade. Issue
// a single-use ticket via the authenticated management API instead.
func (m *ManagementServer) issueBridgeTicket(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || m.bridgeServer == nil || m.token == "" || r.Header.Get("Authorization") == "" {
		mgmtError(w, 403, "bridge ticket unavailable")
		return
	}
	bs := m.bridgeServer
	bs.ticketMu.Lock()
	defer bs.ticketMu.Unlock()
	if bs.tickets == nil {
		bs.tickets = make(map[string]time.Time)
	}
	now := time.Now()
	for k, t := range bs.tickets {
		if !t.After(now) {
			delete(bs.tickets, k)
		}
	}
	if len(bs.tickets) >= 256 {
		mgmtError(w, 429, "too many pending tickets")
		return
	}
	ticket := rand.Text()
	key := r.Host + "/" + ticket
	if m.appBridgeOrigin(r) && (len(bs.corsOrigins) == 0 || bs.checkOrigin(r)) {
		key = "portal:" + r.Header.Get("Origin") + "|" + key
	}
	bs.tickets[key] = now.Add(30 * time.Second)
	w.Header().Set("Cache-Control", "no-store")
	mgmtJSON(w, 200, map[string]string{"ticket": ticket})
}

func (bs *BridgeServer) authorizeSocket(r *http.Request) bool {
	if !r.URL.Query().Has("ticket") {
		return bs.authenticate(r)
	}
	ticket := r.URL.Query().Get("ticket")
	if ticket == "" {
		return false
	}
	k := r.Host + "/" + ticket
	bs.ticketMu.Lock()
	defer bs.ticketMu.Unlock()
	// Cross-origin tickets require the exact issuing WebView origin as
	// well as the target host. Unmatched requests cannot consume them.
	scoped := "portal:" + r.Header.Get("Origin") + "|" + k
	if until, ok := bs.tickets[scoped]; ok {
		delete(bs.tickets, scoped)
		return time.Now().Before(until)
	}
	if !bs.checkOrigin(r) {
		return false
	}
	until := bs.tickets[k]
	delete(bs.tickets, k)
	return time.Now().Before(until)
}
