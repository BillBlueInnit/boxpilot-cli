//go:build !windows

package host

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
)

func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func Identity(pid int) string {
	if pid <= 1 {
		return ""
	}
	if runtime.GOOS == "linux" {
		b, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if e != nil {
			return ""
		}
		v := strings.Fields(string(b[strings.LastIndex(string(b), ")")+1:]))
		if len(v) < 20 || v[0] == "Z" {
			return ""
		}
		a, e := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		if e != nil {
			return ""
		}
		return fmt.Sprintf("%s:%s", v[19], strings.TrimSuffix(a, " (deleted)"))
	}
	b, e := exec.Command("ps", "-p", fmt.Sprint(pid), "-o", "lstart=,args=").Output()
	if e != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func Term(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
