package remoteapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/BurntSushi/toml"
	"github.com/SeaMiCloud/ai-npc/config"
	"github.com/SeaMiCloud/ai-npc/core"
	"github.com/SeaMiCloud/ai-npc/internal/providersync"
	"golang.org/x/sys/windows"
)

type remoteOptions struct {
	state, project, endpoint, thread    string
	port                                int
	shared, noBrowser, localOnly, login bool
}

func parseRemote(args []string) (remoteOptions, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return remoteOptions{}, err
	}
	o := remoteOptions{}
	fs := flag.NewFlagSet("ai-npc remote", flag.ContinueOnError)
	fs.StringVar(&o.state, "statedirectory", filepath.Join(cache, "AILever", "CodexRemote"), "configuration directory")
	fs.StringVar(&o.project, "projectpath", "", "project directory")
	fs.StringVar(&o.endpoint, "appserverconnecturl", "", "existing App Server")
	fs.StringVar(&o.thread, "appserverthreadid", "", "session on the existing App Server")
	fs.IntVar(&o.port, "webport", 0, "management port")
	fs.BoolVar(&o.shared, "shareddesktop", len(args) == 0, "start or reuse the shared Codex desktop")
	fs.BoolVar(&o.noBrowser, "nobrowser", false, "skip opening the browser")
	fs.BoolVar(&o.localOnly, "localonly", false, "disable the NPS tunnel")
	fs.BoolVar(&o.login, "login", false, "sign into the Codex CLI")
	for i := range args {
		if strings.HasPrefix(args[i], "-") {
			name, value, hasValue := strings.Cut(args[i], "=")
			args[i] = strings.ToLower(name)
			if hasValue {
				args[i] += "=" + value
			}
		}
	}
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() != 0 || o.port < 0 || o.port > 65535 || (o.thread != "" && o.endpoint == "") ||
		(o.shared && (o.login || o.project != "" || o.endpoint != "")) {
		return o, errors.New("Invalid AI-NPC remote startup options")
	}
	if o.endpoint != "" {
		if err := ValidateEndpoint(o.endpoint); err != nil {
			return o, err
		}
	}
	o.state, err = filepath.Abs(o.state)
	return o, err
}

func remoteLock(dir string) (windows.Handle, error) {
	id := sha256.Sum256([]byte(strings.ToUpper(dir)))
	name := windows.StringToUTF16Ptr("Local\\AIConnect-CodexRemote-" + strings.ToUpper(hex.EncodeToString(id[:])))
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return 0, errors.New("AI-NPC is already preparing to start")
	}
	return h, err
}

