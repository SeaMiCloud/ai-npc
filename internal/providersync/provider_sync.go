package providersync

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	_ "modernc.org/sqlite"
)

const (
	stateFilename = "provider-sync-state.json"
	lockFilename  = "provider-sync.lock"
)

type Result struct {
	Changed          bool
	Provider         string
	PreviousProvider string
	RolloutFiles     int
	SQLiteRows       int
	BackupDirectory  string
}

type syncState struct {
	Provider string `json:"provider"`
}

type configFile struct {
	ModelProvider string `toml:"model_provider"`
}

type rolloutChange struct {
	Path          string
	OriginalBytes []byte
	UpdatedBytes  []byte
}

// SyncIfProviderChanged aligns Codex rollout metadata and its SQLite thread
// index before the desktop App Server is started. It is intentionally limited
// to provider metadata and does not read message bodies or auth files.
func SyncIfProviderChanged(ctx context.Context, stateDir string) (Result, error) {
	provider, err := currentProvider()
	if err != nil {
		return Result{}, err
	}
	if provider == "" {
		return Result{}, errors.New("Codex config.toml does not define model_provider")
	}
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return Result{}, fmt.Errorf("create provider sync state: %w", err)
	}
	release, err := acquireLock(filepath.Join(stateDir, lockFilename))
	if err != nil {
		return Result{}, err
	}
	defer release()

	previous := readState(filepath.Join(stateDir, stateFilename))
	home, err := codexHome()
	if err != nil {
		return Result{}, err
	}
	rollouts, observed, err := collectRollouts(ctx, home)
	if err != nil {
		return Result{}, err
	}
	dbPath := findStateDB(home)
	dbProviders, err := readDBProviders(dbPath)
	if err != nil {
		return Result{}, err
	}
	needsSync := previous != "" && previous != provider
	for observedProvider := range observed {
		if observedProvider != provider {
			needsSync = true
		}
	}
	for dbProvider := range dbProviders {
		if dbProvider != "" && dbProvider != provider {
			needsSync = true
		}
	}
	if !needsSync {
		if err := writeState(filepath.Join(stateDir, stateFilename), syncState{Provider: provider}); err != nil {
			return Result{}, err
		}
		return Result{Provider: provider, PreviousProvider: previous}, nil
	}

	changes := make([]rolloutChange, 0)
	for _, path := range rollouts {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		default:
		}
		change, changed, err := prepareRollout(path, provider)
		if err != nil {
			return Result{}, err
		}
		if changed {
			changes = append(changes, change)
		}
	}
	backup, err := backupChanges(stateDir, home, dbPath, changes)
	if err != nil {
		return Result{}, err
	}
	if err := applyRollouts(changes); err != nil {
		return Result{Changed: true, Provider: provider, PreviousProvider: previous, RolloutFiles: len(changes), BackupDirectory: backup}, fmt.Errorf("apply Codex rollout provider metadata: %w", err)
	}
	rows, err := updateDB(dbPath, provider)
	if err != nil {
		return Result{Changed: true, Provider: provider, PreviousProvider: previous, RolloutFiles: len(changes), BackupDirectory: backup}, fmt.Errorf("update Codex thread provider metadata: %w", err)
	}
	if err := writeState(filepath.Join(stateDir, stateFilename), syncState{Provider: provider}); err != nil {
		return Result{Changed: true, Provider: provider, PreviousProvider: previous, RolloutFiles: len(changes), SQLiteRows: rows, BackupDirectory: backup}, err
	}
	return Result{Changed: true, Provider: provider, PreviousProvider: previous, RolloutFiles: len(changes), SQLiteRows: rows, BackupDirectory: backup}, nil
}

func currentProvider() (string, error) {
	home, err := codexHome()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		return "", fmt.Errorf("read Codex config.toml: %w", err)
	}
	var cfg configFile
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return "", fmt.Errorf("parse Codex config.toml: %w", err)
	}
	return strings.TrimSpace(cfg.ModelProvider), nil
}

func codexHome() (string, error) {
	if value := strings.TrimSpace(os.Getenv("CODEX_HOME")); value != "" {
		return filepath.Abs(value)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home for Codex: %w", err)
	}
	return filepath.Join(home, ".codex"), nil
}

