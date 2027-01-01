package cursor

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SeaMiCloud/ai-npc/core"
)

func init() {
	core.RegisterAgent("cursor", New)
}

// Agent drives the Cursor Agent CLI (`agent`) using --print --output-format stream-json.
//
// Modes (maps to Cursor agent CLI flags):
//   - "default":  default permissions (ask permission for tools)
//   - "force":    --force (auto-approve tools unless explicitly denied)
//   - "plan":     --mode plan (read-only analysis)
//   - "ask":      --mode ask (Q&A style, read-only)
type Agent struct {
	desktopDisabled  bool
	instructionsFile string
	workDir          string
	model            string
	mode             string
	cmd              string   // CLI binary name, default "agent"
	cliExtraArgs     []string // extra args from cmd after the binary name
	configEnv        []string // env vars from [projects.agent.options.env]
	providers        []core.ProviderConfig
	activeIdx        int
	sessionEnv       []string
	mu               sync.RWMutex
}

func New(opts map[string]any) (core.Agent, error) {
	workDir, _ := opts["work_dir"].(string)
	if workDir == "" {
		workDir = "."
	}
	instructionsFile, _ := opts["instructions_file"].(string)
	model, _ := opts["model"].(string)
	mode, _ := opts["mode"].(string)
	mode = normalizeMode(mode)
	cmd, extraArgs := core.ParseCmdOpts(opts, "agent")
	cmd, extraArgs = nativeCursorCommand(cmd, extraArgs)
	if _, err := exec.LookPath(cmd); err != nil {
		return nil, fmt.Errorf("cursor: %q CLI not found in PATH, install with: npm i -g @anthropic-ai/cursor-agent (or from Cursor IDE settings)", cmd)
	}

	desktop, _ := opts["desktop_sessions"].(bool)
	return &Agent{
		desktopDisabled:  opts["desktop_sessions"] != nil && !desktop,
		instructionsFile: instructionsFile,
		workDir:          workDir,
		model:            model,
		mode:             mode,
		cmd:              cmd,
		cliExtraArgs:     extraArgs,
		configEnv:        core.ParseConfigEnv(opts),
		activeIdx:        -1,
	}, nil
}

func normalizeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "force", "yolo", "auto":
		return "force"
	case "plan":
		return "plan"
	case "ask":
		return "ask"
	default:
		return "default"
	}
}

func (a *Agent) Name() string { return "cursor" }
func (a *Agent) ApplicationCommand() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]string{a.cmd}, a.cliExtraArgs...)
}

func (a *Agent) CLIBinaryName() string  { return "agent" }
func (a *Agent) CLIDisplayName() string { return "Cursor Agent" }

func (a *Agent) SetWorkDir(dir string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.workDir = dir
	slog.Info("cursor: work_dir changed", "work_dir", dir)
}

func (a *Agent) GetWorkDir() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.workDir
}

func (a *Agent) SetModel(model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.model = model
	slog.Info("cursor: model changed", "model", model)
}

func (a *Agent) GetModel() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return core.GetProviderModel(a.providers, a.activeIdx, a.model)
}

func (a *Agent) configuredModels() []core.ModelOption {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return core.GetProviderModels(a.providers, a.activeIdx)
}

func (a *Agent) AvailableModels(ctx context.Context) []core.ModelOption {
	if models := a.configuredModels(); len(models) > 0 {
		return models
	}
	a.mu.RLock()
	cmd := a.cmd
	args := append([]string(nil), a.cliExtraArgs...)
	extraEnv := a.providerEnvLocked()
	extraEnv = append(extraEnv, a.sessionEnv...)
	a.mu.RUnlock()

	if models := fetchModelsFromAgentCLI(ctx, cmd, extraEnv, args...); len(models) > 0 {
		return models
	}
	slog.Warn("cursor: model discovery failed; no model list is available")
	return nil
}

