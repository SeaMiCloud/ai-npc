package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopHistoryMultipleProjectsAndResumeScope(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	child := filepath.Join(work, "subproject")
	for i, path := range []string{work, child} {
		base := filepath.Join(home, "projects", encodeClaudeProjectKey(path))
		if err := os.MkdirAll(base, 0700); err != nil {
			t.Fatal(err)
		}
		name := []string{"10000000-0000-0000-0000-000000000001", "20000000-0000-0000-0000-000000000002"}[i]
		cwd, _ := json.Marshal(path)
		raw := `{"type":"user","cwd":` + string(cwd) + `,"message":{"content":"hello"}}` + "\n" +
			`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"world"}]}}`
		if err := os.WriteFile(filepath.Join(base, name+".jsonl"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := &Agent{configEnv: []string{"CLAUDE_CONFIG_DIR=" + home}, workDir: work}
	rows, err := a.DesktopSessions(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatal(len(rows), err)
	}
	for _, d := range rows {
		if d.Name != "hello" || (d.ResumeID != "") != (d.Workspace == work) {
			t.Fatal("wrong CLI scope or title")
		}
		hist, err := d.Read(t.Context(), 1)
		if err != nil || len(hist) != 1 || hist[0].Content != "world" {
			t.Fatal(hist, err)
		}
	}
}

func TestDesktopPromptFallback(t *testing.T) {
	home := t.TempDir()
	a := &Agent{configEnv: []string{"CLAUDE_CONFIG_DIR=" + home}, workDir: home}
	data := "{\"display\":\"/login\",\"project\":\"project\",\"sessionId\":\"a\"}\n" +
		"{\"display\":\"first\",\"project\":\"project\",\"sessionId\":\"a\",\"pastedContents\":{\"secret\":\"never import\"}}\n" +
		"{\"display\":\"second\",\"project\":\"project\",\"sessionId\":\"a\",\"timestamp\":42}\n"
	if err := os.WriteFile(filepath.Join(home, "history.jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := a.DesktopSessions(t.Context())
	if err != nil || len(rows) != 1 || !rows[0].PromptsOnly || rows[0].ResumeID != "" || rows[0].Name != "first" || rows[0].Updated.UnixMilli() != 42 {
		t.Fatal(len(rows), err)
	}
	history, err := rows[0].Read(t.Context(), 1)
	if err != nil || len(history) != 1 || history[0].Content != "second" || history[0].Role != "user" {
		t.Fatal(history, err)
	}
	rows, err = promptSessions(t.Context(), home, map[string]bool{"a": true})
	if err != nil || len(rows) != 0 {
		t.Fatal("duplicate prompt log")
	}
}

func TestDesktopInstalledClaude(t *testing.T) {
	if os.Getenv("AI_NPC_TEST_LOCAL_HISTORY") != "1" {
		t.Skip()
	}
	a := &Agent{workDir: "."}
	rows, err := a.DesktopSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	projects := map[string]bool{}
	readable, partial := 0, 0
	for _, d := range rows {
		projects[d.Workspace] = true
		if d.PromptsOnly {
			partial++
		}
		if h, err := d.Read(t.Context(), 1); err == nil && len(h) > 0 {
			readable++
		}
	}
	t.Logf("projects=%d, sessions=%d, prompts-only=%d, readable=%d", len(projects), len(rows), partial, readable)
	if readable == 0 {
		t.Fatal("no readable histories")
	}
}
