package host

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func detach(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP, HideWindow: true}
}

func Identity(pid int) string {
	if pid <= 1 {
		return ""
	}
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if e != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var start, end, k, u windows.Filetime
	if windows.GetProcessTimes(h, &start, &end, &k, &u) != nil || end.HighDateTime != 0 {
		return ""
	}
	return fmt.Sprint(start.Nanoseconds())
}

func Term(pid int) error {
	p, e := os.FindProcess(pid)
	if e != nil {
		return e
	}
	return p.Kill()
}
