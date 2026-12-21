package remoteapp

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/gorilla/websocket"
	"golang.org/x/sys/windows"
)

const codexPackageFamily = "OpenAI.Codex_2p2nqsd0c76g0"

var (
	appModel       = windows.NewLazySystemDLL("kernel32.dll")
	getPackages    = appModel.NewProc("GetPackagesByPackageFamily")
	getPackagePath = appModel.NewProc("GetPackagePathByFullName")
	getTCPTable    = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	desktopStart   sync.Mutex
)

type desktopInstall struct {
	desktop, server string
}

func codexInstalls() ([]desktopInstall, error) {
	family := windows.StringToUTF16Ptr(codexPackageFamily)
	var count, size uint32
	res, _, _ := getPackages.Call(uintptr(unsafe.Pointer(family)), uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&size)), 0)
	if res == 0 && count == 0 {
		return nil, nil
	}
	if res != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || count == 0 || size == 0 {
		return nil, fmt.Errorf("enumerate Codex installations: %w", syscall.Errno(res))
	}
	names, buffer := make([]*uint16, count), make([]uint16, size)
	res, _, _ = getPackages.Call(uintptr(unsafe.Pointer(family)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&names[0])), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&buffer[0])))
	if res != 0 {
		return nil, fmt.Errorf("read Codex installations: %w", syscall.Errno(res))
	}
	var installs []desktopInstall
	for _, name := range names[:count] {
		var length uint32
		res, _, _ := getPackagePath.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&length)), 0)
		if res != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || length == 0 {
			continue
		}
		path := make([]uint16, length)
		res, _, _ = getPackagePath.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&length)), uintptr(unsafe.Pointer(&path[0])))
		if res != 0 {
			continue
		}
		root := windows.UTF16ToString(path)
		server := filepath.Join(root, "app", "resources", "codex.exe")
		if !regularFile(server) {
			continue
		}
		for _, basename := range []string{"ChatGPT.exe", "Codex.exe"} {
			desktop := filepath.Join(root, "app", basename)
			if regularFile(desktop) {
				installs = append(installs, desktopInstall{desktop, server})
			}
		}
	}
	return installs, nil
}

func regularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func processPath(pid uint32) string {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(handle)
	path := make([]uint16, 32768)
	size := uint32(len(path))
	if err := windows.QueryFullProcessImageName(handle, 0, &path[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(path[:size])
}

func desktopProcesses(installs []desktopInstall) (map[uint32]bool, error) {
	pids := make(map[uint32]bool)
	if len(installs) == 0 {
		return pids, nil
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	var ownSession uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &ownSession); err != nil {
		return nil, err
	}
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		name := strings.ToLower(windows.UTF16ToString(entry.ExeFile[:]))
		if name != "chatgpt.exe" && name != "codex.exe" {
			continue
		}
		var session uint32
		if windows.ProcessIdToSessionId(entry.ProcessID, &session) != nil || session != ownSession {
			continue
		}
		path := processPath(entry.ProcessID)
		for _, install := range installs {
			if strings.EqualFold(path, install.desktop) {
				pids[entry.ProcessID] = true
				break
			}
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return pids, nil
}

func desktopTCPConnected(pids map[uint32]bool, port uint16) (bool, error) {
	if len(pids) == 0 {
		return false, nil
	}
	const tcpTableOwnerPIDAll = 5
	var size uint32
	for attempt := 0; attempt < 4; attempt++ {
		if size > 32<<20 {
			return false, errors.New("TCP table is too large")
		}
		if size == 0 {
			res, _, _ := getTCPTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, tcpTableOwnerPIDAll, 0)
			if res != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
				return false, fmt.Errorf("size TCP table: %w", syscall.Errno(res))
			}
			continue
		}
		buf := make([]byte, size)
		res, _, _ := getTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, tcpTableOwnerPIDAll, 0)
		if res == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if res != 0 {
			return false, fmt.Errorf("read TCP table: %w", syscall.Errno(res))
		}
		return connectedTCPRows(buf, pids, port), nil
	}
	return false, errors.New("TCP table changed during lookup")
}

