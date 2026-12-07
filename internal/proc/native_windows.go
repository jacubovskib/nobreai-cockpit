//go:build windows

package proc

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const stillActive = 259 // STILL_ACTIVE do Win32

// No Windows não há /proc: existência vem de OpenProcess+GetExitCodeProcess,
// pai e executável vêm do Toolhelp32 Snapshot e de QueryFullProcessImageName.
func init() {
	native = &nativeOps{names: winNames, parent: winParent, alive: winAlive}
}

func winAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}

func winSnapEntry(pid int) (exeFile string, ppid int, ok bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return "", 0, false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return "", 0, false
	}
	for {
		if int(pe.ProcessID) == pid {
			return windows.UTF16ToString(pe.ExeFile[:]), int(pe.ParentProcessID), true
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			return "", 0, false
		}
	}
}

func winParent(pid int) (int, error) {
	_, ppid, ok := winSnapEntry(pid)
	if !ok {
		return 0, errors.New("processo não encontrado")
	}
	return ppid, nil
}

func winImagePath(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func winNames(pid int) []string {
	exeFile, _, ok := winSnapEntry(pid)
	fullPath := winImagePath(pid)
	if !ok && fullPath == "" {
		return nil
	}
	return baseNames(exeFile, fullPath)
}