// fetchModelsFromAgentCLI runs `agent models` and parses the output.
// Output format: "model-id - Display Name  (current)" or "model-id - Display Name"
func fetchModelsFromAgentCLI(ctx context.Context, cmd string, extraEnv []string, args ...string) []core.ModelOption {
	c := exec.CommandContext(ctx, cmd, append(args, "models")...)
	c.Env = append(os.Environ(), extraEnv...)
	out, err := c.Output()
	if err != nil {
		slog.Debug("cursor: agent models failed", "error", err)
		return nil
	}

	var models []core.ModelOption
	seen := make(map[string]struct{})
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "Available models" || strings.HasPrefix(line, "Tip:") {
			continue
		}
		idx := strings.Index(line, " - ")
		if idx < 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		desc := strings.TrimSpace(line[idx+3:])
		if name == "" {
			continue
		}
		// Remove trailing markers like "(current)", "(default)"
		desc = strings.TrimSuffix(desc, " (current)")
		desc = strings.TrimSuffix(desc, " (default)")
		desc = strings.TrimSpace(desc)
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		models = append(models, core.ModelOption{Name: name, Desc: desc})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Name < models[j].Name })
	return models
}

func (a *Agent) SetSessionEnv(env []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessionEnv = env
}

func (a *Agent) StartSession(ctx context.Context, sessionID string) (core.AgentSession, error) {
	a.mu.RLock()
	model := a.model
	mode := a.mode
	cmd := a.cmd
	extraArgs := append([]string{}, a.cliExtraArgs...)
	workDir := a.workDir
	instructionsFile := a.instructionsFile
	extraEnv := append([]string(nil), a.configEnv...)
	extraEnv = append(extraEnv, a.providerEnvLocked()...)
	extraEnv = append(extraEnv, a.sessionEnv...)
	if a.activeIdx >= 0 && a.activeIdx < len(a.providers) {
		if m := a.providers[a.activeIdx].Model; m != "" {
			model = m
		}
	}
	a.mu.RUnlock()

	return newCursorSession(ctx, cmd, extraArgs, workDir, model, mode, sessionID, extraEnv, instructionsFile)
}

// ListSessions reads sessions from Cursor Agent CLI chat storage.
// The CLI may store chats under ~/.cursor/chats or ~/.config/Cursor/chats
// depending on XDG_CONFIG_HOME and platform; all known locations are scanned.
func (a *Agent) ListSessions(_ context.Context) ([]core.AgentSessionInfo, error) {
	workDir := a.GetWorkDir()
	return listCursorSessions(workDir)
}

func (a *Agent) DeleteSession(_ context.Context, sessionID string) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("cursor: cannot determine home dir: %w", err)
	}
	workDir := a.GetWorkDir()
	dir, err := findCursorSessionDir(homeDir, workDir, sessionID)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

func (a *Agent) GetSessionHistory(_ context.Context, sessionID string, limit int) ([]core.HistoryEntry, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("cursor: cannot determine home dir: %w", err)
	}
	dir, err := findCursorSessionDir(homeDir, a.GetWorkDir(), sessionID)
	if err != nil {
		return nil, fmt.Errorf("cursor: %w", err)
	}
	dbPath := filepath.Join(dir, "store.db")
	meta := readSessionMeta(dbPath)
	if meta.RootBlobID == "" {
		return nil, fmt.Errorf("cursor: session %s has no root blob", sessionID)
	}
	return readCursorSessionHistory(dbPath, meta.RootBlobID, limit)
}

var _ core.HistoryProvider = (*Agent)(nil)

func (a *Agent) Stop() error { return nil }

// ── SkillProvider implementation ──────────────────────────────

func (a *Agent) SkillDirs() []string {
	workDir := a.GetWorkDir()
	absDir, err := filepath.Abs(workDir)
	if err != nil {
		absDir = workDir
	}
	dirs := []string{
		filepath.Join(absDir, ".cursor", "skills"),
		filepath.Join(absDir, ".claude", "skills"),
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs,
			filepath.Join(home, ".cursor", "skills"),
			filepath.Join(home, ".claude", "skills"),
		)
	}
	return dirs
}

