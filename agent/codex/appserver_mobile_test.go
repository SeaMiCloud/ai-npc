package codex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/gorilla/websocket"
)

func TestSharedMobileActivityAndModelChoice(t *testing.T) {
	const threadID = "00000000-0000-0000-0000-000000000001"
	const otherID = "00000000-0000-0000-0000-000000000002"
	const turnID = "fixture-turn"
	type request struct {
		ID     *int64         `json:"id"`
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	requests := make(chan request, 40)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var req request
			if conn.ReadJSON(&req) != nil {
				return
			}
			if req.ID == nil || req.Method == "initialize" {
				if req.ID != nil {
					_ = conn.WriteJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
				}
				continue
			}
			requests <- req
			var result any
			switch req.Method {
			case "thread/read", "thread/resume":
				result = map[string]any{"thread": map[string]any{"id": req.Params["threadId"], "cwd": "C:/repo", "modelProvider": "fixture-provider", "status": map[string]any{"type": "active"}}}
			case "thread/turns/list":
				if req.Params["threadId"] == otherID {
					if req.Params["cursor"] == nil {
						result = json.RawMessage(`{"data":[{"id":"t2","status":"completed","items":[{"type":"agentMessage","text":"new"}]}],"nextCursor":"older"}`)
					} else {
						result = json.RawMessage(`{"data":[{"id":"t1","status":"completed","items":[{"type":"agentMessage","text":"old"}]}],"nextCursor":"older"}`)
					}
					break
				}
				result = json.RawMessage(`{"data":[{"id":"fixture-turn","status":"inProgress","items":[
					{"type":"commandExecution","status":"inProgress","command":"PRIVATE_COMMAND"},
					{"type":"reasoning","text":"PRIVATE_REASONING","content":["PRIVATE_REASONING_CONTENT"],"summary":["**Checking the layout**\nPRIVATE_SUMMARY_BODY"]},
					{"type":"fileChange","status":"completed","changes":[{"path":"PRIVATE_PATH"},{"path":"PRIVATE_PATH"}]},
					{"type":"webSearch","query":"PRIVATE_QUERY"}
				]}]}`)
			case "model/list":
				result = json.RawMessage(`{"data":[{"model":"fixture-model","displayName":"Fixture","defaultReasoningEffort":"medium","supportedReasoningEfforts":[{"reasoningEffort":"high"}]},{"model":"hidden-model","hidden":true}]}`)
			case "turn/start":
				result = map[string]any{"turn": map[string]any{"id": turnID}}
			case "turn/steer":
				result = map[string]any{"turnId": turnID}
			}
			if conn.WriteJSON(map[string]any{"id": req.ID, "result": result}) != nil {
				return
			}
		}
	}))
	defer server.Close()
	ctx := context.Background()
	a := &Agent{appServerDynamic: true, appServerConnectURL: "ws" + strings.TrimPrefix(server.URL, "http")}
	history, err := a.ReadExternalSession(ctx, otherID, true)
	if err != nil || len(history.History) != 2 || history.History[0].Content != "old" || history.History[1].Content != "new" {
		t.Fatalf("paged history: %+v %v", history, err)
	}
	if meta, newer, older := <-requests, <-requests, <-requests; meta.Params["includeTurns"] != false || newer.Params["itemsView"] != "summary" || older.Params["cursor"] != "older" {
		t.Fatal("unexpected history requests")
	}
	active, err := a.ReadExternalSessionActivity(ctx, threadID)
	if err != nil || !active.Busy || len(active.Activity) != 1 || active.Activity[0].Running != 1 || active.Activity[0].Files != 1 || active.Activity[0].Searches != 1 || active.Activity[0].Headline != "Checking the layout" {
		t.Fatalf("unexpected activity: %+v, %v", active, err)
	}
	if payload, _ := json.Marshal(active); strings.Contains(string(payload), "PRIVATE_") {
		t.Fatal("activity response included private tool or reasoning details")
	}
	if first, second := <-requests, <-requests; first.Method != "thread/read" || second.Method != "thread/turns/list" || second.Params["itemsView"] != "summary" || second.Params["deferImages"] != true {
		t.Fatalf("activity did not use observer-only reads: %v %v", first.Method, second.Method)
	}
	if err := a.SetExternalModel(ctx, threadID, core.ExternalModelChoice{Model: "fixture-model", Effort: "unsupported"}); err == nil {
		t.Fatal("accepted unsupported effort")
	}
	choice := core.ExternalModelChoice{Model: "fixture-model", Effort: "high"}
	if err := a.SetExternalModel(ctx, threadID, choice); err != nil {
		t.Fatal(err)
	}
	if a.sharedModelChoice(otherID).Model != "" {
		t.Fatal("model choice affected another thread")
	}
	session, err := a.StartSession(ctx, threadID)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Send("test", "fixture-1", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := session.Send("continue", "fixture-2", nil, nil); err != nil {
		t.Fatal(err)
	}
	sawStart, sawSteer, sawCatalog := false, false, false
	for len(requests) > 0 {
		req := <-requests
		switch req.Method {
		case "model/list":
			sawCatalog = req.Params["modelProvider"] == "fixture-provider"
		case "turn/start":
			sawStart = req.Params["model"] == choice.Model && req.Params["effort"] == choice.Effort && req.Params["threadId"] == threadID && req.Params["approvalPolicy"] == nil
		case "turn/steer":
			sawSteer = req.Params["model"] == nil && req.Params["effort"] == nil && req.Params["expectedTurnId"] == turnID
		}
	}
	if !sawCatalog || !sawStart || !sawSteer {
		t.Fatalf("want provider catalog, scoped start and untouched steer; got %t %t %t", sawCatalog, sawStart, sawSteer)
	}
	if err := a.SetExternalModel(ctx, threadID, core.ExternalModelChoice{}); err != nil || a.sharedModelChoice(threadID).Model != "" {
		t.Fatal("could not restore shared session defaults")
	}
}