func findStateDB(home string) string {
	for _, path := range []string{
		filepath.Join(home, "sqlite", "state_5.sqlite"),
		filepath.Join(home, "state_5.sqlite"),
	} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

func collectRollouts(ctx context.Context, home string) ([]string, map[string]bool, error) {
	var paths []string
	observed := make(map[string]bool)
	for _, directory := range []string{"sessions", "archived_sessions"} {
		root := filepath.Join(home, directory)
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				if errors.Is(walkErr, os.ErrNotExist) {
					return filepath.SkipDir
				}
				return walkErr
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			if entry.IsDir() || !strings.HasPrefix(entry.Name(), "rollout-") || !strings.HasSuffix(entry.Name(), ".jsonl") {
				return nil
			}
			provider, ok, err := rolloutProvider(path)
			if err != nil {
				return err
			}
			if ok {
				observed[provider] = true
				paths = append(paths, path)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	sort.Strings(paths)
	return paths, observed, nil
}

func rolloutProvider(path string) (string, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer file.Close()
	line, err := bufio.NewReaderSize(file, 128*1024).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", false, err
	}
	var record struct {
		Type    string `json:"type"`
		Payload struct {
			Provider string `json:"model_provider"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &record) != nil || record.Type != "session_meta" {
		return "", false, nil
	}
	return strings.TrimSpace(record.Payload.Provider), record.Payload.Provider != "", nil
}

func prepareRollout(path, provider string) (rolloutChange, bool, error) {
	original, err := os.ReadFile(path)
	if err != nil {
		return rolloutChange{}, false, err
	}
	newline := []byte("\n")
	lineEnd := 0
	if index := strings.IndexByte(string(original), '\n'); index >= 0 {
		lineEnd = index + 1
	} else {
		lineEnd = len(original)
		newline = nil
	}
	line := original[:lineEnd]
	var record map[string]any
	if err := json.Unmarshal(line, &record); err != nil {
		return rolloutChange{}, false, nil
	}
	if record["type"] != "session_meta" {
		return rolloutChange{}, false, nil
	}
	payload, ok := record["payload"].(map[string]any)
	if !ok {
		return rolloutChange{}, false, nil
	}
	old, _ := payload["model_provider"].(string)
	if old == provider || old == "" {
		return rolloutChange{}, false, nil
	}
	payload["model_provider"] = provider
	updatedLine, err := json.Marshal(record)
	if err != nil {
		return rolloutChange{}, false, err
	}
	updated := append(updatedLine, newline...)
	updated = append(updated, original[lineEnd:]...)
	return rolloutChange{Path: path, OriginalBytes: original, UpdatedBytes: updated}, true, nil
}

func readDBProviders(path string) (map[string]bool, error) {
	result := make(map[string]bool)
	if path == "" {
		return result, nil
	}
	db, err := sql.Open("sqlite", path+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT DISTINCT COALESCE(model_provider, '') FROM threads")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var provider string
		if err := rows.Scan(&provider); err != nil {
			return nil, err
		}
		result[strings.TrimSpace(provider)] = true
	}
	return result, rows.Err()
}

func updateDB(path, provider string) (int, error) {
	if path == "" {
		return 0, nil
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	result, err := tx.Exec("UPDATE threads SET model_provider = ? WHERE COALESCE(model_provider, '') <> ?", provider, provider)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

func backupChanges(stateDir, home, dbPath string, changes []rolloutChange) (string, error) {
	if len(changes) == 0 && dbPath == "" {
		return "", nil
	}
	stamp := time.Now().UTC().Format("20060102-150405.000000000")
	backup := filepath.Join(stateDir, "provider-sync-backups", stamp)
	if err := os.MkdirAll(backup, 0700); err != nil {
		return "", err
	}
	if dbPath != "" {
		if err := copyFile(dbPath, filepath.Join(backup, "state_5.sqlite")); err != nil {
			return "", err
		}
	}
	for _, change := range changes {
		rel, err := filepath.Rel(home, change.Path)
		if err != nil {
			return "", err
		}
		target := filepath.Join(backup, "codex-home", rel)
		if err := copyFile(change.Path, target); err != nil {
			return "", err
		}
	}
	return backup, nil
}

func applyRollouts(changes []rolloutChange) error {
	for _, change := range changes {
		tmp := change.Path + ".ai-npc-provider-sync.tmp"
		if err := os.WriteFile(tmp, change.UpdatedBytes, 0600); err != nil {
			return err
		}
		if err := os.Rename(tmp, change.Path); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	return nil
}

func acquireLock(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("provider sync is already running or locked: %w", err)
	}
	_, _ = file.WriteString(fmt.Sprintf("pid=%d\n", os.Getpid()))
	_ = file.Close()
	return func() { _ = os.Remove(path) }, nil
}

func readState(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var state syncState
	if json.Unmarshal(data, &state) != nil {
		return ""
	}
	return strings.TrimSpace(state.Provider)
}

func writeState(path string, state syncState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func copyFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0600)
}
