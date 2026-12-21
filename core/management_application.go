package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// DesktopApplicationProvider exposes the endpoint the running agent uses.
type DesktopApplicationProvider interface {
	DesktopApplicationEndpoint() string
}

// CLIApplicationProvider exposes the already configured CLI command.
type CLIApplicationProvider interface {
	ApplicationCommand() []string
}

type ApplicationRequest struct {
	Action    string `json:"action"`
	Endpoint  string `json:"endpoint"`
	AutoStart *bool  `json:"auto_start,omitempty"`
}

type ProjectApplicationHandler func(context.Context, string, string, ApplicationRequest) (any, error)

func (m *ManagementServer) handleApplicationEnabled(w http.ResponseWriter, r *http.Request, project string, e *Engine) {
	if r.Method != http.MethodPut {
		mgmtError(w, http.StatusMethodNotAllowed, "PUT only")
		return
	}
	if m.token == "" {
		mgmtError(w, http.StatusForbidden, "Changing application status requires a management token")
		return
	}
	if m.saveProjectSettings == nil {
		mgmtError(w, http.StatusServiceUnavailable, "Application settings are unavailable")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.Enabled == nil {
		mgmtError(w, http.StatusBadRequest, "An application status is required")
		return
	}
	m.applicationUpdateMu.Lock()
	defer m.applicationUpdateMu.Unlock()
	if err := m.saveProjectSettings(project, ProjectSettingsUpdate{ApplicationEnabled: req.Enabled}); err != nil {
		mgmtError(w, http.StatusInternalServerError, err.Error())
		return
	}
	e.SetApplicationEnabled(*req.Enabled)
	mgmtJSON(w, http.StatusOK, map[string]bool{"enabled": *req.Enabled})
}

func (m *ManagementServer) SetProjectApplicationHandler(run ProjectApplicationHandler) {
	m.projectApplication = run
}

func (m *ManagementServer) handleProjectApplication(w http.ResponseWriter, r *http.Request, project string, e *Engine) {
	if m.token == "" {
		mgmtError(w, http.StatusUnauthorized, "Application management requires a management token")
		return
	}
	provider, ok := e.agent.(DesktopApplicationProvider)
	if !ok || m.projectApplication == nil {
		handleCLIApplication(w, r, e.agent)
		return
	}
	activeEndpoint := provider.DesktopApplicationEndpoint()
	if activeEndpoint == "" {
		mgmtError(w, http.StatusNotFound, "This project does not use a shared desktop application")
		return
	}
	req := ApplicationRequest{Action: "status"}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF ||
			(req.Action != "check" && req.Action != "start" && req.Action != "save") || req.Endpoint == "" {
			mgmtError(w, http.StatusBadRequest, "Invalid application request")
			return
		}
		if req.Action == "start" && !e.ApplicationEnabled() {
			mgmtError(w, http.StatusConflict, e.i18n.T(MsgApplicationDisabled))
			return
		}
	default:
		mgmtError(w, http.StatusMethodNotAllowed, "GET or POST only")
		return
	}
	data, err := m.projectApplication(r.Context(), project, activeEndpoint, req)
	if err != nil {
		mgmtError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	mgmtJSON(w, http.StatusOK, data)
}

func handleCLIApplication(w http.ResponseWriter, r *http.Request, agent Agent) {
	provider, ok := agent.(CLIApplicationProvider)
	if !ok {
		mgmtError(w, http.StatusNotFound, "Application management is unavailable for this project")
		return
	}
	request := ApplicationRequest{Action: "status"}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if dec.Decode(&request) != nil || dec.Decode(new(any)) != io.EOF ||
			request.Action != "check" || request.Endpoint != "" || request.AutoStart != nil {
			mgmtError(w, http.StatusBadRequest, "CLI applications accept a check of the configured command")
			return
		}
	default:
		mgmtError(w, http.StatusMethodNotAllowed, "GET or POST only")
		return
	}
	data := map[string]any{"installed": false, "checked": false, "connected": false}
	if command := provider.ApplicationCommand(); len(command) > 0 {
		if path, err := exec.LookPath(command[0]); err == nil {
			data["installed"], data["executable"] = true, path
			if request.Action == "check" {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, path, append(command[1:], "--version")...)
				cmd.WaitDelay = time.Second
				output, err := cmd.Output()
				data["checked"], data["connected"] = true, err == nil
				if err == nil {
					version, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
					chars := []rune(version)
					data["cli_version"] = string(chars[:min(160, len(chars))])
				}
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	mgmtJSON(w, http.StatusOK, data)
}
