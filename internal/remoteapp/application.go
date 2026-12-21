package remoteapp

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"
)

type Status struct {
	Installed        bool   `json:"installed"`
	Executable       string `json:"executable,omitempty"`
	Connected        bool   `json:"connected"`
	DesktopRunning   bool   `json:"desktop_running"`
	DesktopConnected bool   `json:"desktop_connected"`
}

func ValidateEndpoint(endpoint string) error {
	address, err := url.Parse(endpoint)
	if err == nil && address.Scheme == "ws" && address.Hostname() == "127.0.0.1" &&
		address.User == nil && address.RawQuery == "" && !address.ForceQuery && address.Fragment == "" &&
		(address.Path == "" || address.Path == "/") && address.RawPath == "" {
		if port, err := strconv.ParseUint(address.Port(), 10, 16); err == nil && port != 0 {
			return nil
		}
	}
	return errors.New("Use a local App Server address such as ws://127.0.0.1:27691")
}

type Controller interface {
	Status(ctx context.Context, stateDir, endpoint string, start bool) (Status, error)
}

type Desktop struct{}

var ErrDesktopBusy = errors.New("Codex is running with a different connection. Quit it after your current task and retry")

func waitReady(ctx context.Context, ready func() (bool, error)) error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		ok, err := ready()
		if ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
