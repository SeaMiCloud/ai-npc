package core

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// NPCSettingsFilename stores the settings for the built-in NPS client.
const NPCSettingsFilename = "npc-settings.json"

var (
	errNPCSave        = errors.New("could not save NPC settings")
	errNPCClosed      = errors.New("NPC manager is shutting down")
	errNPCLocalOnly   = errors.New("NPC cannot be enabled in LocalOnly mode")
	errNPCLegacyOwner = errors.New("NPC is owned by the legacy launcher; restart the launcher with managed NPC settings to enable it")
)

type npcSettings struct {
	AccountHost string `json:"account_host,omitempty"`
	Account     bool   `json:"account,omitempty"`
	Device      string `json:"device,omitempty"`
	Enabled     bool   `json:"enabled"`
	ServerAddr  string `json:"server_addr"`
	Transport   string `json:"transport"`
	VKey        string `json:"vkey"`
}

type NPCSettingsUpdate struct {
	AccountHost string
	Account     *bool
	device      string
	Enabled     bool    `json:"enabled"`
	ServerAddr  string  `json:"server_addr"`
	Transport   string  `json:"transport"`
	VKey        *string `json:"vkey"`
}

// NPCStatus is the only representation of NPC settings exposed to the API.
type NPCStatus struct {
	AccountHost         string `json:"account_host"`
	Account             bool   `json:"account"`
	Paired              bool   `json:"paired"`
	ReceivedBytes       uint64 `json:"received_bytes"`
	SentBytes           uint64 `json:"sent_bytes"`
	Enabled             bool   `json:"enabled"`
	Configured          bool   `json:"configured"`
	Running             bool   `json:"running"`
	ServerAddr          string `json:"server_addr"`
	Transport           string `json:"transport"`
	VKeySet             bool   `json:"vkey_set"`
	State               string `json:"state"`
	ExecutableAvailable bool   `json:"executable_available"` // Legacy API field.
	LastError           string `json:"last_error"`
	LocalServicePort    int    `json:"local_service_port"`
}

type npcConnectionState struct {
	state, lastError string
}

type npcWorker struct {
	settings npcSettings
	cancel   context.CancelFunc
	done     chan struct{}
	status   atomic.Pointer[npcConnectionState]
}

type NPCClient func(ctx context.Context, server, key, transport string, port int, report func(state, lastError string))

// NPCManager owns the in-process tunnel and persists its settings.
type NPCManager struct {
	bindingMu        sync.Mutex
	binding          *npcBindingFlow
	bindTransport    http.RoundTripper
	mu               sync.Mutex
	path             string
	settings         npcSettings
	worker           *npcWorker
	lastErr          string
	closed           bool
	startBlock       error
	run              NPCClient
	traffic          func() (uint64, uint64)
	consoleSessions  map[string]time.Time
	gatewaySessions  map[string]time.Time
	consoleSlots     chan struct{}
	localServicePort int
}

func NewNPCManager(configPath string, port int, run NPCClient) *NPCManager {
	m := &NPCManager{
		path:             filepath.Join(filepath.Dir(configPath), NPCSettingsFilename),
		settings:         npcSettings{Account: true, Transport: "tcp"},
		run:              run,
		consoleSlots:     make(chan struct{}, 8),
		localServicePort: port,
	}
	if os.Getenv("AI_CONNECT_NPC_LOCAL_ONLY") == "1" {
		m.startBlock = errNPCLocalOnly
	} else if os.Getenv("AI_CONNECT_NPC_LEGACY") == "1" {
		m.startBlock = errNPCLegacyOwner
	}
	if data, err := os.ReadFile(m.path); err == nil {
		var saved npcSettings
		if json.Unmarshal(data, &saved) != nil || validateNPCSettings(saved) != nil {
			m.lastErr = "invalid saved NPC settings"
		} else {
			m.settings = saved
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		m.lastErr = "could not read NPC settings"
	}
	return m
}

func validNPCAddress(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || port == "" {
		return false
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	// Accept DNS names (including single-label local names), but no schemes,
	// paths, multiple profiles, flags, whitespace or bracketed non-IP hosts.
	if strings.HasPrefix(addr, "[") || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func validateNPCSettings(s npcSettings) error {
	if s.AccountHost != "" && !validNPCAddress(s.AccountHost+":443") {
		return errors.New("invalid account host")
	}
	if s.Transport != "tcp" && s.Transport != "kcp" {
		return errors.New("transport must be tcp or kcp")
	}
	if s.ServerAddr != "" && !validNPCAddress(s.ServerAddr) {
		return errors.New("server_addr must be a valid host:port")
	}
	// Keep existing configurations limited to one NPS client key.
	if len(s.VKey) > 512 {
		return errors.New("invalid vkey")
	}
	for _, c := range s.VKey {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_.+/=", c)) {
			return errors.New("invalid vkey")
		}
	}
	if s.Enabled && s.Account && s.Device == "" {
		return errors.New("pairing required")
	}
	if s.Enabled && !s.Account && (s.ServerAddr == "" || s.VKey == "") {
		return errors.New("NPC server address and vkey are required to enable the tunnel")
	}
	return nil
}

func (m *NPCManager) persistLocked(s npcSettings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return errNPCSave
	}
	// Keep the temporary secret file in the config directory, with private
	// permissions, and replace the previous version only after a full write.
	f, err := os.CreateTemp(filepath.Dir(m.path), ".npc-settings-*")
	if err != nil {
		return errNPCSave
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), m.path)
	}
	if err != nil {
		return errNPCSave
	}
	if s.Account != m.settings.Account || s.Device != m.settings.Device || s.accountHost() != m.settings.accountHost() {
		m.consoleSessions = nil
		m.gatewaySessions = nil
	}
	m.settings = s
	return nil
}

