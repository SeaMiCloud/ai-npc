package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNPCConsoleModesAndSessionRevocation(t *testing.T) {
	m := newNPCFixture(t, filepath.Join(t.TempDir(), "config.toml"), make(chan npcFixtureStart, 2))
	m.SetTrafficSource(func() (uint64, uint64) { return 100, 200 })
	s := NewManagementServer(0, "admin-key", nil)
	s.SetNPCManager(m)
	handler := s.buildHandler(http.NewServeMux())
	request := func(method, path, body, key string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	mode := func(name string) {
		var response struct{ Data map[string]string }
		body := request("GET", "auth/mode", "", "", 200)
		if err := json.Unmarshal([]byte(body), &response); err != nil || response.Data["mode"] != name {
			t.Fatal("expected mode", name, err)
		}
		if name == "bridge" {
			if len(response.Data) != 1 {
				t.Fatal("bridge login exposed registration details")
			}
		} else if len(response.Data) != 2 || response.Data["account_host"] != m.Status().AccountHost || response.Data["account_host"] == "" {
			t.Fatal("expected only the mode and configured registration host")
		}
	}
	mode("setup")
	if !m.Status().Account {
		t.Fatal("new profile should default to registration")
	}
	request("PUT", "npc", `{"account":true,"enabled":false,"account_host":"another.example.test"}`, "admin-key", 200)
	mode("setup")
	request("PUT", "npc", `{"account":true,"enabled":false,"vkey":"not-allowed"}`, "admin-key", 400)
	account := true
	if _, err := m.Update(NPCSettingsUpdate{Account: &account, device: "owner.secret"}); err != nil {
		t.Fatal(err)
	}
	mode("account")
	request("GET", "npc", "", "admin-key", 401)
	request("GET", "npc?token=admin-key", "", "", 401)
	request("POST", "auth/login", `{"account":"a@b.test","code":"bad"}`, "", 400)
	first := m.issueConsoleSession(m.settings)
	if first == "" {
		t.Fatal("missing session")
	}
	status := request("GET", "npc", "", first, 200)
	if !strings.Contains(status, `"received_bytes":100`) || !strings.Contains(status, `"sent_bytes":200`) || strings.Contains(status, "owner.secret") {
		t.Fatal(status)
	}
	request("POST", "auth/logout", "", first, 200)
	request("GET", "npc", "", first, 401)
	second := m.issueConsoleSession(m.settings)
	m.consoleSessions[second] = time.Now().Add(-time.Minute)
	request("GET", "npc", "", second, 401)
	third := m.issueConsoleSession(m.settings)
	request("PUT", "npc", `{"account":false,"enabled":false,"transport":"tcp","server_addr":"test.local:8024","vkey":"test-vkey"}`, third, 200)
	mode("bridge")
	request("GET", "npc", "", "test-vkey", 401)
	request("GET", "npc", "", "admin-key", 200)
	request("GET", "npc", "", third, 401)
	request("PUT", "npc", `{"account":true,"enabled":false}`, "admin-key", 200)
	mode("account")
	request("GET", "npc", "", third, 401)
}

func TestNPCConsoleVerifiesBoundDevice(t *testing.T) {
	const device = "owner.device-key"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in consoleCredentials
		if r.Header.Get("Authorization") != "Bearer "+device || json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/device-code" && in.Code == "" {
			json.NewEncoder(w).Encode(true)
			return
		}
		if r.URL.Path != "/device-login" || in.Code != "123456" {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"id": in.Account})
	}))
	defer server.Close()
	cfg := npcSettings{Account: true, Device: device, AccountHost: strings.TrimPrefix(server.URL, "https://")}
	for _, tc := range []struct {
		who, code string
		valid     bool
	}{{"owner", "", true}, {"owner", "123456", true}, {"other", "123456", false}, {"owner", "000000", false}} {
		err := verifyConsole(context.Background(), server.Client(), cfg, consoleCredentials{Account: tc.who, Code: tc.code})
		if (err == nil) != tc.valid {
			t.Fatalf("%s: %v", tc.who, err)
		}
	}
}
