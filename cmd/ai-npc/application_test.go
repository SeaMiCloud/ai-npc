package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SeaMiCloud/ai-npc/config"
	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/SeaMiCloud/ai-npc/internal/remoteapp"
)

type applicationFixture struct {
	connected bool
	started   bool
}

func (f *applicationFixture) Status(_ context.Context, _, _ string, start bool) (remoteapp.Status, error) {
	f.started = f.started || start
	return remoteapp.Status{Installed: true, Connected: f.connected, DesktopConnected: start && f.connected}, nil
}

func TestApplicationVerifiesBeforeSavingConnection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	const active = "ws://127.0.0.1:27691"
	const requested = "ws://127.0.0.1:27692"
	const document = `[[projects]]
name = "fixture"
[projects.agent]
type = "codex"
[projects.agent.options]
backend = "app_server"
# Keep the rest of the configuration intact.
app_server_connect_url = "` + active + `"
app_server_dynamic_threads = true
`
	if err := os.WriteFile(path, []byte(document), 0600); err != nil {
		t.Fatal(err)
	}
	previous := config.ConfigPath
	config.ConfigPath = path
	t.Cleanup(func() { config.ConfigPath = previous })
	fixture := &applicationFixture{}
	run := newProjectApplication(path, fixture)
	if _, err := run(t.Context(), "fixture", active, core.ApplicationRequest{Action: "save", Endpoint: requested}); err == nil {
		t.Fatal("saved an endpoint before verifying App Server")
	}
	fixture.connected = true
	if _, err := run(t.Context(), "fixture", active, core.ApplicationRequest{Action: "start", Endpoint: requested}); err != nil || !fixture.started {
		t.Fatalf("desktop start was not dispatched: %v", err)
	}
	result, err := run(t.Context(), "fixture", active, core.ApplicationRequest{Action: "save", Endpoint: requested})
	if err != nil {
		t.Fatal(err)
	}
	status := result.(projectApplicationStatus)
	if !status.RestartRequired || status.ActiveEndpoint != active || status.SavedEndpoint != requested {
		t.Fatalf("unexpected application state: %+v", status)
	}
	saved, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(saved), requested) || !strings.Contains(string(saved), "# Keep the rest") {
		t.Fatalf("could not preserve the project configuration: %v", err)
	}
	fixture.connected = false
	manual := false
	if _, err := run(t.Context(), "fixture", requested, core.ApplicationRequest{
		Action: "save", Endpoint: requested, AutoStart: &manual,
	}); err != nil {
		t.Fatalf("could not save startup preference: %v", err)
	}
	if autoStart := config.GetProjectConfigDetails("fixture")["app_server_auto_start"]; autoStart != false {
		t.Fatalf("startup preference = %v, want false", autoStart)
	}
}
