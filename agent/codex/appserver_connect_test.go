package codex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestAppServerConnectOnlySteersExistingTurn(t *testing.T) {
	const threadID = "existing-thread"
	const turnID = "desktop-turn"
	fixtureResults := make(chan map[string]any, 12)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var req struct {
				ID     *int64         `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if conn.ReadJSON(&req) != nil {
				return
			}
			if req.ID == nil {
				continue
			}
			var result any = map[string]any{}
			switch req.Method {
			case "thread/resume":
				fixtureResults <- map[string]any{"method": req.Method, "params": req.Params}
				result = map[string]any{"thread": map[string]any{"id": threadID, "turns": []any{map[string]any{"id": turnID, "status": "inProgress"}}}}
			case "turn/steer":
				fixtureResults <- map[string]any{"method": req.Method, "params": req.Params}
				result = map[string]any{"turnId": turnID}
			case "turn/interrupt", "turn/start", "thread/start":
				fixtureResults <- map[string]any{"method": req.Method, "params": req.Params}
			}
			if conn.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
			if req.Method == "turn/interrupt" {
				if conn.WriteJSON(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": threadID, "turn": map[string]any{"id": turnID, "status": "interrupted"}}}) != nil {
					return
				}
			}
		}
	}))
	defer server.Close()
	agent, err := New(map[string]any{
		"backend": "app_server", "cmd": "missing-codex-test-binary", "app_server_connect_url": "ws" + strings.TrimPrefix(server.URL, "http"), "app_server_thread_id": threadID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if wrong, err := agent.StartSession(context.Background(), "another-thread"); err == nil {
		wrong.Close()
		t.Fatal("attached to an unexpected thread")
	}
	session, err := agent.StartSession(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.CurrentSessionID() != threadID {
		t.Fatalf("thread ID = %q", session.CurrentSessionID())
	}
	if err := session.Send("continue the current turn", "fixture", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := session.(interface{ CancelTurn() error }).CancelTurn(); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"thread/resume", "turn/steer", "turn/interrupt"} {
		select {
		case event := <-fixtureResults:
			params := event["params"].(map[string]any)
			if event["method"] != method || params["threadId"] != threadID {
				t.Fatalf("want %s for %s, got %v", method, threadID, event)
			}
			if method == "thread/resume" && params["approvalPolicy"] != nil {
				t.Fatal("attach changed existing approval policy")
			}
			if method == "turn/steer" && params["expectedTurnId"] != turnID {
				t.Fatalf("wrong steer target: %v", params)
			}
			if method == "turn/interrupt" && params["turnId"] != turnID {
				t.Fatalf("wrong interrupt target: %v", params)
			}
		default:
			t.Fatalf("missing %s RPC", method)
		}
	}
	if len(fixtureResults) != 0 {
		t.Fatalf("unexpected RPCs: %d", len(fixtureResults))
	}
}

func TestAppServerConnectOnlyRejectsInvalidConfiguration(t *testing.T) {
	for _, endpoint := range []string{"ws://192.0.2.1:9999", "ws://localhost", "http://127.0.0.1:9999", "ws://local@localhost:9999", "ws://127.0.0.1:9999?token=hidden"} {
		if _, err := New(map[string]any{"backend": "app_server", "app_server_connect_url": endpoint, "app_server_thread_id": "thread"}); err == nil || !strings.Contains(err.Error(), "app_server_connect_url") {
			t.Fatalf("invalid endpoint was not rejected by the URL validation: %v", err)
		}
	}
	if _, err := New(map[string]any{"backend": "app_server", "app_server_connect_url": "ws://127.0.0.1:9999"}); err == nil || !strings.Contains(err.Error(), "app_server_thread_id") {
		t.Fatalf("missing thread ID was not rejected: %v", err)
	}
}
