package codex

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SeaMiCloud/ai-npc/core"
)

const sharedActivityLimit = 4

// ReadExternalSessionActivity is observer-only: it never resumes a thread or
// subscribes to approval requests, including for turns started on the desktop.
func (a *Agent) ReadExternalSessionActivity(ctx context.Context, id string) (core.ExternalSession, error) {
	if !a.appServerDynamic || !validSharedThreadID(id) {
		return core.ExternalSession{}, fmt.Errorf("codex: invalid shared session ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return core.ExternalSession{}, err
	}
	defer conn.Close()
	thread, err := readSharedThread(conn, id, false)
	if err != nil {
		return core.ExternalSession{}, err
	}
	result := thread.externalSession()
	var recent struct {
		Data []sharedTurn `json:"data"`
	}
	if err := conn.request("thread/turns/list", map[string]any{
		"threadId": id, "limit": sharedActivityLimit, "sortDirection": "desc", "itemsView": "summary", "deferImages": true,
	}, &recent); err != nil {
		return result, nil
	}
	if len(recent.Data) > 0 && recent.Data[0].Status == "inProgress" {
		result.Busy = true
	}
	for i, turn := range recent.Data {
		if i >= sharedActivityLimit {
			break
		}
		// Summary turns omit tool items. Defer large outputs and images,
		// retaining only the fields used for the activity counters.
		if turn.ID != "" && !slices.ContainsFunc(turn.Items, func(item sharedItem) bool { return item.Type == "commandExecution" || item.Type == "fileChange" }) {
			var items []sharedItem
			params := map[string]any{"threadId": id, "turnId": turn.ID, "limit": 32, "sortDirection": "desc", "deferImages": true, "deferOutput": map[string]bool{"commandExecution": true, "mcpToolCall": true}}
			for page := 0; page < 4; page++ {
				var result struct {
					Data []struct {
						Item sharedItem `json:"item"`
					} `json:"data"`
					Next string `json:"nextCursor"`
				}
				if err := conn.request("thread/items/list", params, &result); err != nil {
					break
				}
				for _, entry := range result.Data {
					items = append(items, entry.Item)
				}
				if result.Next == "" || params["cursor"] == result.Next {
					break
				}
				params["cursor"] = result.Next
			}
			if len(items) > 0 {
				slices.Reverse(items)
				turn.Items = items
			}
		}
		if activity, ok := summarizeSharedTurn(turn); ok {
			result.Activity = append(result.Activity, activity)
		}
	}
	return result, nil
}

// Only expose counts, status and an explicitly published summary heading. Do
// not copy command strings, tool arguments, output, diffs or raw reasoning.
func summarizeSharedTurn(turn sharedTurn) (core.ExternalTurnActivity, bool) {
	activity := core.ExternalTurnActivity{ID: turn.ID, Status: "unknown"}
	switch turn.Status {
	case "inProgress", "completed", "failed", "interrupted":
		activity.Status = turn.Status
	}
	files := map[string]bool{}
	for _, item := range turn.Items {
		switch item.Type {
		case "reasoning":
			for _, summary := range item.Summary {
				line, _, _ := strings.Cut(strings.TrimSpace(summary), "\n")
				if title := sharedActivityHeading(line); title != "" {
					activity.Headline = title
				}
			}
		case "commandExecution":
			activity.Commands++
			if turn.Status == "inProgress" && item.Status == "inProgress" {
				activity.Running++
			}
		case "fileChange":
			if item.Status == "completed" {
				for _, change := range item.Changes {
					if change.Path != "" {
						files[change.Path] = true
					}
				}
			} else {
				activity.Tools++
			}
		case "webSearch":
			activity.Searches++
		case "mcpToolCall", "dynamicToolCall", "collabToolCall", "imageView", "plan":
			activity.Tools++
		}
	}
	activity.Files = len(files)
	return activity, turn.ID != "" && (activity.Commands+activity.Files+activity.Searches+activity.Tools > 0 || activity.Status == "inProgress" || activity.Headline != "")
}

func sharedActivityHeading(line string) string {
	line = strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(line, "**") && strings.HasSuffix(line, "**") && len(line) > 4:
		line = strings.TrimSpace(line[2 : len(line)-2])
	case strings.HasPrefix(line, "#") && strings.HasPrefix(strings.TrimLeft(line, "#"), " "):
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	default:
		// Do not turn a paragraph of the public summary into an activity label.
		return ""
	}
	if strings.ContainsAny(line, "\r\n\t`") || utf8.RuneCountInString(line) > 100 {
		return ""
	}
	return line
}

func (a *Agent) sharedModelChoice(id string) core.ExternalModelChoice {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.sharedModels[id]
}

func (a *Agent) ExternalModelOptions(ctx context.Context, id string) (core.ExternalModelOptions, error) {
	if !a.appServerDynamic || !validSharedThreadID(id) {
		return core.ExternalModelOptions{}, fmt.Errorf("codex: invalid shared session ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return core.ExternalModelOptions{}, err
	}
	defer conn.Close()
	thread, err := readSharedThread(conn, id, false)
	if err != nil {
		return core.ExternalModelOptions{}, err
	}
	result := core.ExternalModelOptions{Models: []core.ExternalModel{}, Choice: a.sharedModelChoice(id)}
	params := map[string]any{"limit": 50, "includeHidden": false}
	if thread.ModelProvider != "" {
		params["modelProvider"] = thread.ModelProvider
	}
	for page := 0; page < 4; page++ {
		var response struct {
			Data []struct {
				Model         string `json:"model"`
				Name          string `json:"displayName"`
				Hidden        bool   `json:"hidden"`
				DefaultEffort string `json:"defaultReasoningEffort"`
				Efforts       []struct {
					Effort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
			} `json:"data"`
			NextCursor string `json:"nextCursor"`
		}
		if err := conn.request("model/list", params, &response); err != nil {
			return core.ExternalModelOptions{}, err
		}
		for _, model := range response.Data {
			if model.Hidden || model.Model == "" {
				continue
			}
			item := core.ExternalModel{Model: model.Model, Name: model.Name, DefaultEffort: model.DefaultEffort, Efforts: []string{}}
			for _, effort := range model.Efforts {
				if effort.Effort != "" && !slices.Contains(item.Efforts, effort.Effort) {
					item.Efforts = append(item.Efforts, effort.Effort)
				}
			}
			result.Models = append(result.Models, item)
		}
		if response.NextCursor == "" || params["cursor"] == response.NextCursor {
			break
		}
		params["cursor"] = response.NextCursor
	}
	return result, nil
}

func (a *Agent) SetExternalModel(ctx context.Context, id string, choice core.ExternalModelChoice) error {
	if !a.appServerDynamic || !validSharedThreadID(id) || len(choice.Model) > 200 || len(choice.Effort) > 32 {
		return fmt.Errorf("codex: invalid shared model selection")
	}
	if choice != (core.ExternalModelChoice{}) {
		options, err := a.ExternalModelOptions(ctx, id)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(options.Models, func(model core.ExternalModel) bool {
			return model.Model == choice.Model && (choice.Effort == "" || slices.Contains(model.Efforts, choice.Effort))
		}) {
			return fmt.Errorf("codex: unavailable model or reasoning effort")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if choice.Model == "" {
		delete(a.sharedModels, id)
		return nil
	}
	if a.sharedModels == nil {
		a.sharedModels = make(map[string]core.ExternalModelChoice)
	}
	if _, exists := a.sharedModels[id]; !exists && len(a.sharedModels) >= 256 {
		return fmt.Errorf("codex: too many shared model overrides")
	}
	a.sharedModels[id] = choice
	return nil
}