func Launch(args []string) error {
	options, err := parseRemote(append([]string(nil), args...))
	if err != nil {
		return err
	}
	if options.login {
		cli, err := codexCLI()
		if err != nil {
			return err
		}
		cmd := exec.Command(cli, "login")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
	var openedBrowser bool
	var displayOrigin string
	defer func() {
		if openedBrowser && !options.noBrowser {
			keepRemoteConsole(options.state, displayOrigin)
		}
	}()
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(options.state, 0700); err != nil {
		return err
	}
	lock, err := remoteLock(options.state)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(lock)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	path, cfg, err := remoteConfig(options, true)
	if err != nil {
		return err
	}
	port := managementPort(cfg)
	if options.port != 0 && options.port != port {
		return fmt.Errorf("Set management.port in %s before using port %d", path, options.port)
	}
	origin := "http://127.0.0.1:" + strconv.Itoa(port)
	displayOrigin = origin
	if serviceReady(ctx, origin, cfg.Management.Token) {
		if options.localOnly {
			return errors.New("AI-NPC is already running. Close it before switching to LocalOnly")
		}
		if options.shared {
			endpoint, autoStart := sharedDesktopConfig(cfg)
			if endpoint == "" {
				return errors.New("The selected configuration does not contain a shared Codex App Server")
			}
			if autoStart {
				if err := prepareDesktop(ctx, options.state, endpoint); err != nil {
					return err
				}
			}
		}
		err := showRemote(port, cfg.Management.Token, options.noBrowser)
		openedBrowser = err == nil
		return err
	}
	if started, err := stageRemoteUpdate(executable, options.state, args); started || err != nil {
		return err
	}
	if options.shared {
		endpoint, autoStart := sharedDesktopConfig(cfg)
		if endpoint == "" {
			return errors.New("The selected configuration does not contain a shared Codex App Server")
		}
		if autoStart {
			if err := prepareDesktop(ctx, options.state, endpoint); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err = startRemoteService(ctx, executable, path, port, cfg.Management.Token, options)
	openedBrowser = err == nil
	return err
}

func prepareDesktop(ctx context.Context, dir, endpoint string) error {
	result, err := providersync.SyncIfProviderChanged(ctx, dir)
	if err != nil {
		return fmt.Errorf("sync Codex provider session metadata: %w", err)
	}
	if result.Changed {
		fmt.Printf("Codex provider session metadata synchronized to %s, rollout files %d, SQLite rows %d.\n", result.Provider, result.RolloutFiles, result.SQLiteRows)
	}
	desktop := Desktop{}
	_, err = desktop.Status(ctx, dir, endpoint, true)
	if !errors.Is(err, ErrDesktopBusy) {
		return err
	}
	fmt.Println("Finish your work and quit Codex from its menu or system tray. AI-NPC will continue automatically. Press Ctrl+C to cancel.")
	return waitReady(ctx, func() (bool, error) {
		st, err := desktop.Status(ctx, dir, endpoint, false)
		if err != nil || st.DesktopConnected {
			return st.DesktopConnected, err
		}
		if st.DesktopRunning {
			return false, nil
		}
		st, err = desktop.Status(ctx, dir, endpoint, true)
		if errors.Is(err, ErrDesktopBusy) {
			return false, nil
		}
		return st.DesktopConnected, err
	})
}

func codexCLI() (string, error) {
	if path, err := exec.LookPath("codex.exe"); err == nil {
		return path, nil
	}
	installs, err := codexInstalls()
	if err != nil {
		return "", err
	}
	if len(installs) > 0 {
		return installs[0].server, nil
	}
	return "", errors.New("The Codex CLI is not installed")
}

func remoteConfig(options remoteOptions, create bool) (string, config.Config, error) {
	path := filepath.Join(options.state, "config.toml")
	data, err := os.ReadFile(path)
	var cfg config.Config
	if err == nil {
		if err := toml.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &cfg); err != nil {
			return path, cfg, fmt.Errorf("read AI-NPC configuration: %w", err)
		}
		endpoint, _ := sharedDesktopConfig(cfg)
		if !options.shared || endpoint != "" {
			if options.project != "" || options.endpoint != "" {
				return path, cfg, errors.New("This state directory already has a configured application")
			}
			return path, cfg, nil
		}
		path = filepath.Join(options.state, "shared-desktop.toml")
		data, err = os.ReadFile(path)
		if err == nil {
			cfg = config.Config{}
			err = toml.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &cfg)
			return path, cfg, err
		}
	}
	if !create || !errors.Is(err, os.ErrNotExist) {
		return path, cfg, err
	}
	err = createRemoteConfig(path, options, &cfg)
	return path, cfg, err
}

func createRemoteConfig(path string, options remoteOptions, cfg *config.Config) error {
	port := options.port
	if port == 0 {
		port = 59900
	}
	enabled := true
	cfg.DataDir = filepath.Join(options.state, "data")
	cfg.Language = "zh"
	cfg.Management = config.ManagementConfig{ListenHost: "127.0.0.1", Port: port, Enabled: &enabled, Token: hex.EncodeToString(randomToken())}
	cfg.Bridge = config.BridgeConfig{ListenHost: "127.0.0.1", Port: 9810, Enabled: &enabled, Token: hex.EncodeToString(randomToken())}
	opts := map[string]any{"backend": "app_server"}
	if options.shared {
		options.endpoint = "ws://127.0.0.1:27691"
	}
	if options.endpoint != "" {
		opts["app_server_connect_url"] = options.endpoint
		if options.thread == "" {
			opts["app_server_dynamic_threads"] = true
		} else {
			opts["app_server_thread_id"] = options.thread
		}
	} else {
		cli, err := codexCLI()
		if err != nil {
			return err
		}
		opts["cmd"] = cli
		opts["work_dir"] = options.project
		if options.project == "" {
			opts["work_dir"], err = os.Getwd()
			if err != nil {
				return err
			}
		}
	}
	cfg.Projects = []config.ProjectConfig{{Name: "codex", Agent: config.AgentConfig{Type: "codex", Options: opts}}}
	var document bytes.Buffer
	if err := toml.NewEncoder(&document).Encode(cfg); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(document.Bytes())
	return errors.Join(writeErr, file.Close())
}

func randomToken() []byte {
	token := make([]byte, 32)
	rand.Read(token)
	return token
}

func sharedDesktopConfig(cfg config.Config) (string, bool) {
	for _, project := range cfg.Projects {
		if project.Agent.Type != "codex" {
			continue
		}
		opts := project.Agent.Options
		endpoint, _ := opts["app_server_connect_url"].(string)
		dynamic, _ := opts["app_server_dynamic_threads"].(bool)
		if endpoint != "" && dynamic {
			auto, set := opts["app_server_auto_start"].(bool)
			return endpoint, (project.ApplicationEnabled == nil || *project.ApplicationEnabled) && (!set || auto)
		}
	}
	return "", false
}

func serviceReady(ctx context.Context, origin, token string) bool {
	if token == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/api/v1/auth/mode", nil)
	if err != nil {
		return false
	}
	client := http.Client{
		Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	var result struct {
		OK   bool
		Data struct{ Mode string }
	}
	return response.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(response.Body, 1024)).Decode(&result) == nil && result.OK && result.Data.Mode != ""
}

func startRemoteService(ctx context.Context, executable, path string, port int, token string, options remoteOptions) error {
	origin := "http://127.0.0.1:" + strconv.Itoa(port)
	log, err := os.OpenFile(filepath.Join(options.state, "ai-npc.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	stderr, err := os.OpenFile(filepath.Join(options.state, "ai-npc-error.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer stderr.Close()
	cmd := exec.Command(executable, "--config", path)
	cmd.Dir, cmd.Stdout, cmd.Stderr = options.state, log, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), "AI_CONNECT_NPC_LOCAL_ONLY=", "AI_CONNECT_NPC_LEGACY=")
	if options.localOnly {
		cmd.Env = append(cmd.Env, "AI_CONNECT_NPC_LOCAL_ONLY=1")
	}
	if cli, err := codexCLI(); err == nil {
		cmd.Env = append(cmd.Env, "CODEX_REMOTE_CLI="+cli)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	ready, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if err := waitReady(ready, func() (bool, error) {
		select {
		case err := <-exited:
			return false, fmt.Errorf("AI-NPC exited during startup: %v", err)
		default:
			return serviceReady(ready, origin, token), nil
		}
	}); err != nil {
		return fmt.Errorf("%w (see %s)", err, stderr.Name())
	}
	return showRemote(port, token, options.noBrowser)
}

func showRemote(port int, token string, noBrowser bool) error {
	fmt.Printf("AI-NPC http://127.0.0.1:%d\n", port)
	if noBrowser {
		return nil
	}
	linkURL, err := core.LocalConsoleURL(context.Background(), port, token)
	if err != nil {
		return err
	}
	shell := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW")
	link := windows.StringToUTF16Ptr(linkURL)
	action := windows.StringToUTF16Ptr("open")
	result, _, _ := shell.Call(0, uintptr(unsafe.Pointer(action)), uintptr(unsafe.Pointer(link)), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("open AI-NPC in the browser (Windows result %d)", result)
	}
	return nil
}

func managementPort(cfg config.Config) int {
	if cfg.Management.Port > 0 {
		return cfg.Management.Port
	}
	return 9820
}

// Access prints the login details from the launcher's existing configuration.
func Access(args []string) error {
	options, err := parseRemote(append([]string{"-SharedDesktop"}, args...))
	if err != nil {
		return err
	}
	if options.login || options.project != "" || options.endpoint != "" || options.thread != "" || options.port != 0 || options.localOnly || options.noBrowser {
		return errors.New("Use ai-npc.exe access [-StateDirectory PATH] [-SharedDesktop=false]")
	}
	path, cfg, err := remoteConfig(options, false)
	if errors.Is(err, os.ErrNotExist) && options.shared {
		// A standalone launcher may have only config.toml.
		options.shared = false
		path, cfg, err = remoteConfig(options, false)
	}
	if err != nil {
		return fmt.Errorf("read AI-NPC access settings from %s: %w", path, err)
	}
	if cfg.Management.Token == "" {
		return errors.New("AI-NPC has no configured web login token")
	}
	fmt.Printf("AI-NPC http://127.0.0.1:%d\nWeb login token %s\n", managementPort(cfg), cfg.Management.Token)
	return nil
}

// An Explorer shortcut owns its console. Hand it to an interactive CMD after
// startup so it remains readable without keeping the installed EXE open.
func keepRemoteConsole(state, origin string) {
	var pids [2]uint32
	console := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList")
	count, _, _ := console.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if count != 1 && (count != 2 || !consoleHasUpdater(pids, state)) {
		return
	}
	input, err := os.OpenFile("CONIN$", os.O_RDONLY, 0)
	if err != nil {
		return
	}
	defer input.Close()
	output, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer output.Close()
	var mode uint32
	if windows.GetConsoleMode(windows.Handle(os.Stdout.Fd()), &mode) != nil {
		fmt.Fprintln(output, "AI-NPC", origin)
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	cmd := exec.Command(filepath.Join(system, "cmd.exe"), "/d")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = input, output, output
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
}

func consoleHasUpdater(pids [2]uint32, state string) bool {
	for _, pid := range pids {
		if pid == uint32(os.Getpid()) {
			continue
		}
		path := processPath(pid)
		name := strings.ToLower(filepath.Base(path))
		if strings.EqualFold(filepath.Dir(path), state) && strings.HasPrefix(name, "ai-npc-updater-") && strings.HasSuffix(name, ".exe") {
			return true
		}
	}
	return false
}
