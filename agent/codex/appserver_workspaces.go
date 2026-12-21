package codex

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/SeaMiCloud/ai-npc/core"
)

type sharedProjectRoot struct {
	Path string `json:"path"`
}

type sharedProject struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	Roots []sharedProjectRoot `json:"roots"`
}

func (project sharedProject) externalProject() core.ExternalProject {
	result := core.ExternalProject{ID: project.ID, Name: project.Name, Roots: []string{}}
	for _, root := range project.Roots {
		if root.Path != "" {
			result.Roots = append(result.Roots, root.Path)
		}
	}
	return result
}

func sharedWorkspaceDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("enter an absolute directory path on the AI-NPC computer")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("the directory does not exist or AI-NPC cannot access it")
	}
	return path, nil
}

func sharedDirectoryKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func (a *Agent) CreateExternalProject(ctx context.Context, name, cwd string) (core.ExternalProject, error) {
	if !a.appServerDynamic {
		return core.ExternalProject{}, fmt.Errorf("codex: external projects are disabled")
	}
	path, err := sharedWorkspaceDirectory(cwd)
	if err != nil {
		return core.ExternalProject{}, err
	}
	if name == "" {
		name = filepath.Base(path)
		if name == string(filepath.Separator) {
			name = path
		}
	}
	if utf8.RuneCountInString(name) > 120 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return core.ExternalProject{}, fmt.Errorf("the project name must be 120 characters or fewer and contain no control characters")
	}
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return core.ExternalProject{}, err
	}
	defer conn.Close()
	key := sharedDirectoryKey(path)
	for _, project := range listSharedProjects(conn) {
		for _, root := range project.Roots {
			if sharedDirectoryKey(root) == key {
				return project, nil
			}
		}
	}
	var result struct {
		Project sharedProject `json:"project"`
	}
	params := map[string]any{
		"name": name, "roots": []sharedProjectRoot{{Path: path}},
		"idempotencyKey": fmt.Sprintf("ai-npc-%x", sha256.Sum256([]byte(key))),
	}
	if err := conn.request("project/create", params, &result); err != nil {
		return core.ExternalProject{}, fmt.Errorf("codex: create shared project: %w", err)
	}
	project := result.Project.externalProject()
	if project.ID == "" || project.Name == "" || len(project.Roots) == 0 {
		return core.ExternalProject{}, fmt.Errorf("codex: the shared App Server returned an incomplete project")
	}
	return project, nil
}

func (a *Agent) CreateExternalSession(ctx context.Context, projectID, cwd string) (core.ExternalSession, error) {
	if !a.appServerDynamic {
		return core.ExternalSession{}, fmt.Errorf("codex: external sessions are disabled")
	}
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return core.ExternalSession{}, err
	}
	defer conn.Close()
	if projectID != "" {
		var result struct {
			Project sharedProject `json:"project"`
		}
		if err := conn.request("project/read", map[string]string{"projectId": projectID}, &result); err != nil {
			return core.ExternalSession{}, fmt.Errorf("codex: read the selected project: %w", err)
		}
		project := result.Project.externalProject()
		if project.ID != projectID || len(project.Roots) == 0 {
			return core.ExternalSession{}, fmt.Errorf("codex: the selected project has no working directory")
		}
		cwd = project.Roots[0]
	}
	path, err := sharedWorkspaceDirectory(cwd)
	if err != nil {
		return core.ExternalSession{}, err
	}
	params := map[string]any{"cwd": path, "ephemeral": false}
	if projectID != "" {
		params["projectId"] = projectID
	}
	var result struct {
		Thread sharedThread `json:"thread"`
	}
	if err := conn.request("thread/start", params, &result); err != nil {
		return core.ExternalSession{}, fmt.Errorf("codex: create shared session: %w", err)
	}
	thread := result.Thread
	if !validSharedThreadID(thread.ID) || thread.Cwd == "" || (projectID != "" && thread.ProjectID != projectID) || thread.Ephemeral {
		return core.ExternalSession{}, fmt.Errorf("codex: the shared App Server did not confirm the requested session")
	}
	return thread.externalSession(), nil
}

func (a *Agent) ReadExternalDrafts(ctx context.Context, ids []string) []core.ExternalSession {
	// Drafts are supplementary. Keep their lookup bounded so a slow or
	// restarted server cannot block the list of ordinary conversations.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := openSharedAppServer(ctx, a.appServerConnectURL, "")
	if err != nil {
		return nil
	}
	defer conn.Close()
	var drafts []sharedThread
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if !validSharedThreadID(id) {
			continue
		}
		thread, err := readSharedThread(conn, id, false)
		if err != nil || strings.TrimSpace(thread.Preview) != "" {
			continue
		}
		drafts = append(drafts, thread)
	}
	return visibleSharedThreads(drafts)
}
