package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestMobileBridgeOriginAndTicket(t *testing.T) {
	const app = "https://aic.seami.cloud"
	const other = "https://unrelated.example"
	const service = "https://npc.example:59900"
	m := NewManagementServer(59900, "management-test", nil)
	npc := newNPCFixture(t, filepath.Join(t.TempDir(), "config.toml"), make(chan npcFixtureStart, 2))
	m.SetNPCManager(npc)
	bs := NewBridgeServer(9810, "bridge-test", "/bridge/ws", nil)
	m.SetBridgeServer(bs)
	h := m.buildHandler(http.NewServeMux())
	request := func(method, path, origin, secret string, want int, cors bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, service+"/api/v1/"+path, nil)
		req.Header.Set("Origin", origin)
		if method == "OPTIONS" {
			req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		}
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want || (w.Header().Get("Access-Control-Allow-Origin") == origin) != cors || w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatalf("%s: got %d, allowed %q", path, w.Code, w.Header().Get("Access-Control-Allow-Origin"))
		}
		return w
	}
	request("OPTIONS", "status", app, "", 204, false)
	bridge := false
	if _, err := npc.Update(NPCSettingsUpdate{Account: &bridge, ServerAddr: "nps.test:8024", Transport: "tcp"}); err != nil {
		t.Fatal(err)
	}
	request("OPTIONS", "status", app, "", 204, true)
	request("OPTIONS", "status", other, "", 204, false)
	request("GET", "status", app, "", 401, false)
	request("GET", "status", app, "invalid", 401, true)
	request("GET", "status", app, "management-test", 200, true)
	request("GET", "status", other, "management-test", 200, false)
	request("GET", "status?token=management-test", app, "", 200, false)
	r := request("POST", "bridge/ticket", app, "management-test", 200, true)
	var response struct{ Data struct{ Ticket string } }
	if err := json.Unmarshal(r.Body.Bytes(), &response); err != nil || response.Data.Ticket == "" {
		t.Fatal("missing bridge ticket")
	}
	socket := httptest.NewRequest("GET", service+"/bridge/ws?ticket="+response.Data.Ticket, nil)
	socket.Header.Set("Origin", other)
	if bs.authorizeSocket(socket) {
		t.Fatal("unrelated origin could use the ticket")
	}
	socket.Header.Set("Origin", app)
	original := socket.Host
	socket.Host = "other.test"
	if bs.authorizeSocket(socket) {
		t.Fatal("unrelated server could use the ticket")
	}
	socket.Host = original
	if !bs.authorizeSocket(socket) || bs.authorizeSocket(socket) {
		t.Fatal("bad ticket scope or replay")
	}
	m.corsOrigins = []string{"https://private.example"}
	request("OPTIONS", "status", app, "", 204, false)
	request("OPTIONS", "status", "https://private.example", "", 204, true)
}
