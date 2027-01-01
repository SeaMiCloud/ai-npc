package cursor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/SeaMiCloud/ai-npc/internal/desktop"
	_ "modernc.org/sqlite"
)

func cursorGlobalDB(home string) string {
	var base string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("APPDATA")
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	default:
		base = os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "Cursor", "User", "globalStorage", "state.vscdb")
}

func (a *Agent) DesktopSessions(ctx context.Context) ([]core.DesktopThread, error) {
	if a.desktopDisabled {
		return nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	byID, err := cursorDesktopIndex(ctx, cursorGlobalDB(home), excluded)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if fileErr := addCursorTranscripts(ctx, filepath.Join(home, ".cursor", "projects"), byID); fileErr != nil && err == nil {
		err = fileErr
	}
	work := a.GetWorkDir()
	cli, cliErr := listCursorSessions(work)
	if cliErr != nil && err == nil {
		err = cliErr
	}
	for _, s := range cli {
		if !filepath.IsLocal(s.ID) || filepath.Base(s.ID) != s.ID || s.ID == "." || strings.HasPrefix(s.ID, "-") {
			continue
		}
		entry, exists := byID[s.ID]
		if !exists {
			entry = core.DesktopThread{ID: s.ID, Source: "Cursor", Name: s.Summary, Workspace: work, Updated: s.ModifiedAt,
				Read: func(ctx context.Context, limit int) ([]core.HistoryEntry, error) {
					if work != a.GetWorkDir() {
						return nil, errors.New("workspace changed")
					}
					return a.GetSessionHistory(ctx, s.ID, limit)
				}}
		}
		entry.ResumeID, entry.ResumeDir = s.ID, work
		byID[s.ID] = entry
	}
	for id := range excluded {
		delete(byID, id)
	}
	sessions := make([]core.DesktopThread, 0, len(byID))
	for _, d := range byID {
		sessions = append(sessions, d)
	}
	return sessions, err
}

// Cursor stores a top-level transcript either flat or under <id>/<id>.jsonl.
// Do not recursively import subagents, generated notes, or arbitrary files.
func addCursorTranscripts(ctx context.Context, base string, byID map[string]core.DesktopThread) error {
	projects, err := desktop.Entries(base)
	if err != nil {
		return err
	}
	for _, project := range projects {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !project.IsDir() {
			continue
		}
		rel := filepath.Join(project.Name(), "agent-transcripts")
		dir := filepath.Join(base, rel)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		entries, err := desktop.Entries(dir)
		if err != nil {
			continue
		}
		for _, file := range entries {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			name := file.Name()
			if file.IsDir() {
				name = filepath.Join(name, name+".jsonl")
			} else if !strings.HasSuffix(name, ".jsonl") {
				continue
			}
			id := strings.TrimSuffix(filepath.Base(name), ".jsonl")
			existing, exists := byID[id]
			if exists && existing.Name != "" && existing.Name != id {
				relFile := filepath.Join(rel, name)
				readDB := existing.Read
				existing.Read = func(ctx context.Context, limit int) ([]core.HistoryEntry, error) {
					h, err := readDB(ctx, limit)
					if len(h) > 0 || ctx.Err() != nil {
						return h, err
					}
					d, fileErr := desktop.Transcript(ctx, base, relFile, project.Name(), "Cursor")
					if fileErr != nil {
						return h, err
					}
					return d.Read(ctx, limit)
				}
				byID[id] = existing
				continue
			}
			d, err := desktop.Transcript(ctx, base, filepath.Join(rel, name), project.Name(), "Cursor")
			if err != nil {
				continue
			}
			if exists && existing.Workspace != "" {
				d.Workspace = existing.Workspace
			}
			byID[id] = d
		}
	}
	return nil
}

func openCursorDB(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	path = filepath.ToSlash(absolute)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(500)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// Only read the compact composerHeaders index. The global bubble store can
// be tens of GB. Its values are fetched by key only when a chat is opened.
func cursorDesktopIndex(ctx context.Context, path string, excluded map[string]bool) (map[string]core.DesktopThread, error) {
	result := map[string]core.DesktopThread{}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return result, nil
		}
		return result, err
	}
	db, err := openCursorDB(path)
	if err != nil {
		return result, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT h.composerId, coalesce(h.lastUpdatedAt,h.createdAt,0),
 CASE WHEN coalesce(h.isArchived,0)=0 AND coalesce(h.isSubagent,0)=0 THEN h.value END,
 EXISTS(SELECT 1 FROM cursorDiskKV WHERE key >= ('bubbleId:' || h.composerId || ':') AND key < ('bubbleId:' || h.composerId || ';'))
 FROM composerHeaders h`)
	if err != nil {
		return result, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var updated int64
		var raw []byte
		var hasBodies bool
		if rows.Scan(&id, &updated, &raw, &hasBodies) != nil || id == "" || strings.ContainsAny(id, ":/\\") {
			continue
		}
		var meta struct {
			Name, Subtitle                string
			IsDraft, IsBestOfNSubcomposer bool
			WorkspaceIdentifier           struct {
				URI struct{ FSPath, Path string }
			}
		}
		if len(raw) > 0 && json.Unmarshal(raw, &meta) != nil {
			continue
		}
		if len(raw) == 0 || meta.IsDraft || meta.IsBestOfNSubcomposer {
			excluded[id] = true
			continue
		}
		// Empty desktop placeholders are common. A separate local transcript
		// can still supply the conversation via addCursorTranscripts.
		if !hasBodies {
			continue
		}
		workspace := meta.WorkspaceIdentifier.URI.FSPath
		if workspace == "" {
			workspace = meta.WorkspaceIdentifier.URI.Path
		}
		if workspace == "" {
			workspace = "Cursor"
		}
		name := desktop.Title(meta.Name)
		if name == "" {
			name = desktop.Title(meta.Subtitle)
		}
		if name == "" {
			name = id
		}
		result[id] = core.DesktopThread{Source: "Cursor", ID: id, Updated: time.UnixMilli(updated), Workspace: workspace, Name: name,
			Read: func(ctx context.Context, limit int) ([]core.HistoryEntry, error) {
				return readDesktopBubbles(ctx, path, id, limit)
			}}
	}
	return result, rows.Err()
}

type bubbleRef struct {
	BubbleID  string
	Type      int
	CreatedAt string
}

func readDesktopBubbles(ctx context.Context, path, id string, limit int) ([]core.HistoryEntry, error) {
	db, err := openCursorDB(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	prefix := "composerConvHeaders:" + id
	rows, err := db.QueryContext(ctx, `SELECT value FROM cursorDiskKV WHERE key>=? AND key<? ORDER BY key DESC LIMIT 16`, prefix+":", prefix+";")
	if err != nil {
		return nil, err
	}
	var refs []bubbleRef
	for rows.Next() {
		var raw []byte
		var page []bubbleRef
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &page) != nil {
			continue
		}
		slices.Reverse(page)
		refs = append(refs, page...)
	}
	err = rows.Err()
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		var raw []byte
		err = db.QueryRowContext(ctx, `SELECT json_extract(CAST(value AS TEXT),'$.fullConversationHeadersOnly') FROM cursorDiskKV WHERE key=?`, "composerData:"+id).Scan(&raw)
		if err != nil || json.Unmarshal(raw, &refs) != nil || len(refs) == 0 {
			return nil, fmt.Errorf("cursor: missing conversation headers")
		}
		slices.Reverse(refs)
	}
	stmt, err := db.PrepareContext(ctx, `SELECT json_extract(CAST(value AS TEXT),'$.text'),json_extract(CAST(value AS TEXT),'$.createdAt') FROM cursorDiskKV WHERE key=?`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stmt.Close() }()
	var history []core.HistoryEntry
	bytes := 0
	for _, ref := range refs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if ref.BubbleID == "" || (ref.Type != 1 && ref.Type != 2) {
			continue
		}
		var text, created sql.NullString
		err := stmt.QueryRowContext(ctx, "bubbleId:"+id+":"+ref.BubbleID).Scan(&text, &created)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(text.String) == "" {
			continue
		}
		stamp, _ := time.Parse(time.RFC3339Nano, created.String)
		if stamp.IsZero() {
			stamp, _ = time.Parse(time.RFC3339Nano, ref.CreatedAt)
		}
		role := "assistant"
		if ref.Type == 1 {
			role = "user"
		}
		history = append(history, core.HistoryEntry{Role: role, Content: text.String, Timestamp: stamp})
		bytes += len(text.String)
		if len(history) >= limit || bytes >= 4<<20 {
			break
		}
	}
	slices.Reverse(history)
	return history, nil
}
