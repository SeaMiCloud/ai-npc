package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/SeaMiCloud/ai-npc/config"
	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/SeaMiCloud/ai-npc/internal/remoteapp"
)

type projectApplicationStatus struct {
	remoteapp.Status
	Endpoint        string `json:"endpoint"`
	SavedEndpoint   string `json:"saved_endpoint"`
	ActiveEndpoint  string `json:"active_endpoint"`
	RestartRequired bool   `json:"restart_required"`
	AutoStart       bool   `json:"auto_start"`
}

func newProjectApplication(configPath string, desktop remoteapp.Controller) core.ProjectApplicationHandler {
	return func(ctx context.Context, project, activeEndpoint string, request core.ApplicationRequest) (any, error) {
		configured := config.GetProjectConfigDetails(project)
		savedEndpoint, _ := configured["app_server_connect_url"].(string)
		autoStart, hasAutoStart := configured["app_server_auto_start"].(bool)
		if !hasAutoStart {
			autoStart = true
		}
		if savedEndpoint == "" {
			savedEndpoint = activeEndpoint
		}
		endpoint := savedEndpoint
		if request.Action != "status" {
			endpoint = strings.TrimSpace(request.Endpoint)
		}
		status, err := desktop.Status(ctx, filepath.Dir(configPath), endpoint, request.Action == "start")
		if err != nil {
			return nil, err
		}
		if request.Action == "save" {
			settings := config.ProjectSettingsUpdate{}
			if endpoint != savedEndpoint {
				if !status.Connected {
					return nil, errors.New("Check the App Server connection before saving")
				}
				settings.AppServerConnectURL = &endpoint
			}
			if request.AutoStart != nil && *request.AutoStart != autoStart {
				settings.AppServerAutoStart = request.AutoStart
			}
			if settings.AppServerConnectURL != nil || settings.AppServerAutoStart != nil {
				if err := config.SaveProjectSettings(project, settings); err != nil {
					return nil, err
				}
				savedEndpoint = endpoint
			}
			if request.AutoStart != nil {
				autoStart = *request.AutoStart
			}
		}
		return projectApplicationStatus{
			Status: status, Endpoint: endpoint, SavedEndpoint: savedEndpoint,
			ActiveEndpoint: activeEndpoint, AutoStart: autoStart, RestartRequired: savedEndpoint != activeEndpoint,
		}, nil
	}
}
