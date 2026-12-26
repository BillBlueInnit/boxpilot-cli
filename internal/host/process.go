package host

import (
	"os"
	"os/exec"
	"path/filepath"
)

func Detached(log, bin string, args ...string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(log), 0700); err != nil {
		return 0, err
	}
	if fi, e := os.Stat(log); e == nil && fi.Size() > 2<<20 {
		_ = os.Rename(log, log+".old")
	}
	f, e := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	cmd := exec.Command(bin, args...)
	cmd.Stdout = f
	cmd.Stderr = f
	detach(cmd)
	if e = cmd.Start(); e != nil {
		return 0, e
	}
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }()
	return pid, nil
}
