package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

func systemTool(name string) string { return filepath.Join(os.Getenv("SystemRoot"), "System32", name) }

var powerDLL = syscall.NewLazyDLL(systemTool("powrprof.dll"))

func platformActions(ctx context.Context) []string {
	// IsPwrSuspendAllowed covers traditional sleep. Modern Standby (S0)
	// is reported separately by SYSTEM_POWER_CAPABILITIES.AoAc (winnt.h).
	var caps struct {
		Prefix [20]byte
		AoAc   byte
		Rest   [128]byte
	}
	ok, _, _ := powerDLL.NewProc("GetPwrCapabilities").Call(uintptr(unsafe.Pointer(&caps)))
	modernSleep := byte(ok) != 0 && caps.AoAc != 0
	var actions []string
	for _, v := range []struct{ proc, action string }{{"IsPwrSuspendAllowed", "sleep"}, {"IsPwrHibernateAllowed", "hibernate"}} {
		proc := powerDLL.NewProc(v.proc)
		if proc.Find() == nil {
			if ok, _, _ := proc.Call(); byte(ok) != 0 || (v.action == "sleep" && modernSleep) {
				actions = append(actions, v.action)
			}
		}
	}
	if _, err := os.Stat(systemTool("shutdown.exe")); err == nil {
		actions = append(actions, "shutdown")
	}
	return actions
}
func platformPower(action string) error {
	switch action {
	case "shutdown":
		cmd := exec.Command(systemTool("shutdown.exe"), "/s", "/t", "0")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		return cmd.Run()
	case "sleep", "hibernate":
		// Temporarily enable the shutdown privilege already assigned to this account.
		proc, err := syscall.GetCurrentProcess()
		if err != nil {
			return err
		}
		var token syscall.Token
		if err = syscall.OpenProcessToken(proc, syscall.TOKEN_QUERY|syscall.TOKEN_ADJUST_PRIVILEGES, &token); err != nil {
			return err
		}
		defer token.Close()
		adv := syscall.NewLazyDLL(systemTool("advapi32.dll"))
		type privileges struct{ Count, Low, High, Attributes uint32 }
		p := privileges{Count: 1, Attributes: 2}
		name, _ := syscall.UTF16PtrFromString("SeShutdownPrivilege")
		ok, _, err := adv.NewProc("LookupPrivilegeValueW").Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&p.Low)))
		if ok == 0 {
			return err
		}
		var old privileges
		var n uint32
		adjust := adv.NewProc("AdjustTokenPrivileges")
		ok, _, err = adjust.Call(uintptr(token), 0, uintptr(unsafe.Pointer(&p)), unsafe.Sizeof(old), uintptr(unsafe.Pointer(&old)), uintptr(unsafe.Pointer(&n)))
		if ok == 0 || err == syscall.Errno(1300) {
			return err
		}
		defer adjust.Call(uintptr(token), 0, uintptr(unsafe.Pointer(&old)), 0, 0, 0)
		var hibernate uintptr
		if action == "hibernate" {
			hibernate = 1
		}
		ok, _, err = powerDLL.NewProc("SetSuspendState").Call(hibernate, 0, 0)
		if byte(ok) == 0 {
			return err
		}
		return nil
	}
	return os.ErrInvalid
}