func connectedTCPRows(buf []byte, pids map[uint32]bool, port uint16) bool {
	if len(buf) < 4 {
		return false
	}
	rows := binary.LittleEndian.Uint32(buf[:4])
	buf = buf[4:]
	const rowSize, established = 24, 5
	for rows > 0 && len(buf) >= rowSize {
		row := buf[:rowSize]
		if binary.LittleEndian.Uint32(row[:4]) == established &&
			binary.BigEndian.Uint32(row[12:16]) == 0x7f000001 &&
			binary.BigEndian.Uint16(row[16:18]) == port &&
			pids[binary.LittleEndian.Uint32(row[20:24])] {
			return true
		}
		rows--
		buf = buf[rowSize:]
	}
	return false
}

func probeAppServer(ctx context.Context, endpoint string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, response, err := (&websocket.Dialer{HandshakeTimeout: 2 * time.Second}).DialContext(ctx, endpoint, nil)
	if err != nil {
		if response != nil {
			_ = response.Body.Close()
		}
		return false
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(64 << 10)
	if err := conn.WriteJSON(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"clientInfo": map[string]string{"name": "ai_connect_launcher", "version": "1.0"}},
	}); err != nil {
		return false
	}
	for {
		var reply struct {
			ID     int
			Result any
			Error  any
		}
		if err := conn.ReadJSON(&reply); err != nil {
			return false
		}
		if reply.ID == 1 {
			return reply.Result != nil && reply.Error == nil
		}
	}
}

func checkDesktop(ctx context.Context, installs []desktopInstall, endpoint string) (Status, error) {
	st := Status{Installed: len(installs) > 0}
	if st.Installed {
		st.Executable = installs[0].desktop
	}
	pids, err := desktopProcesses(installs)
	if err != nil {
		return st, err
	}
	st.DesktopRunning = len(pids) > 0
	address, _ := url.Parse(endpoint)
	port, _ := strconv.ParseUint(address.Port(), 10, 16)
	st.DesktopConnected, err = desktopTCPConnected(pids, uint16(port))
	if err != nil {
		return st, err
	}
	st.Connected = probeAppServer(ctx, endpoint)
	st.DesktopConnected = st.DesktopConnected && st.Connected
	return st, nil
}

func (Desktop) Status(ctx context.Context, stateDir, endpoint string, start bool) (Status, error) {
	if err := ValidateEndpoint(endpoint); err != nil {
		return Status{}, err
	}
	if start {
		desktopStart.Lock()
		defer desktopStart.Unlock()
	}
	installs, err := codexInstalls()
	if err != nil {
		return Status{}, err
	}
	st, err := checkDesktop(ctx, installs, endpoint)
	if !start || err != nil || st.DesktopConnected {
		return st, err
	}
	if !st.Installed {
		return st, errors.New("The Windows Codex desktop application is not installed")
	}
	if st.DesktopRunning {
		return st, ErrDesktopBusy
	}
	if !st.Connected {
		if err := startServer(installs[0].server, stateDir, endpoint); err != nil {
			return st, err
		}
		readyCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := waitReady(readyCtx, func() (bool, error) { return probeAppServer(readyCtx, endpoint), nil }); err != nil {
			return st, fmt.Errorf("App Server did not become ready: %w", err)
		}
	}
	pids, err := desktopProcesses(installs)
	if err != nil {
		return st, err
	}
	if len(pids) > 0 {
		return st, ErrDesktopBusy
	}
	cmd := exec.Command(installs[0].desktop)
	cmd.Dir = filepath.Dir(installs[0].desktop)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(name, "CODEX_APP_SERVER_WS_URL") && !strings.EqualFold(name, "CODEX_APP_SERVER_FORCE_CLI") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "CODEX_APP_SERVER_WS_URL="+endpoint)
	if err := cmd.Start(); err != nil {
		return st, fmt.Errorf("start Codex desktop: %w", err)
	}
	go cmd.Wait()
	readyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = waitReady(readyCtx, func() (bool, error) {
		st, err = checkDesktop(readyCtx, installs, endpoint)
		return st.DesktopConnected, err
	})
	if err != nil {
		return st, fmt.Errorf("Codex desktop did not connect: %w", err)
	}
	return st, nil
}

func startServer(executable, dir, endpoint string) error {
	out, err := os.OpenFile(filepath.Join(dir, "codex-app-server.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	stderr, err := os.OpenFile(filepath.Join(dir, "codex-app-server-error.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer stderr.Close()
	cmd := exec.Command(executable, "app-server", "--listen", endpoint)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Codex App Server: %w", err)
	}
	go cmd.Wait()
	return nil
}
