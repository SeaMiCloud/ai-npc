package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/SeaMiCloud/ai-npc/internal/desktop"
)

// history.jsonl can outlive the actual conversation. It contains user input
// only. Never import pastedContents, synthesize replies or enable resume.
type promptEntry struct {
	Display, Project, SessionID string
	Timestamp                   int64
}

func walkPrompts(ctx context.Context, home string, visit func(promptEntry)) error {
	root, err := os.OpenRoot(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open("history.jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 8192), 16<<20)
	for scan.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var p promptEntry
		if json.Unmarshal(scan.Bytes(), &p) != nil || p.SessionID == "" || p.Project == "" {
			continue
		}
		p.Display = strings.TrimSpace(p.Display)
		if p.Display == "" || strings.HasPrefix(p.Display, "/") {
			continue
		}
		visit(p)
	}
	return scan.Err()
}

func promptSessions(ctx context.Context, home string, full map[string]bool) ([]core.DesktopThread, error) {
	summaries := map[string]core.DesktopThread{}
	err := walkPrompts(ctx, home, func(p promptEntry) {
		if full[p.SessionID] {
			return
		}
		d, ok := summaries[p.SessionID]
		if !ok {
			d = core.DesktopThread{ID: p.SessionID, Source: "Claude Code", Workspace: p.Project, Name: desktop.Title(p.Display), PromptsOnly: true}
		}
		if stamp := time.UnixMilli(p.Timestamp); stamp.After(d.Updated) {
			d.Updated = stamp
		}
		summaries[p.SessionID] = d
	})
	result := make([]core.DesktopThread, 0, len(summaries))
	for id, d := range summaries {
		d.Read = func(ctx context.Context, limit int) ([]core.HistoryEntry, error) {
			var rows []core.HistoryEntry
			size := 0
			err := walkPrompts(ctx, home, func(p promptEntry) {
				if p.SessionID != id {
					return
				}
				rows = append(rows, core.HistoryEntry{Role: "user", Content: p.Display, Timestamp: time.UnixMilli(p.Timestamp)})
				size += len(p.Display)
				for len(rows) > 1 && (len(rows) > limit || size > 4<<20) {
					size -= len(rows[0].Content)
					rows[0] = core.HistoryEntry{}
					rows = rows[1:]
				}
			})
			return rows, err
		}
		result = append(result, d)
	}
	return result, err
}
