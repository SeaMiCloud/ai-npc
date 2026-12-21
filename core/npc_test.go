package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const npcFixtureKey = "test-only-key_123"

type npcFixtureStart struct {
	server, key, transport string
	port                   int
}

func newNPCFixture(t *testing.T, configPath string, starts chan npcFixtureStart) *NPCManager {
	t.Helper()
	m := NewNPCManager(configPath, 59900, func(ctx context.Context, server, key, transport string, port int, report func(string, string)) {
		starts <- npcFixtureStart{server, key, transport, port}
		report("connected", "")
		<-ctx.Done()
	})
	t.Cleanup(m.Close)
	return m
}

func waitNPCFixture(t *testing.T, starts chan npcFixtureStart, want npcFixtureStart) {
	t.Helper()
	select {
	case got := <-starts:
		if got != want {
			t.Fatal("the embedded client was started with unexpected settings")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the embedded client did not start")
	}
}

func TestNPCAddressValidation(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8024", "example.com:1", "LOCALHOST:65535", "[::1]:8024", "[2001:db8::1]:443", "server-1.example.:42"} {
		if !validNPCAddress(addr) {
			t.Errorf("rejected valid address %q", addr)
		}
	}
	for _, addr := range []string{"", "server", ":123", "server:0", "server:65536", "server:+443", "https://server:443", "server:80,other:80", "bad host:80", "host:80\n", "-flag:80", "host:80/path", "[example.com]:80", "::1:80", "host..name:80", "host:80|server:80"} {
		if validNPCAddress(addr) {
			t.Errorf("accepted invalid address %q", addr)
		}
	}
}

