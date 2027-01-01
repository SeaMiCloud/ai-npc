package core

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

func platformActions(ctx context.Context) []string {
	var actions []string
	// Do not change machine-wide hibernation settings. Sleep follows the active profile.
	if out, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g").Output(); err == nil {
		action := "sleep"
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && f[0] == "hibernatemode" && f[1] == "25" {
				action = "hibernate"
			}
		}
		actions = append(actions, action)
	}
	if _, err := os.Stat("/usr/bin/osascript"); err == nil {
		actions = append(actions, "shutdown")
	}
	return actions
}
func platformPower(action string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	switch action {
	case "shutdown":
		return exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `tell application "System Events" to shut down`).Run()
	case "sleep", "hibernate":
		return exec.CommandContext(ctx, "/usr/bin/pmset", "sleepnow").Run()
	}
	return os.ErrInvalid
}
