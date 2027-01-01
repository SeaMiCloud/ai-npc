// Package desktop reads local conversation transcripts without invoking a CLI.
package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
)

func Entries(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

func Title(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 100 {
		return string(r[:100]) + "…"
	}
	return text
}

type record struct {
	Role, Type, Timestamp, Cwd, CustomTitle, Summary string
	IsMeta, IsSidechain                              bool
	Message                                          struct{ Content json.RawMessage }
}

func textOf(content json.RawMessage) string {
	if len(content) == 0 {
		return ""
	}
	var text string
	if content[0] == '"' {
		if json.Unmarshal(content, &text) != nil {
			return ""
		}
	} else {
		var blocks []struct{ Type, Text string }
		if json.Unmarshal(content, &blocks) != nil {
			return ""
		}
		var texts []string
		for _, b := range blocks {
			if b.Type == "text" {
				texts = append(texts, b.Text)
			}
		}
		text = strings.Join(texts, "\n")
	}
	// Strip Cursor's injected file/environment context around the user's text.
	if _, rest, ok := strings.Cut(text, "<user_query>"); ok {
		if body, _, ok := strings.Cut(rest, "</user_query>"); ok {
			text = body
		}
	}
	return strings.TrimSpace(text)
}

// Open only paths relative to the transcript root and reject junctions that
// lead outside it, including if a directory changes after indexing.
func scan(ctx context.Context, base, rel string, limit int) (name, cwd string, history []core.HistoryEntry, err error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return "", "", nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(rel)
	if err != nil {
		return "", "", nil, err
	}
	defer func() { _ = f.Close() }()
	var reader io.Reader = f
	if limit == 0 {
		reader = io.LimitReader(f, 256<<10)
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 8192), 16<<20)
	bytes := 0
	for scanner.Scan() {
		if ctx.Err() != nil {
			return "", "", nil, ctx.Err()
		}
		var v record
		if json.Unmarshal(scanner.Bytes(), &v) != nil || v.IsSidechain {
			continue
		}
		if v.Cwd != "" && cwd == "" {
			cwd = v.Cwd
		}
		if v.CustomTitle != "" {
			name = Title(v.CustomTitle)
		}
		if name == "" && v.Type == "summary" {
			name = Title(v.Summary)
		}
		if v.IsMeta {
			continue
		}
		role := v.Role
		if role == "" {
			role = v.Type
		}
		if role != "user" && role != "assistant" {
			continue
		}
		content := textOf(v.Message.Content)
		if content == "" {
			continue
		}
		if name == "" && role == "user" {
			name = Title(content)
		}
		if limit == 0 {
			if name != "" {
				break
			}
			continue
		}
		stamp, _ := time.Parse(time.RFC3339Nano, v.Timestamp)
		history = append(history, core.HistoryEntry{Role: role, Content: content, Timestamp: stamp})
		bytes += len(content)
		for len(history) > 1 && (len(history) > limit || bytes > 4<<20) {
			bytes -= len(history[0].Content)
			history[0] = core.HistoryEntry{}
			history = history[1:]
		}
	}
	return name, cwd, history, scanner.Err()
}

func Transcript(ctx context.Context, base, rel, workspace, source string) (core.DesktopThread, error) {
	id := strings.TrimSuffix(filepath.Base(rel), ".jsonl")
	info, err := os.Lstat(filepath.Join(base, rel))
	if err != nil {
		return core.DesktopThread{}, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || id == "" {
		return core.DesktopThread{}, os.ErrNotExist
	}
	name, cwd, _, err := scan(ctx, base, rel, 0)
	if err != nil {
		return core.DesktopThread{}, err
	}
	if cwd != "" {
		workspace = cwd
	}
	if name == "" {
		name = id
	}
	return core.DesktopThread{Source: source, ID: id, Workspace: workspace, Name: name, Updated: info.ModTime(),
		Read: func(ctx context.Context, limit int) ([]core.HistoryEntry, error) {
			_, _, rows, err := scan(ctx, base, rel, limit)
			return rows, err
		}}, nil
}
