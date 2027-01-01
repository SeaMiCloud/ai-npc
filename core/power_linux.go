package core

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

func logind(ctx context.Context, method string, args ...string) *exec.Cmd {
	call := []string{"--system", "--allow-interactive-authorization=no", "call", "org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", method}
	return exec.CommandContext(ctx, "/usr/bin/busctl", append(call, args...)...)
}
func platformActions(ctx context.Context) []string {
	var actions []string
	for _, v := range []struct{ action, method string }{{"sleep", "Suspend"}, {"hibernate", "Hibernate"}, {"shutdown", "PowerOff"}} {
		out, err := logind(ctx, "Can"+v.method).Output()
		if err == nil && strings.TrimSpace(string(out)) == `s "yes"` {
			actions = append(actions, v.action)
		}
	}
	return actions
}
func platformPower(action string) error {
	method := map[string]string{"sleep": "Suspend", "hibernate": "Hibernate", "shutdown": "PowerOff"}[action]
	if method == "" {
		return os.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return logind(ctx, method, "b", "false").Run()
}
