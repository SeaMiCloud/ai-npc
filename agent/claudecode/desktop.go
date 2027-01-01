package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/SeaMiCloud/ai-npc/internal/desktop"
)

var desktopUUID = regexp.MustCompile("(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func (a *Agent) DesktopSessions(ctx context.Context) ([]core.DesktopThread, error) {
	if a.desktopDisabled {
		return nil, nil
	}
	home := a.configHome()
	if home == "" {
		return nil, os.ErrNotExist
	}
	base := filepath.Join(home, "projects")
	dirs, err := desktop.Entries(base)
	if err != nil {
		return nil, err
	}
	configured := a.GetWorkDir()
	work, err := filepath.Abs(configured)
	if err != nil {
		return nil, err
	}
	current := findProjectDir(home, work)
	var sessions []core.DesktopThread
	full := map[string]bool{}
	var partial error
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		path := filepath.Join(base, dir.Name())
		entries, err := desktop.Entries(path)
		if err != nil {
			partial = err
			continue
		}
		for _, file := range entries {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".jsonl") || strings.HasPrefix(file.Name(), "agent-") {
				continue
			}
			workspace := dir.Name()
			if path == current {
				workspace = work
			}
			d, err := desktop.Transcript(ctx, base, filepath.Join(dir.Name(), file.Name()), workspace, "Claude Code")
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					partial = err
				}
				continue
			}
			if path == current && samePath(d.Workspace, work) && desktopUUID.MatchString(d.ID) {
				d.ResumeID, d.ResumeDir = d.ID, configured
			}
			full[d.ID] = true
			sessions = append(sessions, d)
		}
	}
	fallback, err := promptSessions(ctx, home, full)
	return append(sessions, fallback...), errors.Join(partial, err)
}
