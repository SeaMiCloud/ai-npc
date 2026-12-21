package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadBrowserOnlyProject(t *testing.T) {
	const project = `
[[projects]]
name = "local"
[projects.agent]
type = "codex"
`
	const management = `
[management]
enabled = true
listen_host = "127.0.0.1"
token = "management-test"
`
	const bridge = `
[bridge]
enabled = true
listen_host = "127.0.0.1"
token = "bridge-test"
`
	for _, tc := range []struct {
		name, servers string
		wantOK        bool
	}{
		{"authenticated browser", management + bridge, true},
		{"no bridge", management, false},
		{"no management", bridge, false},
		{"anonymous bridge", management + "\n[bridge]\nenabled = true\ninsecure = true\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(file, []byte(project+tc.servers), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(file)
			if (err == nil) != tc.wantOK {
				t.Fatalf("Load error = %v, want success = %v", err, tc.wantOK)
			}
		})
	}
}