func TestNPCManagementLifecycle(t *testing.T) {
	t.Setenv("AI_CONNECT_NPC_LOCAL_ONLY", "0")
	t.Setenv("AI_CONNECT_NPC_LEGACY", "0")
	configPath := filepath.Join(t.TempDir(), "config.toml")
	starts := make(chan npcFixtureStart, 8)
	m := newNPCFixture(t, configPath, starts)
	server := NewManagementServer(0, "fixture-token", []string{"http://fixture.test"})
	server.SetNPCManager(m)
	handler := server.buildHandler(http.NewServeMux())
	request := func(method, path, body, token string, wantCode int) NPCStatus {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		if recorder.Code != wantCode {
			t.Fatalf("%s %s: status %d; expected %d", method, path, recorder.Code, wantCode)
		}
		if strings.Contains(recorder.Body.String(), npcFixtureKey) || strings.Contains(recorder.Body.String(), `"vkey":`) {
			t.Fatal("credential leaked in response")
		}
		var response struct {
			OK   bool      `json:"ok"`
			Data NPCStatus `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.OK != (wantCode == http.StatusOK) {
			t.Fatal("unexpected response envelope")
		}
		return response.Data
	}
	const endpoint = "/api/v1/npc"
	const token = "fixture-token"
	request("GET", endpoint, "", "", 401)
	request("PUT", endpoint, `{}`, token, 400)
	request("POST", endpoint+"/start", "", token, 400)
	request("GET", endpoint+"/stop", "", token, 405)
	if _, err := os.Stat(filepath.Join(filepath.Dir(configPath), NPCSettingsFilename)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read/invalid updates created an ownership marker")
	}
	status := request("GET", endpoint, "", token, 200)
	if status.Enabled || status.Running || status.Configured || status.VKeySet || status.Transport != "tcp" || !status.ExecutableAvailable {
		t.Fatal("unexpected initial status")
	}
	status = request("PUT", endpoint, `{"enabled":false,"server_addr":"example.test:8024","transport":"tcp","vkey":"`+npcFixtureKey+`"}`, token, 200)
	if !status.Configured || !status.VKeySet || status.Enabled || status.Running || len(starts) != 0 {
		t.Fatal("save-disabled did not persist configuration without starting")
	}
	status = request("POST", endpoint+"/start", "", token, 200)
	if !status.Running || !status.Enabled || status.LastError != "" {
		t.Fatalf("start failed: %+v", status)
	}
	waitNPCFixture(t, starts, npcFixtureStart{"example.test:8024", npcFixtureKey, "tcp", 59900})
	first := m.worker
	request("POST", endpoint+"/start", "", token, 200)
	request("PUT", endpoint, `{"enabled":true,"server_addr":"example.test:8024","transport":"tcp"}`, token, 200)
	if len(starts) != 0 || m.worker != first {
		t.Fatal("idempotent start/save started another client")
	}
	request("PUT", endpoint, `{"enabled":true,"server_addr":"new.example.test:8024","transport":"kcp","vkey":"`+npcFixtureKey+`,bad"}`, token, 400)
	if m.worker != first {
		t.Fatal("invalid update affected the active client")
	}
	status = request("PUT", endpoint, `{"enabled":true,"server_addr":"new.example.test:8024","transport":"kcp"}`, token, 200)
	if !status.Running || status.Transport != "kcp" || m.worker == first {
		t.Fatal("changed settings did not restart with preserved key")
	}
	select {
	case <-first.done:
	default:
		t.Fatal("previous client was not stopped")
	}
	waitNPCFixture(t, starts, npcFixtureStart{"new.example.test:8024", npcFixtureKey, "kcp", 59900})
	server.Stop()
	if m.Status().Running || !m.Status().Enabled {
		t.Fatal("shutdown should stop the client and preserve desired state")
	}
	loaded := newNPCFixture(t, configPath, starts)
	loaded.StartSaved()
	if !loaded.Status().Running || loaded.Status().Transport != "kcp" {
		t.Fatal("saved settings not restored on service startup")
	}
	if status, err := loaded.SetEnabled(false); err != nil || status.Enabled || status.Running {
		t.Fatal("stop did not disable persisted desired state")
	}
	if status, err := loaded.Update(NPCSettingsUpdate{ServerAddr: "new.example.test:8024", Transport: "tcp", VKey: new(string)}); err != nil || status.VKeySet || status.Configured {
		t.Fatal("explicit empty key did not clear configuration")
	}
	if saved := NewNPCManager(configPath, 59900, nil).Status(); saved.Enabled || saved.VKeySet || saved.Running {
		t.Fatal("stop/clear were not durable")
	}
}

func TestNPCStatusReportsConnectionState(t *testing.T) {
	t.Setenv("AI_CONNECT_NPC_LOCAL_ONLY", "0")
	t.Setenv("AI_CONNECT_NPC_LEGACY", "0")
	states := make(chan npcConnectionState)
	reported := make(chan struct{})
	m := NewNPCManager(filepath.Join(t.TempDir(), "config.toml"), 59900, func(ctx context.Context, _, _, _ string, _ int, report func(string, string)) {
		for {
			select {
			case next := <-states:
				report(next.state, next.lastError)
				reported <- struct{}{}
			case <-ctx.Done():
				return
			}
		}
	})
	t.Cleanup(m.Close)
	key := npcFixtureKey
	status, err := m.Update(NPCSettingsUpdate{Enabled: true, ServerAddr: "example.test:8024", Transport: "tcp", VKey: &key})
	if err != nil || !status.Running || status.State != "connecting" {
		t.Fatalf("unexpected initial tunnel state: %+v, %v", status, err)
	}
	for _, next := range []npcConnectionState{
		{state: "reconnecting", lastError: "NPS rejected the client key"},
		{state: "connected"},
	} {
		states <- next
		<-reported
		if status := m.Status(); !status.Running || status.State != next.state || status.LastError != next.lastError {
			t.Fatalf("unexpected tunnel state: %+v", status)
		}
	}
}

func TestNPCManagementRequiresToken(t *testing.T) {
	server := NewManagementServer(0, "", []string{"http://fixture.test"})
	server.SetNPCManager(NewNPCManager(filepath.Join(t.TempDir(), "config.toml"), 59900, nil))
	handler := server.buildHandler(http.NewServeMux())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/v1/npc", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatal("NPC management was accessible without a configured token")
	}
	request := httptest.NewRequest("OPTIONS", "/api/v1/npc", nil)
	request.Header.Set("Origin", "http://fixture.test")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || !strings.Contains(response.Header().Get("Access-Control-Allow-Methods"), "PUT") {
		t.Fatal("NPC update CORS preflight failed")
	}
}

func TestNPCLauncherOwnership(t *testing.T) {
	for _, tc := range []struct {
		name, localOnly, legacy string
		wantCode                int
		wantError               error
	}{
		{"local only", "1", "0", http.StatusForbidden, errNPCLocalOnly},
		{"legacy owner", "0", "1", http.StatusConflict, errNPCLegacyOwner},
		{"both flags", "1", "1", http.StatusForbidden, errNPCLocalOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AI_CONNECT_NPC_LOCAL_ONLY", tc.localOnly)
			t.Setenv("AI_CONNECT_NPC_LEGACY", tc.legacy)
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config.toml")
			managedPath := filepath.Join(dir, NPCSettingsFilename)
			legacyPath := filepath.Join(dir, "npc.conf")
			legacyConfig := []byte("[common]\nserver_addr=example.test:8024\nvkey=" + npcFixtureKey + "\nconn_type=tcp\n")
			if err := os.WriteFile(legacyPath, legacyConfig, 0600); err != nil {
				t.Fatal(err)
			}
			starts := make(chan npcFixtureStart, 8)
			m := newNPCFixture(t, configPath, starts)
			server := NewManagementServer(0, "fixture-token", nil)
			server.SetNPCManager(m)
			handler := server.buildHandler(http.NewServeMux())
			request := func(method, path, body string, wantCode int) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequest(method, path, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer fixture-token")
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, req)
				if response.Code != wantCode || strings.Contains(response.Body.String(), npcFixtureKey) {
					t.Fatalf("%s %s returned status %d; expected %d with redaction", method, path, response.Code, wantCode)
				}
				if wantCode != http.StatusOK && !strings.Contains(response.Body.String(), tc.wantError.Error()) {
					t.Fatal("missing launcher policy error")
				}
				return response
			}
			const endpoint = "/api/v1/npc"
			request("GET", endpoint, "", 200)
			request("POST", endpoint+"/start", "", tc.wantCode)
			request("PUT", endpoint, `{"enabled":true,"server_addr":"example.test:8024","transport":"tcp","vkey":"`+npcFixtureKey+`"}`, tc.wantCode)
			if _, err := os.Stat(managedPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("rejected enable created a managed ownership marker")
			}
			// Disabled saves can stage settings for the next launcher invocation.
			request("PUT", endpoint, `{"enabled":false,"server_addr":"example.test:8024","transport":"tcp","vkey":"`+npcFixtureKey+`"}`, 200)
			if status := m.Status(); status.Enabled || status.Running || !status.Configured || status.LastError != tc.wantError.Error() {
				t.Fatal("disabled save did not report launcher policy")
			}
			// An existing enabled file must not bypass launcher restrictions.
			saved, err := json.Marshal(npcSettings{Enabled: true, ServerAddr: "example.test:8024", Transport: "tcp", VKey: npcFixtureKey})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(managedPath, saved, 0600); err != nil {
				t.Fatal(err)
			}
			loaded := newNPCFixture(t, configPath, starts)
			loaded.StartSaved()
			if status := loaded.Status(); !status.Enabled || status.Running || status.LastError != tc.wantError.Error() {
				t.Fatal("saved desired state bypassed launcher policy")
			}
			server.SetNPCManager(loaded)
			request("GET", endpoint, "", 200)
			request("POST", endpoint+"/start", "", tc.wantCode)
			if data, err := os.ReadFile(managedPath); err != nil || string(data) != string(saved) {
				t.Fatal("blocked enable changed saved desired state")
			}
			if data, err := os.ReadFile(legacyPath); err != nil || string(data) != string(legacyConfig) {
				t.Fatal("legacy configuration was changed")
			}
			if len(starts) != 0 {
				t.Fatal("blocked mode attempted to start the client")
			}
		})
	}
}