// ── MemoryFileProvider implementation ─────────────────────────

func (a *Agent) ProjectMemoryFile() string {
	workDir := a.GetWorkDir()
	absDir, err := filepath.Abs(workDir)
	if err != nil {
		absDir = workDir
	}
	return filepath.Join(absDir, "AGENTS.md")
}

func (a *Agent) GlobalMemoryFile() string { return "" }

var _ core.MemoryFileProvider = (*Agent)(nil)

// ── ContextCompressor implementation ──────────────────────────

func (a *Agent) CompressCommand() string { return "" }

// ── ModeSwitcher ────────────────────────────────────────────────

func (a *Agent) SetMode(mode string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.mode = normalizeMode(mode)
	slog.Info("cursor: mode changed", "mode", a.mode)
}

func (a *Agent) GetMode() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.mode
}

func (a *Agent) PermissionModes() []core.PermissionModeInfo {
	return []core.PermissionModeInfo{
		{Key: "default", Name: "Default", NameZh: "默认", Desc: "Trust workspace, ask before tool use", DescZh: "信任工作区，工具调用前询问"},
		{Key: "force", Name: "Force (YOLO)", NameZh: "强制执行", Desc: "Auto-approve all tool calls", DescZh: "自动批准所有工具调用"},
		{Key: "plan", Name: "Plan", NameZh: "规划模式", Desc: "Read-only analysis, no edits", DescZh: "只读分析，不做修改"},
		{Key: "ask", Name: "Ask", NameZh: "问答模式", Desc: "Q&A style, read-only", DescZh: "问答风格，只读"},
	}
}

// ── ProviderSwitcher ────────────────────────────────────────────

func (a *Agent) SetProviders(providers []core.ProviderConfig) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.providers = providers
}

func (a *Agent) SetActiveProvider(name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if name == "" {
		a.activeIdx = -1
		slog.Info("cursor: provider cleared")
		return true
	}
	for i, p := range a.providers {
		if p.Name == name {
			a.activeIdx = i
			slog.Info("cursor: provider switched", "provider", name)
			return true
		}
	}
	return false
}

func (a *Agent) GetActiveProvider() *core.ProviderConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.activeIdx < 0 || a.activeIdx >= len(a.providers) {
		return nil
	}
	p := a.providers[a.activeIdx]
	return &p
}

func (a *Agent) ListProviders() []core.ProviderConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	result := make([]core.ProviderConfig, len(a.providers))
	copy(result, a.providers)
	return result
}

func (a *Agent) providerEnvLocked() []string {
	if a.activeIdx < 0 || a.activeIdx >= len(a.providers) {
		return nil
	}
	p := a.providers[a.activeIdx]
	var env []string
	if p.APIKey != "" {
		env = append(env, "CURSOR_API_KEY="+p.APIKey)
	}
	for k, v := range p.Env {
		env = append(env, k+"="+v)
	}
	return env
}

// ── Session listing ─────────────────────────────────────────────

// workspaceHash returns the MD5 hash that Cursor uses to organize chats by workspace.
func workspaceHash(workDir string) string {
	abs, err := filepath.Abs(workDir)
	if err != nil {
		abs = workDir
	}
	h := md5.Sum([]byte(abs))
	return hex.EncodeToString(h[:])
}

// cursorChatsBaseDirs returns candidate Cursor Agent CLI chat roots, in priority order.
// When XDG_CONFIG_HOME is set the CLI stores under $XDG_CONFIG_HOME/Cursor/chats;
// otherwise it may use ~/.config/Cursor/chats or the legacy ~/.cursor/chats.
func cursorChatsBaseDirs(homeDir string) []string {
	var dirs []string
	seen := make(map[string]struct{})
	add := func(path string) {
		if path == "" {
			return
		}
		if _, ok := seen[path]; ok {
			return
		}
		seen[path] = struct{}{}
		dirs = append(dirs, path)
	}

	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		add(filepath.Join(xdg, "Cursor", "chats"))
	}
	add(filepath.Join(homeDir, ".config", "Cursor", "chats"))
	add(filepath.Join(homeDir, ".cursor", "chats"))
	return dirs
}

