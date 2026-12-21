package core

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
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
			Enabled    *bool   `json:"enabled"`
			ServerAddr *string `json:"server_addr"`
			Transport  *string `json:"transport"`
			VKey       *string `json:"vkey"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if dec.Decode(&u) != nil || dec.Decode(new(any)) != io.EOF || u.Enabled == nil || u.ServerAddr == nil || u.Transport == nil {
			mgmtError(w, http.StatusBadRequest, "invalid NPC settings request")
			return
		}
		status, err := m.npc.Update(NPCSettingsUpdate{
			Enabled: *u.Enabled, ServerAddr: *u.ServerAddr, Transport: *u.Transport, VKey: u.VKey,
		})
		writeNPCResult(w, status, err)
	default:
		mgmtError(w, http.StatusMethodNotAllowed, "GET or PUT only")
	}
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
