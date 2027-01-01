package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/gorilla/websocket"
)

func (a *Agent) DesktopApplicationEndpoint() string {
	return a.appServerConnectURL
}

func validateAppServerConnectURL(endpoint string) error {
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Port() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("codex: app_server_connect_url requires a loopback WebSocket URL with an explicit port")
	}
	if port, err := strconv.ParseUint(parsed.Port(), 10, 16); err != nil || port == 0 {
		return fmt.Errorf("codex: app_server_connect_url has an invalid port")
	}
	if ip := net.ParseIP(parsed.Hostname()); !strings.EqualFold(parsed.Hostname(), "localhost") && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("codex: app_server_connect_url must point to the local loopback interface")
	}
	return nil
}

// appServerWebSocket converts WebSocket text messages to the JSON-lines transport.
type appServerWebSocket struct {
	*websocket.Conn
	pending bytes.Reader
}

func (ws *appServerWebSocket) Read(p []byte) (int, error) {
	for ws.pending.Len() == 0 {
		kind, data, err := ws.ReadMessage()
		if err != nil {
			return 0, err
		}
		if kind != websocket.TextMessage {
			return 0, fmt.Errorf("codex app-server sent an unsupported WebSocket message")
		}
		// Compact frames so pretty-printed JSON remains one JSON-lines record.
		var line bytes.Buffer
		if err := json.Compact(&line, data); err != nil {
			return 0, err
		}
		line.WriteByte('\n')
		ws.pending.Reset(line.Bytes())
	}
	return ws.pending.Read(p)
}

func (ws *appServerWebSocket) Write(p []byte) (int, error) {
	if err := ws.WriteMessage(websocket.TextMessage, bytes.TrimSpace(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

type sharedAppServerSession struct {
	*appServerSession
	projectID string // set by the engine before the session is used
	assign    sync.Once
}

func connectSharedAppServer(ctx context.Context, endpoint, threadID string) (*sharedAppServerSession, error) {
	s, err := openSharedAppServer(ctx, endpoint, threadID)
	if err != nil {
		return nil, err
	}
	if err := s.attachThread(threadID); err != nil {
		_ = s.Close()
		return nil, err
	}
	return &sharedAppServerSession{appServerSession: s}, nil
}

func (s *sharedAppServerSession) SetExternalProjectID(id string) { s.projectID = id }

func (s *sharedAppServerSession) Send(prompt, messageID string, images []core.ImageAttachment, files []core.FileAttachment) error {
	if err := s.appServerSession.Send(prompt, messageID, images, files); err != nil {
		return err
	}
	if s.projectID != "" {
		s.assign.Do(func() { go s.assignProjectAfterIndexing(s.CurrentSessionID()) })
	}
	return nil
}

func (s *sharedAppServerSession) assignProjectAfterIndexing(threadID string) {
	// Codex records empty threads in rollout files, but the project assignment
	// is only saved in the index once the first message has been recorded.
	timeout, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	params := map[string]any{"includedThreadIds": []string{threadID}, "modelProviders": []string{}, "archived": false}
	for {
		var page struct {
			Data []sharedThread `json:"data"`
		}
		if err := s.requestWithTimeout("thread/list", params, &page, time.Second); err == nil && len(page.Data) == 1 && page.Data[0].ID == threadID {
			// An existing assignment can reflect a move performed on the desktop.
			if page.Data[0].ProjectID != "" {
				return
			}
			if err := s.requestWithTimeout("thread/metadata/update", map[string]string{"threadId": threadID, "projectId": s.projectID}, nil, time.Second); err == nil {
				return
			}
		}
		select {
		case <-timeout.Done():
			slog.Warn("codex: could not save shared project assignment", "thread_id", threadID)
			return
		case <-ticker.C:
		}
	}
}

func openSharedAppServer(ctx context.Context, endpoint, threadID string) (*appServerSession, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, response, err := dialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		if response != nil {
			response.Body.Close()
		}
		return nil, fmt.Errorf("codex: connect to shared app-server: %w", err)
	}
	conn.SetReadLimit(maxCodexJSONLLineSize)
	transport := &appServerWebSocket{Conn: conn}
	sessionCtx, cancel := context.WithCancel(ctx)
	s := &appServerSession{
		shared: true, stdin: transport, ctx: sessionCtx, cancel: cancel,
		events: make(chan core.Event, 128), pending: make(map[int64]chan rpcResponseEnvelope),
		pendingApprovals: make(map[string]chan core.PermissionResult), preambleSent: true,
	}
	s.threadID.Store(threadID)
	s.alive.Store(true)
	context.AfterFunc(sessionCtx, func() { _ = conn.Close() })
	s.wg.Add(1)
	go s.readLoop(transport)
	if err := s.initialize(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *appServerSession) attachThread(threadID string) error {
	var result struct {
		Cwd             string  `json:"cwd"`
		Model           string  `json:"model"`
		ReasoningEffort *string `json:"reasoningEffort"`
		Thread          struct {
			ID    string `json:"id"`
			Turns []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"turns"`
		} `json:"thread"`
	}
	s.stateMu.Lock()
	revision := s.turnRevision
	s.stateMu.Unlock()
	if err := s.request("thread/resume", map[string]any{"threadId": threadID,
		"initialTurnsPage": map[string]any{"limit": 4, "itemsView": "notLoaded"},
	}, &result); err != nil {
		return fmt.Errorf("codex: attach to shared thread: %w", err)
	}
	if result.Thread.ID != threadID {
		return fmt.Errorf("codex: shared app-server returned an unexpected thread")
	}
	s.applyThreadRuntimeState(result.Cwd, result.Model, result.ReasoningEffort)
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.turnRevision == revision {
		for _, turn := range result.Thread.Turns {
			if turn.Status == "inProgress" {
				s.currentTurn = turn.ID
			}
		}
	}
	return nil
}

func (s *sharedAppServerSession) CancelTurn() error {
	s.stateMu.Lock()
	turnID := s.currentTurn
	s.stateMu.Unlock()
	if turnID == "" {
		return nil
	}
	return s.request("turn/interrupt", map[string]any{"threadId": s.CurrentSessionID(), "turnId": turnID}, nil)
}

var _ io.ReadWriteCloser = (*appServerWebSocket)(nil)
var _ core.AgentSessionCanceller = (*sharedAppServerSession)(nil)
var _ core.ExternalProjectAssigner = (*sharedAppServerSession)(nil)
