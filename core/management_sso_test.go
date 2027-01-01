package core

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestConsoleSSOTicketAndIsolation(t *testing.T) {
	m, h := localFixture(t)
	id := strings.Repeat("a", 48)
	dev := id + "." + strings.Repeat("b", 48)
	ticket := strings.Repeat("c", 48)
	binding := strings.Repeat("d", 48)
	enabled := true
	if _, err := m.npc.Update(NPCSettingsUpdate{Account: &enabled, AccountHost: "portal.test", device: dev}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	m.npc.bindTransport = bindingRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://portal.test/sso/redeem" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+dev || r.Header.Get("Cookie") != "" {
			t.Fatal("unsafe redemption request")
		}
		var body struct{ Ticket, Target, Binding string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Ticket != ticket || body.Target != "custom.test" || body.Binding != binding {
			t.Fatal("bad ticket context")
		}
		reply := `{"id":"` + id + `","ttl":360}`
		if calls == 1 {
			reply = `{"id":"another","ttl":360}`
		}
		if calls == 2 {
			reply = `{"id":"` + id + `","ttl":0}`
		}
		if calls > 3 {
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	check := func(path, host, key, origin, auth string, want int) {
		t.Helper()
		method := "GET"
		if path == "auth/sso" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "https://"+host+"/api/v1/"+path, strings.NewReader("{}"))
		r.Header.Set("Authorization", auth)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("Origin", origin)
		if path == "auth/sso" {
			r.Header.Set("X-AIC-Ticket", ticket)
		}
		if key != "" {
			r.Header.Set("X-AIC-Context", key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), dev) || strings.Contains(w.Body.String(), binding) || strings.Contains(w.Body.String(), ticket) {
			t.Fatalf("%s: unexpected %d, expected %d or secret leaked", path, w.Code, want)
		}
	}
	check("status", "custom.test", binding, "", gatewayAuthorization, 401)
	check("auth/sso", "custom.test", "", "https://custom.test", "", 403)
	check("auth/sso", "custom.test", binding, "https://wrong.test", "", 403)
	if calls != 0 {
		t.Fatal("untrusted requests triggered redemption")
	}
	for _, want := range []int{403, 403, 200, 403} {
		check("auth/sso", "custom.test", binding, "https://custom.test", "", want)
	}
	check("status", "custom.test", binding, "", gatewayAuthorization, 200)
	check("status", "custom.test", "", "", gatewayAuthorization, 401)
	check("status", "other.test", binding, "", gatewayAuthorization, 401)
	check("status", "custom.test", ticket, "", gatewayAuthorization, 401)
	check("status", "custom.test", binding, "https://wrong.test", gatewayAuthorization, 401)
	check("status", "custom.test", binding, "", "Bearer "+m.token, 401)
	m.npc.gatewaySessions["custom.test/"+binding] = time.Now().Add(-time.Second)
	check("status", "custom.test", binding, "", gatewayAuthorization, 401)
	if !m.npc.rememberGatewaySession(m.npc.settings, "custom.test/"+binding, time.Hour) {
		t.Fatal("re-issue")
	}
	if _, err := m.npc.Update(NPCSettingsUpdate{Account: &enabled, device: id + "." + ticket}); err != nil {
		t.Fatal(err)
	}
	check("status", "custom.test", binding, "", gatewayAuthorization, 401)
}
