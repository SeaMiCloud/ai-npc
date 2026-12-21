package remoteapp

import (
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/SeaMiCloud/ai-npc/config"
)

func TestSharedDesktopConfigKeepsAutoStartEnabledByDefault(t *testing.T) {
	config := configFixture(`[[projects]]
name = "codex"
[projects.agent]
type = "codex"
[projects.agent.options]
app_server_connect_url = "ws://127.0.0.1:27691"
app_server_dynamic_threads = true
`)
	endpoint, autoStart := sharedDesktopConfig(config)
	if endpoint != "ws://127.0.0.1:27691" || !autoStart {
		t.Fatalf("shared desktop config = %q, %v", endpoint, autoStart)
	}
}

func configFixture(raw string) config.Config {
	var cfg config.Config
	if _, err := toml.Decode(raw, &cfg); err != nil {
		panic(err)
	}
	return cfg
}
