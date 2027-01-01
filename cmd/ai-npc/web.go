package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/SeaMiCloud/ai-npc/config"
	"github.com/SeaMiCloud/ai-npc/core"
)

func runWeb(args []string) {
	configPath := resolveConfigPath("")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Config file not found: %s\nRun ai-npc first to create a default config.\n", configPath)
		os.Exit(1)
	}

	// Use LoadPermissive so `ai-npc web` works even before any platforms
	// are configured (e.g. during initial setup via the Web Admin UI).
	cfg, err := config.LoadPermissive(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		os.Exit(1)
	}
	config.ConfigPath = configPath

	mgmtEnabled := cfg.Management.Enabled != nil && *cfg.Management.Enabled
	port := cfg.Management.Port
	if port == 0 {
		port = 9820
	}
	token := cfg.Management.Token

	if !mgmtEnabled {
		fmt.Println("Web admin is not enabled. Configuring...")

		mgmtToken := core.GenerateToken(16)
		bridgeToken := core.GenerateToken(16)
		result, err := config.EnableWebAdmin(mgmtToken, bridgeToken)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error enabling web admin: %v\n", err)
			os.Exit(1)
		}
		port = result.ManagementPort
		token = result.ManagementToken
		fmt.Printf("Web admin configured on port %d.\n", port)
		fmt.Println("Restart ai-npc for the changes to take effect.")
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	fmt.Printf("URL: %s\n", baseURL)
	for _, a := range args {
		if a == "--no-browser" || a == "-n" {
			return
		}
	}
	link, err := core.LocalConsoleURL(context.Background(), port, token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Local auto-login unavailable. Open the URL above and sign in manually.")
		return
	}
	if err := openBrowser(link); err != nil {
		fmt.Fprintln(os.Stderr, "Could not open browser. Open the URL above and sign in manually.")
	}
}

func openBrowser(rawURL string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", rawURL).Start()
	case "linux":
		if isWSL() {
			return exec.Command("cmd.exe", "/c", "start", rawURL).Start()
		}
		// On headless Linux, xdg-open is often unavailable.
		// Check early and return a clear error so the caller can print the URL.
		if _, err := exec.LookPath("xdg-open"); err != nil {
			return fmt.Errorf("xdg-open not found (headless server?): %w", err)
		}
		return exec.Command("xdg-open", rawURL).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", rawURL).Start()
	default:
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
}

func isWSL() bool {
	data, err := os.ReadFile("/proc/version")
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), "microsoft")
}