func workspaceChatsDirs(homeDir, workDir string) []string {
	hash := workspaceHash(workDir)
	var dirs []string
	for _, base := range cursorChatsBaseDirs(homeDir) {
		dir := filepath.Join(base, hash)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func findCursorSessionDir(homeDir, workDir, sessionID string) (string, error) {
	for _, chatsDir := range workspaceChatsDirs(homeDir, workDir) {
		dir := filepath.Join(chatsDir, sessionID)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir, nil
		}
	}
	return "", fmt.Errorf("session not found: %s", sessionID)
}

func listCursorSessions(workDir string) ([]core.AgentSessionInfo, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("cursor: cannot determine home dir: %w", err)
	}

	chatsDirs := workspaceChatsDirs(homeDir, workDir)
	if len(chatsDirs) == 0 {
		return nil, nil
	}

	byID := make(map[string]core.AgentSessionInfo)
	for _, chatsDir := range chatsDirs {
		entries, err := os.ReadDir(chatsDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("cursor: read chats dir %s: %w", chatsDir, err)
		}

		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			sessionID := entry.Name()
			dbPath := filepath.Join(chatsDir, sessionID, "store.db")
			if _, err := os.Stat(dbPath); err != nil {
				continue
			}

			info, err := entry.Info()
			if err != nil {
				continue
			}

			meta := readSessionMeta(dbPath)
			msgCount, firstUserMsg := countSessionMessages(dbPath, meta.RootBlobID)

			summary := cursorSessionSummary(meta.Name, firstUserMsg, sessionID)

			candidate := core.AgentSessionInfo{
				ID:           sessionID,
				Summary:      summary,
				MessageCount: msgCount,
				ModifiedAt:   info.ModTime(),
			}
			if existing, ok := byID[sessionID]; !ok || candidate.ModifiedAt.After(existing.ModifiedAt) {
				byID[sessionID] = candidate
			}
		}
	}

	sessions := make([]core.AgentSessionInfo, 0, len(byID))
	for _, s := range byID {
		sessions = append(sessions, s)
	}

	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].ModifiedAt.After(sessions[j].ModifiedAt)
	})

	return sessions, nil
}

// sessionMeta holds metadata extracted from a Cursor chat store.db.
type sessionMeta struct {
	AgentID    string
	Name       string
	Mode       string
	RootBlobID string
}

// Read the CLI store in-process so the desktop service needs no sqlite3 executable.
func readSessionMeta(dbPath string) sessionMeta {
	db, err := openCursorDB(dbPath)
	if err != nil {
		return sessionMeta{}
	}
	defer func() { _ = db.Close() }()
	var hexStr string
	if db.QueryRow("SELECT value FROM meta WHERE key='0' LIMIT 1").Scan(&hexStr) != nil {
		return sessionMeta{}
	}
	hexStr = strings.TrimSpace(hexStr)
	decoded, err := hex.DecodeString(hexStr)
	if err != nil {
		// Fallback: value might be raw JSON (not hex-encoded) in some versions
		decoded = []byte(hexStr)
	}

	var m struct {
		AgentID    string `json:"agentId"`
		Name       string `json:"name"`
		Mode       string `json:"mode"`
		RootBlobID string `json:"latestRootBlobId"`
	}
	if json.Unmarshal(decoded, &m) != nil {
		return sessionMeta{}
	}

	return sessionMeta{AgentID: m.AgentID, Name: m.Name, Mode: m.Mode, RootBlobID: m.RootBlobID}
}

var cursorUserQueryRE = regexp.MustCompile(`(?is)<user_query>\s*(.*?)\s*</user_query>`)