func (m *NPCManager) refreshLocked() {
	if m.worker == nil {
		return
	}
	select {
	case <-m.worker.done:
		m.lastErr = "NPC tunnel stopped"
		m.worker = nil
	default:
	}
}

func (m *NPCManager) SetTrafficSource(read func() (uint64, uint64)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.traffic = read
}

func (m *NPCManager) statusLocked() NPCStatus {
	m.refreshLocked()
	status := NPCStatus{
		AccountHost: m.settings.accountHost(),
		Account:     m.settings.Account, Paired: m.settings.Device != "",
		Enabled: m.settings.Enabled, Configured: m.settings.ServerAddr != "" && m.settings.VKey != "",
		Running: m.worker != nil, ServerAddr: m.settings.ServerAddr, Transport: m.settings.Transport,
		VKeySet: m.settings.VKey != "", ExecutableAvailable: m.run != nil, State: "stopped", LastError: m.lastErr,
		LocalServicePort: m.localServicePort,
	}
	if m.traffic != nil {
		status.ReceivedBytes, status.SentBytes = m.traffic()
	}
	if status.Account {
		status.Configured = status.Paired
	}
	if m.worker != nil {
		current := m.worker.status.Load()
		status.State = current.state
		status.LastError = current.lastError
	}
	if m.startBlock != nil {
		status.LastError = m.startBlock.Error()
	}
	return status
}

func (m *NPCManager) Status() NPCStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

func (m *NPCManager) startLocked() {
	m.refreshLocked()
	if m.worker != nil || m.closed || m.startBlock != nil || !m.settings.Enabled {
		return
	}
	if m.run == nil || m.localServicePort < 1 || m.localServicePort > 65535 {
		m.lastErr = "NPC needs a configured local management listener"
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	worker := &npcWorker{settings: m.settings, cancel: cancel, done: make(chan struct{})}
	worker.status.Store(&npcConnectionState{state: "connecting"})
	m.worker = worker
	go func() {
		defer close(worker.done)
		s := worker.settings
		if s.Account {
			s.ServerAddr, s.VKey, s.Transport = s.accountHost(), s.Device, "account"
		}
		m.run(ctx, s.ServerAddr, s.VKey, s.Transport, m.localServicePort, func(state, lastError string) {
			worker.status.Store(&npcConnectionState{state: state, lastError: lastError})
		})
	}()
}

func (m *NPCManager) stopLocked() {
	if m.worker != nil {
		m.worker.cancel()
		<-m.worker.done
		m.worker = nil
	}
}

func (m *NPCManager) applyLocked(s npcSettings) (NPCStatus, error) {
	if m.closed {
		return m.statusLocked(), errNPCClosed
	}
	if s.Enabled && m.startBlock != nil {
		return m.statusLocked(), m.startBlock
	}
	if err := validateNPCSettings(s); err != nil {
		return m.statusLocked(), err
	}
	if err := m.persistLocked(s); err != nil {
		return m.statusLocked(), err
	}
	m.refreshLocked()
	if m.worker != nil && (!s.Enabled || m.worker.settings != s) {
		m.stopLocked()
	}
	m.lastErr = ""
	if s.Enabled {
		m.startLocked()
	}
	return m.statusLocked(), nil
}

func (s npcSettings) accountHost() string {
	if s.AccountHost != "" {
		return s.AccountHost
	}
	return accountHost
}

func (m *NPCManager) Update(u NPCSettingsUpdate) (NPCStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.settings
	s.Enabled = u.Enabled
	// Before account mode, bridge clients sent only server_addr and transport.
	if u.Account != nil {
		s.Account = *u.Account
	} else if u.ServerAddr != "" || u.VKey != nil {
		s.Account = false
	}
	if s.Account {
		if u.VKey != nil {
			return m.statusLocked(), errors.New("vkey requires bridge mode")
		}
	} else {
		if u.device != "" || u.AccountHost != "" && u.AccountHost != s.accountHost() {
			return m.statusLocked(), errors.New("pairing requires registration mode")
		}
		s.ServerAddr, s.Transport = u.ServerAddr, u.Transport
	}
	if u.AccountHost != "" && u.AccountHost != s.accountHost() {
		if s.Device != "" && u.device == "" {
			return m.statusLocked(), errors.New("pair again to change account host")
		}
		s.AccountHost = u.AccountHost
	}
	if u.device != "" {
		s.Device = u.device
	}
	if u.VKey != nil {
		s.VKey = *u.VKey
	}
	return m.applyLocked(s)
}

func (m *NPCManager) SetEnabled(enabled bool) (NPCStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.settings
	s.Enabled = enabled
	return m.applyLocked(s)
}

// StartSaved starts an enabled saved configuration on service startup.
func (m *NPCManager) StartSaved() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.startLocked()
}

// Close stops the tunnel and preserves desired state on disk.
func (m *NPCManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.stopLocked()
}
