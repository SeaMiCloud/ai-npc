package core

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

type bindingRoundTrip func(*http.Request) (*http.Response, error)

func (fn bindingRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestNPCWebLoginByCode(t *testing.T) {
	for _, mode := range []string{"direct", "legacy", "local"} {
		t.Run(mode, func(t *testing.T) {
			npc := newNPCFixture(t, filepath.Join(t.TempDir(), "config.toml"), make(chan npcFixtureStart, 2))
			defer npc.Close()
			server := NewManagementServer(0, "local-admin", nil)
			server.SetNPCManager(npc)
			server.port = 59900
			h := server.buildHandler(http.NewServeMux())
			credential := "local-admin"
			if mode == "local" {
				credential = server.local.issue(false)
			}
			proof := ""
			key := strings.Repeat("a", 48) + "." + strings.Repeat("b", 48)
			npc.bindTransport = bindingRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Host != "portal.test" || r.URL.Scheme != "https" || r.Header.Get("Authorization") != "" {
					t.Fatal("bad target or local credential sent")
				}
				in := map[string]string{}
				if json.NewDecoder(r.Body).Decode(&in) != nil {
					t.Fatal("invalid upstream body")
				}
				header := make(http.Header)
				reply := func(body string) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: header}, nil
				}
				switch r.URL.Path {
				case "/code":
					proof = in["proof"]
					if len(proof) < 24 || in["account"] != "mail@example.test" || in["action"] != "npc-bind" {
						t.Fatal("invalid code request")
					}
					if mode != "legacy" {
						return reply(`{"binding":true}`)
					}
					return reply("true")
				case "/bind-login":
					if mode == "legacy" || in["proof"] != proof || in["code"] != "123456" {
						t.Fatal("missing challenge")
					}
				case "/login":
					if mode != "legacy" || in["code"] != "123456" {
						t.Fatal("bad gateway login")
					}
					header.Add("Set-Cookie", "__Host-session=opaque; Path=/; Secure; HttpOnly")
					return reply(`{"id":"one","email":"mail@example.test","phone":"+8613800138000"}`)
				case "/confirm-code", "/pair":
					if c, err := r.Cookie("__Host-session"); err != nil || c.Value != "opaque" {
						t.Fatal("missing portal session")
					}
					if r.URL.Path == "/confirm-code" && in["action"] == "/pair" {
						return reply("true")
					}
					if in["proof"] != "654321" {
						t.Fatal("missing confirmation")
					}
					return reply(`{"code":"1234567890abcdef"}`)
				case "/claim":
					if mode != "legacy" || in["code"] != "1234567890abcdef" {
						t.Fatal("invalid legacy ticket")
					}
				default:
					t.Fatalf("unexpected route %s", r.URL.Path)
				}
				return reply(`{"key":"` + key + `"}`)
			})
			post := func(path, body, token string, want int) string {
				t.Helper()
				r := httptest.NewRequest("POST", "/api/v1/npc/"+path, strings.NewReader(body))
				r.RemoteAddr = "127.0.0.1:43123"
				r.Host = "127.0.0.1:59900"
				r.Header.Set("Content-Type", "application/json")
				if token != "" {
					r.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				out := w.Body.String()
				if w.Code != want || strings.Contains(out, key) || strings.Contains(out, "opaque") || strings.Contains(out, "1234567890abcdef") {
					t.Fatalf("%s status %d want %d, or leaked secret", path, w.Code, want)
				}
				return out
			}
			const account = `"account_host":"portal.test","account":"mail@example.test"`
			code := "{" + account + "}"
			login := "{" + account + `,"code":"123456","enabled":false}`
			post("code", code, "", 401)
			post("code", strings.Replace(code, "mail@example.test", "123", 1), credential, 400)
			post("login", login, credential, 410)
			post("code", code, credential, 200)
			post("login", strings.Replace(login, "portal.test", "wrong.test", 1), credential, 410)
			result := post("login", login, credential, 200)
			if mode == "legacy" {
				if !strings.Contains(result, `"confirm":"phone"`) || npc.Status().Paired {
					t.Fatal("missing second step")
				}
				result = post("login", "{"+account+`,"code":"654321","confirm":true,"enabled":false}`, credential, 200)
			}
			if mode == "local" {
				if !strings.Contains(result, `"local":true`) || strings.Contains(result, "npc-session-") || strings.Contains(result, credential) || len(npc.consoleSessions) != 0 || !server.local.valid(credential) || !npc.Status().Paired {
					t.Fatal("binding must preserve only the device-local login")
				}
				post("login", login, credential, 410)
				return
			}
			var session struct{ Data struct{ Session string } }
			if json.Unmarshal([]byte(result), &session) != nil || session.Data.Session == "" {
				t.Fatal("missing console session")
			}
			if paired, valid := npc.authenticateConsole("Bearer " + session.Data.Session); !paired || !valid || npc.settings.Device != key || npc.settings.AccountHost != "portal.test" {
				t.Fatal("device login not activated")
			}
			post("login", login, "local-admin", 401)
			post("login", login, session.Data.Session, 410)
		})
	}
}
