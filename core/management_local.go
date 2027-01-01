package core

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const localConsolePrefix = "npc-local-"
const ticketLife = time.Minute
const localSessionLife = 12 * time.Hour

// These grants live on the management server, independent of the tunnel and its owner.
type localConsole struct {
	mu       sync.Mutex
	tickets  map[string]time.Time
	sessions map[string]time.Time
}

func (l *localConsole) issue(ticket bool) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	grants, ttl, prefix := &l.sessions, localSessionLife, localConsolePrefix
	if ticket {
		grants, ttl, prefix = &l.tickets, ticketLife, ""
	}
	if *grants == nil {
		*grants = make(map[string]time.Time)
	}
	now := time.Now()
	for k, until := range *grants {
		if !now.Before(until) {
			delete(*grants, k)
		}
	}
	if len(*grants) >= 64 {
		return ""
	}
	key := prefix + rand.Text()
	(*grants)[key] = now.Add(ttl)
	return key
}

func (l *localConsole) consume(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	until := l.tickets[key]
	delete(l.tickets, key)
	return time.Now().Before(until)
}

func (l *localConsole) valid(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !time.Now().Before(l.sessions[key]) {
		delete(l.sessions, key)
		return false
	}
	return true
}

func (l *localConsole) revoke(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.sessions, key)
}

func (l *localConsole) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sessions = nil
	l.tickets = nil
}

func localOrigin(port int) string { return fmt.Sprintf("http://127.0.0.1:%d", port) }

// A tunnel can also have a loopback peer. Never trust the peer address alone.
func (m *ManagementServer) directConsole(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || peer != "127.0.0.1" || m.token == "" || "http://"+r.Host != localOrigin(m.port) {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" && o != localOrigin(m.port) {
		return false
	}
	for name := range r.Header {
		name = strings.ToLower(name)
		if name == "forwarded" || name == "x-real-ip" || strings.HasPrefix(name, "x-forwarded-") {
			return false
		}
	}
	return true
}

var launchID = regexp.MustCompile(`^[A-Z2-7]{26,64}$`)

func proofFile(id string) (string, error) {
	if !launchID.MatchString(id) {
		return "", errors.New("invalid launch ID")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "AI-NPC", "launch-"+id), nil
}

// The private file proves the launcher runs under the same OS user and has
// the matching configuration. Neither its content nor the static token is sent.
func launchProof(id, token string) []byte {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("ai-npc/local-launch/" + id))
	return mac.Sum(nil)
}

func createLaunchProof(id, token string) (string, error) {
	path, err := proofFile(id)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(launchProof(id, token))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func consumeLaunchProof(id, token string) bool {
	path, err := proofFile(id)
	if err != nil {
		return false
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != sha256.Size || time.Since(fi.ModTime()) > ticketLife {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && hmac.Equal(data, launchProof(id, token)) && os.Remove(path) == nil
}

// LocalConsoleURL is only called by the native launcher. The fragment is
// removed by the SPA before mounting and is never sent in the page request.
func LocalConsoleURL(ctx context.Context, port int, token string) (string, error) {
	if token == "" || port < 1 || port > 65535 {
		return "", errors.New("invalid local console configuration")
	}
	id := rand.Text()
	path, err := createLaunchProof(id, token)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(path) }()
	origin := localOrigin(port)
	body, _ := json.Marshal(map[string]string{"id": id})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/v1/auth/local/prepare", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	var response struct {
		OK   bool
		Data struct{ Ticket string }
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&response) != nil || !response.OK || !launchID.MatchString(response.Data.Ticket) {
		return "", errors.New("local authorization unavailable, check the running instance and configuration")
	}
	return origin + "/chat#npc-local=" + response.Data.Ticket, nil
}

func (m *ManagementServer) localLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	denied := func() { mgmtError(w, 403, "local authorization unavailable") }
	if !m.directConsole(r) || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
		denied()
		return
	}
	var in struct{ ID, Ticket string }
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		denied()
		return
	}
	prepare := r.URL.Path == "/api/v1/auth/local/prepare"
	field := "session"
	if prepare {
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || in.Ticket != "" || !consumeLaunchProof(in.ID, m.token) {
			denied()
			return
		}
		field = "ticket"
	} else if r.Header.Get("Origin") != localOrigin(m.port) || in.ID != "" || !m.local.consume(in.Ticket) {
		denied()
		return
	}
	key := m.local.issue(prepare)
	if key == "" {
		mgmtError(w, 429, "too many local sessions")
		return
	}
	mgmtJSON(w, 200, map[string]string{field: key})
}