func cursorSessionSummary(metaName, firstUserMsg, sessionID string) string {
	summary := strings.TrimSpace(metaName)
	if summary == "" || strings.EqualFold(summary, "New Agent") {
		summary = strings.TrimSpace(firstUserMsg)
	}
	if summary == "" {
		if len(sessionID) > 12 {
			summary = sessionID[:12] + "..."
		} else {
			summary = sessionID
		}
	}
	if utf8.RuneCountInString(summary) > 60 {
		summary = string([]rune(summary)[:60]) + "..."
	}
	return summary
}

func cursorMessageContentText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if text, ok := m["text"].(string); ok && strings.TrimSpace(text) != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, " ")
	default:
		return ""
	}
}

func extractCursorUserSummary(content any) string {
	text := strings.TrimSpace(cursorMessageContentText(content))
	if text == "" {
		return ""
	}

	if m := cursorUserQueryRE.FindStringSubmatch(text); len(m) == 2 {
		if query := strings.TrimSpace(m[1]); query != "" {
			return query
		}
	}

	lower := strings.ToLower(text)
	if strings.HasPrefix(lower, "<user_info>") ||
		strings.HasPrefix(lower, "<open_and_recently_viewed_files>") ||
		strings.HasPrefix(lower, "<attached_files>") ||
		strings.HasPrefix(lower, "<agent_transcripts>") {
		return ""
	}

	if strings.HasPrefix(text, "<") {
		return ""
	}
	return text
}

// countSessionMessages reads the root blob from store.db and counts conversation
// messages. It also returns the first user message text as a summary fallback.
// The root blob uses a protobuf-like encoding where field 1 (tag 0x0a, length 0x20)
// entries are 32-byte SHA-256 references to child message blobs.
func countSessionMessages(dbPath, rootBlobID string) (int, string) {
	if rootBlobID == "" {
		return 0, ""
	}
	db, err := openCursorDB(dbPath)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = db.Close() }()
	var rootBytes []byte
	if db.QueryRow("SELECT substr(data,1,8192) FROM blobs WHERE id=? LIMIT 1", rootBlobID).Scan(&rootBytes) != nil {
		return 0, ""
	}
	childIDs := cursorChildBlobIDs(rootBytes)
	if len(childIDs) == 0 {
		return 0, ""
	}

	// Read the first few children to find the first real user message for summary,
	// and count roles to determine message count (excluding system).
	msgCount := 0
	var firstUserMsg string
	limit := len(childIDs)
	if limit > 80 {
		limit = 80
	}

	blobMap, err := readCursorBlobs(dbPath, childIDs[:limit])
	if err != nil {
		return len(childIDs) - 1, ""
	}
	roleCount := make(map[string]int)
	for _, cid := range childIDs[:limit] {
		raw, ok := blobMap[cid]
		if !ok || len(raw) == 0 {
			continue
		}
		var msg struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		}
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		roleCount[msg.Role]++
		if msg.Role == "user" && firstUserMsg == "" {
			if summary := extractCursorUserSummary(msg.Content); summary != "" {
				firstUserMsg = summary
			}
		}
	}

	msgCount = roleCount["user"] + roleCount["assistant"]
	if limit < len(childIDs) {
		// Extrapolate for remaining children
		total := len(childIDs)
		msgCount = msgCount * total / limit
	}

	return msgCount, firstUserMsg
}

const cursorHistoryReadBatch = 40

