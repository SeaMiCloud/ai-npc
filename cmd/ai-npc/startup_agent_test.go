package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SeaMiCloud/ai-npc/core"
)

func TestAgentStartupFailureIsolation(t *testing.T) {
	if conf := os.Getenv("AI_NPC_AGENT_PROBE_CONFIG"); conf != "" {
		core.RegisterAgent("startup-stub", func(map[string]any) (core.Agent, error) { return &stubMainAgent{}, nil })
		http.DefaultTransport = versionProbeTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})
		os.Args = []string{"ai-npc", "--config", conf}
		main()
		return
	}
	for _, healthy := range []bool{false, true} {
		dir := t.TempDir()
		conf := filepath.Join(dir, "config.toml")
		log := filepath.Join(dir, "startup.log")
		freePort := func() int {
			l, e := net.Listen("tcp", "127.0.0.1:0")
			if e != nil {
				t.Fatal(e)
			}
			defer l.Close()
			return l.Addr().(*net.TCPAddr).Port
		}
		data := fmt.Sprintf("data_dir = %q\n"+`
[management]
enabled = true
listen_host = "127.0.0.1"
port = %d
token = %q
[bridge]
enabled = true
listen_host = "127.0.0.1"
port = %d
token = %q
[[projects]]
name = "broken"
[projects.agent]
type = "missing-test-agent"
`, dir, freePort(), core.GenerateToken(16), freePort(), core.GenerateToken(16))
		if healthy {
			data += `
[[projects]]
name = "healthy"
[projects.agent]
type = "startup-stub"
`
		}
		if err := os.WriteFile(conf, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAgentStartupFailureIsolation$")
		cmd.Dir = dir
		cmd.Env = core.MergeEnv(os.Environ(), []string{"AI_NPC_AGENT_PROBE_CONFIG=" + conf, "CC_LOG_FILE=" + log})
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			cancel()
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		var result error
	wait:
		for {
			select {
			case result = <-done:
				break wait
			case <-time.After(50 * time.Millisecond):
				buf, _ := os.ReadFile(log)
				if strings.Contains(string(buf), "ai-npc is running") {
					cancel()
					result = <-done
					break wait
				}
			}
		}
		cancel()
		buf, _ := os.ReadFile(log)
		out := string(buf)
		if !strings.Contains(out, "skipping project") || !strings.Contains(out, "project=broken") ||
			(healthy && (!strings.Contains(out, "ai-npc is running") || !strings.Contains(out, "project=healthy"))) ||
			(!healthy && (result == nil || !strings.Contains(out, "no project agents could be initialized"))) {
			t.Fatalf("healthy=%t err=%v stderr=%s log=%s", healthy, result, stderr.String(), out)
		}
	}
}
