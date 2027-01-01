package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The proof, legacy gateway cookies and device key never reach the browser.
type npcBindingFlow struct {
	host, account, proof string
	owner                [32]byte
	expires              time.Time
	direct               bool
	confirm              string
	client               *http.Client
}

var bindingPhone = regexp.MustCompile(`^(1[3-9][0-9]{9}|\+[1-9][0-9]{7,14})$`)
var bindingCode = regexp.MustCompile(`^[0-9]{6}$`)
var bindingDevice = regexp.MustCompile(`^[a-f0-9]{48}\.[a-f0-9]{48}$`)

func validBindingIdentity(account string) bool {
	if bindingPhone.MatchString(account) {
		return true
	}
	a, err := mail.ParseAddress(account)
	return len(account) <= 254 && err == nil && a.Address == account && strings.Contains(account, "@")
}

func (f *npcBindingFlow) post(ctx context.Context, path string, data map[string]string, result any) int {
	payload, _ := json.Marshal(data)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+f.host+path, bytes.NewReader(payload))
	if err != nil {
		return 400
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := f.client.Do(req)
	if err != nil {
		return 502
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case 429:
		return 429
	case 403, 400:
		return 403
	case 200:
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(result) == nil {
			return 0
		}
	}
	return 502
}

func (f *npcBindingFlow) send(ctx context.Context) int {
	if f.confirm != "" {
		var sent bool
		if status := f.post(ctx, "/confirm-code", map[string]string{"action": "/pair"}, &sent); status != 0 {
			return status
		}
		if !sent {
			return 502
		}
	} else {
		var response json.RawMessage
		if status := f.post(ctx, "/code", map[string]string{"account": f.account, "action": "npc-bind", "proof": f.proof}, &response); status != 0 {
			return status
		}
		if string(response) != "true" {
			var reply struct{ Binding bool }
			if json.Unmarshal(response, &reply) != nil || !reply.Binding {
				return 502
			}
			f.direct = true
		}
	}
	f.expires = time.Now().Add(5 * time.Minute)
	return 0
}

func (f *npcBindingFlow) login(ctx context.Context, code string) (string, int) {
	body := map[string]string{"account": f.account, "code": code}
	var device struct{ Key string }
	if f.direct {
		body["proof"] = f.proof
		if status := f.post(ctx, "/bind-login", body, &device); status != 0 {
			return "", status
		}
	} else if f.confirm == "" {
		// Older gateways require a second OTP before they issue a pairing ticket.
		var account struct{ ID, Phone, Email string }
		if status := f.post(ctx, "/login", body, &account); status != 0 {
			return "", status
		}
		if account.ID == "" || (account.Phone == "" && account.Email == "") {
			return "", 502
		}
		f.confirm = "email"
		if account.Phone != "" {
			f.confirm = "phone"
		}
		return "", f.send(ctx)
	} else {
		var pair struct{ Code string }
		if status := f.post(ctx, "/pair", map[string]string{"proof": code}, &pair); status != 0 {
			return "", status
		}
		if len(pair.Code) != 16 {
			return "", 502
		}
		body["code"] = pair.Code
		if status := f.post(ctx, "/claim", body, &device); status != 0 {
			return "", status
		}
	}
	if !bindingDevice.MatchString(device.Key) {
		return "", 502
	}
	return device.Key, 0
}

// Only an authenticated management session may replace the device binding.
func (m *ManagementServer) npcBinding(w http.ResponseWriter, r *http.Request) {
	if !m.npcAvailable(w) {
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		mgmtError(w, 400, "invalid request")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) || (u.Scheme != "https" && u.Scheme != "http") {
			mgmtError(w, 403, "invalid origin")
			return
		}
	}
	var in struct {
		Host    string `json:"account_host"`
		Account string `json:"account"`
		Code    string `json:"code"`
		Enabled *bool  `json:"enabled"`
		Confirm bool   `json:"confirm"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		mgmtError(w, 400, "invalid request")
		return
	}
	login := r.URL.Path == "/api/v1/npc/login"
	in.Host = strings.ToLower(strings.TrimSpace(in.Host))
	in.Account = strings.ToLower(strings.TrimSpace(in.Account))
	if !validNPCAddress(in.Host+":443") || !validBindingIdentity(in.Account) || (login && (!bindingCode.MatchString(in.Code) || in.Enabled == nil)) || (!login && (in.Code != "" || in.Enabled != nil)) {
		mgmtError(w, 400, "invalid login parameters")
		return
	}
	npc := m.npc
	if npc.startBlock != nil {
		mgmtError(w, 409, "account mode unavailable")
		return
	}
	if !npc.bindingMu.TryLock() {
		mgmtError(w, 429, "busy")
		return
	}
	defer npc.bindingMu.Unlock()
	owner := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	f := npc.binding
	if !login && !in.Confirm {
		jar, _ := cookiejar.New(nil)
		f = &npcBindingFlow{host: in.Host, account: in.Account, proof: rand.Text(), owner: owner,
			client: &http.Client{Transport: npc.bindTransport, Jar: jar, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	} else if f == nil || f.owner != owner || f.host != in.Host || f.account != in.Account || !time.Now().Before(f.expires) || in.Confirm != (f.confirm != "") {
		mgmtError(w, 410, "request a new code")
		return
	}
	var device string
	var status int
	if login {
		device, status = f.login(r.Context(), in.Code)
	} else {
		status = f.send(r.Context())
	}
	if status != 0 {
		if login && !in.Confirm && f.confirm != "" {
			npc.binding = nil
			mgmtError(w, 410, "confirmation unavailable")
			return
		}
		mgmtError(w, status, "gateway verification failed")
		return
	}
	if device == "" {
		npc.binding = f
		mgmtJSON(w, 200, map[string]string{"confirm": f.confirm})
		return
	}
	npc.binding = nil
	if !m.authenticate(r) {
		mgmtError(w, 401, "session expired")
		return
	}
	account := true
	saved, err := npc.Update(NPCSettingsUpdate{Account: &account, AccountHost: in.Host, device: device, Enabled: *in.Enabled})
	if err != nil {
		writeNPCResult(w, saved, err)
		return
	}
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "+localConsolePrefix) {
		// A local launcher session survives account changes. Do not mint a portable account session.
		mgmtJSON(w, 200, map[string]any{"local": true, "status": saved})
		return
	}
	session := npc.issueConsoleSession(npcSettings{AccountHost: in.Host, Device: device})
	if session == "" {
		mgmtError(w, 403, "session unavailable")
		return
	}
	mgmtJSON(w, 200, map[string]any{"session": session, "status": saved})
}