func readCursorSessionHistory(dbPath, rootBlobID string, limit int) ([]core.HistoryEntry, error) {

	if !isCursorBlobID(rootBlobID) {
		return nil, fmt.Errorf("cursor: invalid root blob id")
	}
	root, err := readCursorBlob(dbPath, rootBlobID)
	if err != nil {
		return nil, err
	}
	childIDs := cursorChildBlobIDs(root)
	if len(childIDs) == 0 {
		return nil, nil
	}

	target := len(childIDs)
	if limit > 0 && limit < target {
		target = limit
	}
	var newestFirst []core.HistoryEntry
	for end := len(childIDs); end > 0 && len(newestFirst) < target; {
		start := end - cursorHistoryReadBatch
		if start < 0 {
			start = 0
		}
		blobs, err := readCursorBlobs(dbPath, childIDs[start:end])
		if err != nil {
			return nil, err
		}
		for i := end - 1; i >= start; i-- {
			entry, ok := cursorHistoryEntry(blobs[childIDs[i]])
			if !ok {
				continue
			}
			newestFirst = append(newestFirst, entry)
			if len(newestFirst) == target {
				break
			}
		}
		end = start
	}
	for i, j := 0, len(newestFirst)-1; i < j; i, j = i+1, j-1 {
		newestFirst[i], newestFirst[j] = newestFirst[j], newestFirst[i]
	}
	return newestFirst, nil
}

func cursorChildBlobIDs(root []byte) []string {
	var ids []string
	for i := 0; i+33 < len(root) && root[i] == 0x0a && root[i+1] == 0x20; i += 34 {
		ids = append(ids, hex.EncodeToString(root[i+2:i+34]))
	}
	return ids
}

func cursorHistoryEntry(raw []byte) (core.HistoryEntry, bool) {
	if len(raw) == 0 {
		return core.HistoryEntry{}, false
	}
	var msg struct {
		Role      string          `json:"role"`
		Content   any             `json:"content"`
		CreatedAt json.RawMessage `json:"createdAt"`
		Timestamp json.RawMessage `json:"timestamp"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return core.HistoryEntry{}, false
	}
	role := strings.ToLower(strings.TrimSpace(msg.Role))
	var text string
	switch role {
	case "user":
		text = extractCursorUserSummary(msg.Content)
	case "assistant":
		text = strings.TrimSpace(cursorMessageContentText(msg.Content))
	default:
		return core.HistoryEntry{}, false
	}
	if text == "" {
		return core.HistoryEntry{}, false
	}
	return core.HistoryEntry{
		Role:      role,
		Content:   text,
		Timestamp: cursorBlobTime(msg.CreatedAt, msg.Timestamp),
	}, true
}

func cursorBlobTime(fields ...json.RawMessage) time.Time {
	for _, raw := range fields {
		raw = json.RawMessage(strings.TrimSpace(string(raw)))
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) == nil {
			if ts, err := time.Parse(time.RFC3339Nano, text); err == nil {
				return ts.Local()
			}
			continue
		}
		var n float64
		if json.Unmarshal(raw, &n) != nil || n <= 0 {
			continue
		}
		sec := int64(n)
		if sec > 1_000_000_000_000 {
			return time.UnixMilli(sec).Local()
		}
		return time.Unix(sec, 0).Local()
	}
	return time.Time{}
}

func isCursorBlobID(id string) bool {
	if id == "" || len(id)%2 != 0 {
		return false
	}
	for _, c := range id {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

func readCursorBlob(dbPath, id string) ([]byte, error) {
	blobs, err := readCursorBlobs(dbPath, []string{id})
	if err != nil {
		return nil, err
	}
	raw, ok := blobs[strings.ToLower(id)]
	if !ok {
		raw, ok = blobs[id]
	}
	if !ok {
		return nil, fmt.Errorf("cursor: blob %s not found", id)
	}
	return raw, nil
}

func readCursorBlobs(dbPath string, ids []string) (map[string][]byte, error) {
	blobs := make(map[string][]byte, len(ids))
	if len(ids) == 0 {
		return blobs, nil
	}
	db, err := openCursorDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	args := make([]any, len(ids))
	for i, id := range ids {
		if !isCursorBlobID(id) {
			return nil, fmt.Errorf("cursor: invalid blob id")
		}
		args[i] = id
	}
	rows, err := db.Query("SELECT id,data FROM blobs WHERE id IN (?"+strings.Repeat(",?", len(ids)-1)+")", args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		blobs[strings.ToLower(id)] = data
	}
	return blobs, rows.Err()
}
