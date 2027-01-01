package core

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func localFixture(t *testing.T) (*ManagementServer, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	m := NewManagementServer(59900, "local-test-token", nil)
	npc := newNPCFixture(t, filepath.Join(dir, "config.toml"), make(chan npcFixtureStart, 8))
	m.SetNPCManager(npc)
	return m, m.buildHandler(http.NewServeMux())
}

func TestLocalConsoleNativeHandoff(t *testing.T) {
	m, h := localFixture(t)
	server := httptest.NewUnstartedServer(h)
	m.port = server.Listener.Addr().(*net.TCPAddr).Port
	server.Start()
	defer server.Close()
	if _, err := LocalConsoleURL(context.Background(), m.port, "wrong-token"); err == nil {
		t.Fatal("unrelated config accepted")
	}
	if _, err := LocalConsoleURL(context.Background(), m.port, ""); err == nil {
		t.Fatal("blank secret accepted")
	}
	link, err := LocalConsoleURL(context.Background(), m.port, m.token)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil || u.RawQuery != "" || u.Path != "/chat" || strings.Contains(link, m.token) || !strings.HasPrefix(u.Fragment, "npc-local=") {
		t.Fatal("unsafe launch URL")
	}
	ticket := strings.TrimPrefix(u.Fragment, "npc-local=")
	if !launchID.MatchString(ticket) {
		t.Fatal("missing ticket")
	}
	exchange := func(want int) string {
		req := httptest.NewRequest("POST", server.URL+"/api/v1/auth/local/exchange", strings.NewReader(`{"ticket":"`+ticket+`"}`))
		req.RemoteAddr = "127.0.0.1:50321"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", server.URL)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), m.token) {
			t.Fatalf("unexpected exchange status %d", rec.Code)
		}
		var result struct{ Data struct{ Session string } }
		json.Unmarshal(rec.Body.Bytes(), &result)
		return result.Data.Session
	}
	session := exchange(200)
	if !strings.HasPrefix(session, localConsolePrefix) {
		t.Fatal("wrong type of session")
	}
	exchange(403)
	ticket = m.local.issue(true)
	m.local.tickets[ticket] = time.Now().Add(-time.Second)
	exchange(403)
	m.local.sessions[session] = time.Now().Add(-time.Second)
	if m.local.valid(session) {
		t.Fatal("expired session accepted")
	}
}

func TestLocalConsoleIsolation(t *testing.T) {
	m, h := localFixture(t)
	origin := localOrigin(m.port)
	id := rand.Text()
	file, err := createLaunchProof(id, m.token)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file)
	ticket := m.local.issue(true)
	session := m.local.issue(false)
	for _, route := range []string{"prepare", "exchange", "status"} {
		for _, variant := range []string{"remote", "host", "origin", "forwarded", "proxy", "browser"} {
			r := httptest.NewRequest("POST", origin+"/api/v1/auth/local/"+route, strings.NewReader(`{"ticket":"`+ticket+`"}`))
			want := 403
			switch route {
			case "prepare":
				r = httptest.NewRequest("POST", origin+"/api/v1/auth/local/prepare", strings.NewReader(`{"id":"`+id+`"}`))
			case "status":
				r = httptest.NewRequest("GET", origin+"/api/v1/status", nil)
				want = 401
				r.Header.Set("Authorization", "Bearer "+session)
			default:
				r.Header.Set("Origin", origin)
			}
			r.RemoteAddr = "127.0.0.1:12345"
			r.Header.Set("Content-Type", "application/json")
			switch variant {
			case "remote":
				r.RemoteAddr = "192.168.1.10:4444"
			case "host":
				r.Host = "remote.example.test"
			case "origin":
				r.Header.Set("Origin", "https://remote.example.test")
			case "forwarded":
				r.Header.Set("X-Forwarded-Proto", "https")
			case "proxy":
				r.Header.Set("Forwarded", "for=127.0.0.1")
			case "browser":
				switch route {
				case "status":
					r.Header.Del("Authorization")
				case "prepare":
					r.Header.Set("Origin", origin)
				default:
					r.Header.Del("Origin")
				}
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != want {
				t.Fatalf("%s %s got %d", route, variant, w.Code)
			}
		}
	}
	if !consumeLaunchProof(id, m.token) || consumeLaunchProof(id, m.token) {
		t.Fatal("proof not single-use")
	}
	if !m.local.consume(ticket) {
		t.Fatal("an invalid origin consumed the ticket")
	}
	if consumeLaunchProof("../invalid", m.token) {
		t.Fatal("bad id accepted")
	}
	if !m.local.valid(session) {
		t.Fatal("unrelated request revoked existing session")
	}
	m.Stop()
	if m.local.valid(session) {
		t.Fatal("stopped session remains valid")
	}
}

func TestLocalConsoleSurvivesTunnelChanges(t *testing.T) {
	m, h := localFixture(t)
	local := m.local.issue(false)
	request := func(method, path, body, key string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, localOrigin(m.port)+"/api/v1/"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
		if want == 401 && w.Header().Get("X-AI-NPC-Auth") != "invalid" {
			t.Fatal("missing authentication failure marker")
		}
	}
	request("GET", "status", "", "", 401)
	request("GET", "status", "", local, 200)
	yes := true
	if _, err := m.npc.Update(NPCSettingsUpdate{Account: &yes, device: "offline-device"}); err != nil {
		t.Fatal(err)
	}
	old := m.npc.issueConsoleSession(m.npc.settings)
	request("GET", "status", "", m.token, 401)
	request("GET", "status", "", local, 200)
	request("PUT", "npc", `{"account":false,"enabled":false,"server_addr":"bridge.test:8024","transport":"tcp","vkey":"demo"}`, local, 200)
	request("GET", "npc", "", old, 401)
	request("GET", "npc", "", local, 200)
	request("PUT", "npc", `{"account":true,"enabled":false}`, local, 200)
	request("GET", "npc", "", local, 200)
	request("GET", "npc?token="+local, "", "", 401)
	request("POST", "auth/logout", "{}", local, 200)
	request("GET", "status", "", local, 401)
}
