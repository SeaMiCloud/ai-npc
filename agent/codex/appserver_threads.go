package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
)

var sharedThreadIDPattern = regexp.MustCompile(`(?i)^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)

func validSharedThreadID(id string) bool { return sharedThreadIDPattern.MatchString(id) }

func (a *Agent) ExternalSessionsEnabled() bool { return a.appServerDynamic }

type sharedThread struct {
	ProjectID      string          `json:"projectId"`
	ParentThreadID string          `json:"parentThreadId"`
	Source         json.RawMessage `json:"source"`
	ThreadSource   string          `json:"threadSource"`
	Ephemeral      bool            `json:"ephemeral"`
	ID             string          `json:"id"`
	ModelProvider  string          `json:"modelProvider"`
	Name           string          `json:"name"`
	Preview        string          `json:"preview"`
	Cwd            string          `json:"cwd"`
	UpdatedAt      int64           `json:"updatedAt"`
	Status         struct {
		Type string `json:"type"`
	} `json:"status"`
	Turns []sharedTurn `json:"turns"`
}

type sharedTurn struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Items  []struct {
		Type    string   `json:"type"`
		Status  string   `json:"status"`
		Text    string   `json:"text"`
		Summary []string `json:"summary"`
		Changes []struct {
			Path string `json:"path"`
		} `json:"changes"`
		Content json.RawMessage `json:"content"`
	} `json:"items"`
}

func (thread sharedThread) externalSession() core.ExternalSession {
	name := strings.TrimSpace(thread.Name)
	if name == "" {
		name = strings.TrimSpace(thread.Preview)
	}
	if name == "" {
		name = thread.ID
	}
	title := []rune(name)
	if len(title) > 140 {
		name = string(title[:139]) + "…"
	}
	result := core.ExternalSession{ID: thread.ID, ProjectID: thread.ProjectID, UpdatedAt: thread.UpdatedAt, Name: name, Cwd: thread.Cwd, Busy: thread.Status.Type == "active"}
	for _, turn := range thread.Turns {
		result.Busy = result.Busy || turn.Status == "inProgress"
		for _, item := range turn.Items {
			var role, text string
			switch item.Type {
			case "agentMessage":
				role, text = "assistant", item.Text
			case "userMessage":
				role = "user"
				var contents []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				_ = json.Unmarshal(item.Content, &contents)
				var parts []string
				for _, content := range contents {
					if content.Type == "text" {
						parts = append(parts, content.Text)
					}
				}
				text = strings.Join(parts, "\n")
			}
			if strings.TrimSpace(text) != "" {
				result.History = append(result.History, core.HistoryEntry{Role: role, Content: text, Timestamp: time.Unix(thread.UpdatedAt, 0)})
			}
		}
	}
	if len(result.History) > 160 {
		result.History = result.History[len(result.History)-160:]
	}
	return result
}

func (a *Agent) ListExternalSessions(ctx context.Context, cursor string) (core.ExternalSessionPage, error) {
	if !a.appServerDynamic {
		return core.ExternalSessionPage{}, fmt.Errorf("codex: external sessions are disabled")
	}
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return core.ExternalSessionPage{}, err
	}
	defer conn.Close()
	var result struct {
		Data       []sharedThread `json:"data"`
		NextCursor string         `json:"nextCursor"`
	}
	params := map[string]any{"limit": 60, "sortKey": "updated_at", "modelProviders": []string{}, "archived": false, "sourceKinds": []string{"cli", "vscode", "appServer", "exec", "unknown"}}
	if cursor != "" {
		params["cursor"] = cursor
	}
	if err := conn.request("thread/list", params, &result); err != nil {
		return core.ExternalSessionPage{}, err
	}
	page := core.ExternalSessionPage{NextCursor: result.NextCursor}
	page.Sessions = visibleSharedThreads(result.Data)
	if cursor == "" {
		page.Projects = listSharedProjects(conn)
	}
	return page, nil
}

func visibleSharedThreads(threads []sharedThread) []core.ExternalSession {
	result := make([]core.ExternalSession, 0, len(threads))
	seen := make(map[string]bool, len(threads))
	for _, thread := range threads {
		if !validSharedThreadID(thread.ID) || thread.Cwd == "" || thread.Ephemeral || thread.ParentThreadID != "" || seen[thread.ID] {
			continue
		}
		source := strings.ToLower(thread.ThreadSource)
		if source == "subagent" || source == "guardian_review" {
			continue
		}
		var nested map[string]json.RawMessage
		if json.Unmarshal(thread.Source, &nested) == nil {
			if _, child := nested["subAgent"]; child {
				continue
			}
			if _, child := nested["subagent"]; child {
				continue
			}
		}
		seen[thread.ID] = true
		result = append(result, thread.externalSession())
	}
	return result
}

// Use the desktop's registered project names and roots when the server offers
// them. Older servers still support the thread list and working-directory groups.
func listSharedProjects(conn *appServerSession) []core.ExternalProject {
	var projects []core.ExternalProject
	var cursor string
	for page := 0; page < 10; page++ {
		var result struct {
			Data       []sharedProject `json:"data"`
			NextCursor string          `json:"nextCursor"`
		}
		params := map[string]any{"limit": 100, "sortKey": "recencyAt"}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if err := conn.request("project/list", params, &result); err != nil {
			return projects
		}
		for _, item := range result.Data {
			if item.ID == "" || item.Name == "" {
				continue
			}
			projects = append(projects, item.externalProject())
		}
		if result.NextCursor == "" || result.NextCursor == cursor {
			break
		}
		cursor = result.NextCursor
	}
	return projects
}

func (a *Agent) ReadExternalSession(ctx context.Context, id string, history bool) (core.ExternalSession, error) {
	if !a.appServerDynamic || !validSharedThreadID(id) {
		return core.ExternalSession{}, fmt.Errorf("codex: invalid shared session ID")
	}
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return core.ExternalSession{}, err
	}
	defer conn.Close()
	thread, err := readSharedThread(conn, id, history)
	if err != nil {
		return core.ExternalSession{}, err
	}
	return thread.externalSession(), nil
}

func readSharedThread(conn *appServerSession, id string, history bool) (sharedThread, error) {
	var result struct {
		Thread sharedThread `json:"thread"`
	}
	if err := conn.request("thread/read", map[string]any{"threadId": id, "includeTurns": history}, &result); err != nil {
		return sharedThread{}, err
	}
	if result.Thread.ID != id {
		return sharedThread{}, fmt.Errorf("codex: unexpected shared session")
	}
	return result.Thread, nil
}

func (a *Agent) InterruptExternalSession(ctx context.Context, id string) error {
	if !a.appServerDynamic || !validSharedThreadID(id) {
		return fmt.Errorf("codex: invalid shared session ID")
	}
	conn, err := connectSharedAppServer(ctx, a.appServerConnectURL, id)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.CancelTurn()
}
