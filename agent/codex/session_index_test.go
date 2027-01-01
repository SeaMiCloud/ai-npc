package codex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/gorilla/websocket"
)

func TestSessionIndexLiveBeforeHistory(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	const old = "00000000-0000-0000-0000-000000000002"
	release := make(chan struct{})
	var calls atomic.Int32
	var liveCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var req struct {
				ID     *int64
				Method string
				Params map[string]any
			}
			if conn.ReadJSON(&req) != nil {
				return
			}
			if req.ID == nil {
				continue
			}
			var result any = map[string]any{}
			switch req.Method {
			case "initialize":
			case "thread/loaded/list":
				liveCalls.Add(1)
				result = map[string]any{"data": []string{id}}
			case "thread/read":
				if req.Params["includeTurns"] != false {
					t.Error("requested message history")
				}
				result = map[string]any{"thread": map[string]any{"id": id, "name": "live", "cwd": "C:/repo", "status": map[string]string{"type": "active"}}}
			case "project/list":
				result = map[string]any{"data": []any{map[string]any{"name": "demo", "id": "root"}}}
			case "thread/list":
				calls.Add(1)
				select {
				case <-release:
				case <-time.After(5 * time.Second):
					return
				}
				result = map[string]any{"data": []any{map[string]any{"id": id, "cwd": "C:/repo", "name": "stale"}, map[string]any{"id": old, "cwd": "C:/repo", "name": "older"}}}
			default:
				t.Errorf("unexpected method %s", req.Method)
				return
			}
			if conn.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
		}
	}))
	defer server.Close()
	a := &Agent{appServerDynamic: true, appServerConnectURL: "ws" + strings.TrimPrefix(server.URL, "http")}
	defer a.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	first, err := a.ListExternalIndex(ctx)
	if err != nil || !first.Refreshing || first.Partial || len(first.Sessions) != 1 || !first.Sessions[0].Busy {
		t.Fatalf("missing live result: %+v %v", first, err)
	}
	close(release)
	for {
		page, err := a.ListExternalIndex(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !page.Refreshing {
			if len(page.Sessions) != 2 || !page.Sessions[0].Busy || page.Sessions[0].Name != "live" || len(page.Projects) != 1 || calls.Load() != 1 || liveCalls.Load() != 1 {
				t.Fatalf("inconsistent snapshot %+v", page)
			}
			break
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSessionIndexMissingActivity(t *testing.T) {
	stale := []core.ExternalSession{{ID: "old", Busy: true}, {ID: "idle"}, {ID: "active"}}
	fresh := []core.ExternalSession{{ID: "active", Busy: true}}
	partial := mergeIndex(stale, fresh, true)
	if len(partial) != 3 || !partial[0].Busy || partial[1].Busy || !partial[1].StatusUnknown || !partial[2].StatusUnknown {
		t.Fatal("partial state reported as idle or stale running")
	}
	complete := mergeIndex(stale, fresh, false)
	if !complete[0].Busy || complete[1].Busy || complete[1].StatusUnknown || !stale[0].Busy {
		t.Fatal("activity reconciliation")
	}
}
