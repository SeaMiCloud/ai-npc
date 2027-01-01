package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

func (m *ManagementServer) SetNPCManager(manager *NPCManager) { m.npc = manager }

func (m *ManagementServer) npcAvailable(w http.ResponseWriter) bool {
	// NPC can open an external tunnel and stores a credential. Require a
	// management token even for deployments that allow anonymous other APIs.
	if m.token == "" {
		mgmtError(w, http.StatusUnauthorized, "NPC management requires a management token")
		return false
	}
	if m.npc == nil {
		mgmtError(w, http.StatusServiceUnavailable, "NPC management not available")
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	return true
}

func (m *ManagementServer) handleNPC(w http.ResponseWriter, r *http.Request) {
	if !m.npcAvailable(w) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		mgmtJSON(w, http.StatusOK, m.npc.Status())
	case http.MethodPut:
		var u struct {
			AccountHost string  `json:"account_host"`
			Account     *bool   `json:"account"`
			Phone       string  `json:"phone"`
			Identity    string  `json:"identity"`
			Code        string  `json:"code"`
			Enabled     *bool   `json:"enabled"`
			ServerAddr  *string `json:"server_addr"`
			Transport   *string `json:"transport"`
			VKey        *string `json:"vkey"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if dec.Decode(&u) != nil || dec.Decode(new(any)) != io.EOF || u.Enabled == nil {
			mgmtError(w, http.StatusBadRequest, "invalid NPC settings request")
			return
		}
		registration := u.Account != nil && *u.Account
		if registration {
			if u.VKey != nil {
				mgmtError(w, 400, "vkey requires bridge mode")
				return
			}
			// Ignore stale bridge fields from older web clients.
			u.ServerAddr, u.Transport = new(string), new(string)
		} else if u.ServerAddr == nil || u.Transport == nil || u.AccountHost != "" {
			mgmtError(w, 400, "invalid bridge settings")
			return
		}
		if u.Identity == "" {
			u.Identity = u.Phone
		} else if u.Phone != "" {
			mgmtError(w, 400, "ambiguous account")
			return
		}
		u.Identity = strings.TrimSpace(u.Identity)
		u.Code = strings.TrimSpace(u.Code)
		u.AccountHost = strings.ToLower(strings.TrimSpace(u.AccountHost))
		if registration && u.AccountHost == "" {
			u.AccountHost = m.npc.Status().AccountHost
		}
		if registration && !validNPCAddress(u.AccountHost+":443") {
			mgmtError(w, 400, "invalid account host")
			return
		}
		var device string
		if u.Identity != "" || u.Code != "" {
			if !registration || u.Identity == "" || u.Code == "" || m.npc.startBlock != nil {
				mgmtError(w, 400, "invalid pairing request")
				return
			}
			var err error
			device, err = claimDevice(r, u.AccountHost, u.Identity, u.Code)
			if err != nil {
				mgmtError(w, 400, "pairing failed")
				return
			}
		}
		status, err := m.npc.Update(NPCSettingsUpdate{
			AccountHost: u.AccountHost, Account: u.Account, device: device,
			Enabled: *u.Enabled, ServerAddr: *u.ServerAddr, Transport: *u.Transport, VKey: u.VKey,
		})
		writeNPCResult(w, status, err)
	default:
		mgmtError(w, http.StatusMethodNotAllowed, "GET or PUT only")
	}
}

const accountHost = "aic.seami.cloud"

func claimDevice(r *http.Request, accountHost, identity, code string) (string, error) {
	body, _ := json.Marshal(map[string]string{"account": strings.TrimSpace(identity), "code": strings.TrimSpace(code)})
	req, err := http.NewRequestWithContext(r.Context(), "POST", "https://"+accountHost+"/claim", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	var result struct{ Key string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&result) != nil || len(result.Key) != 97 {
		return "", errors.New("invalid pairing response")
	}
	return result.Key, nil
}

func (m *ManagementServer) handleNPCStart(w http.ResponseWriter, r *http.Request) {
	m.handleNPCEnabled(w, r, true)
}

func (m *ManagementServer) handleNPCStop(w http.ResponseWriter, r *http.Request) {
	m.handleNPCEnabled(w, r, false)
}

func (m *ManagementServer) handleNPCEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	if !m.npcAvailable(w) {
		return
	}
	if r.Method != http.MethodPost {
		mgmtError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	status, err := m.npc.SetEnabled(enabled)
	writeNPCResult(w, status, err)
}

func writeNPCResult(w http.ResponseWriter, status NPCStatus, err error) {
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, errNPCSave) {
			code = http.StatusInternalServerError
		} else if errors.Is(err, errNPCClosed) {
			code = http.StatusServiceUnavailable
		} else if errors.Is(err, errNPCLocalOnly) {
			code = http.StatusForbidden
		} else if errors.Is(err, errNPCLegacyOwner) {
			code = http.StatusConflict
		}
		mgmtError(w, code, err.Error())
		return
	}
	// Report the saved settings and current tunnel state together.
	mgmtJSON(w, http.StatusOK, status)
}
