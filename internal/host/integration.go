package host

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

const bypass = "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,169.254.0.0/16"

func Env(port int, shell string, unset bool) string {
	if shell == "" {
		shell = "sh"
		if runtime.GOOS == "windows" {
			shell = "powershell"
		}
	}
	var b strings.Builder
	for _, k := range strings.Fields("http_proxy https_proxy all_proxy no_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY NO_PROXY") {
		v := fmt.Sprintf("http://127.0.0.1:%d", port)
		if strings.ToLower(k) == "all_proxy" {
			v = fmt.Sprintf("socks5h://127.0.0.1:%d", port)
		}
		if strings.ToLower(k) == "no_proxy" {
			v = bypass
		}
		switch shell {
		case "powershell", "pwsh":
			if k != strings.ToUpper(k) {
				continue
			}
			if unset {
				fmt.Fprintf(&b, "Remove-Item Env:%s -ErrorAction SilentlyContinue\n", k)
			} else {
				fmt.Fprintf(&b, "$env:%s = '%s'\n", k, v)
			}
		case "fish":
			if unset {
				fmt.Fprintf(&b, "set -e %s\n", k)
			} else {
				fmt.Fprintf(&b, "set -gx %s '%s'\n", k, v)
			}
		default:
			if unset {
				fmt.Fprintf(&b, "unset %s\n", k)
			} else {
				fmt.Fprintf(&b, "export %s='%s'\n", k, v)
			}
		}
	}
	return b.String()
}

const begin = "# >>> boxpilot-cli >>>"

const end = "# <<< boxpilot-cli <<<"

func block(original, content string) (string, error) {
	if strings.Contains(original, begin) {
		l, r, _ := strings.Cut(original, begin)
		_, r, ok := strings.Cut(r, end)
		if !ok {
			return original, errors.New("broken managed block")
		}
		original = l + strings.TrimPrefix(r, "\n")
	}
	if content == "" {
		return original, nil
	}
	if original != "" && !strings.HasSuffix(original, "\n") {
		original += "\n"
	}
	return original + begin + "\n" + content + "\n" + end + "\n", nil
}

func Shell(dir, action string) ([]string, error) {
	if runtime.GOOS == "windows" {
		return nil, errors.New("use bp env --shell powershell in your PowerShell profile")
	}
	bin, e := os.Executable()
	if e != nil {
		return nil, e
	}
	if strings.ContainsAny(bin+dir, "'\n") {
		return nil, errors.New("unsupported path for shell integration")
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, e
	}
	var changed []string
	for _, target := range []string{".profile", ".bashrc", ".zshrc", ".config/fish/config.fish"} {
		f := filepath.Join(home, target)
		info, e := os.Lstat(f)
		mode := os.FileMode(0600)
		if os.IsNotExist(e) {
			if target != ".profile" || action != "install" {
				continue
			}
		} else if e != nil {
			return changed, e
		} else if !info.Mode().IsRegular() {
			continue
		} else {
			mode = info.Mode().Perm()
		}
		b, e := os.ReadFile(f)
		if e != nil && !os.IsNotExist(e) {
			return changed, e
		}
		if action == "status" {
			if strings.Contains(string(b), begin) {
				changed = append(changed, f)
			}
			continue
		}
		var snippet string
		if action == "install" {
			cmd := fmt.Sprintf("'%s' --data-dir '%s'", bin, dir)
			snippet = fmt.Sprintf(`proxy_on() { eval "$(%[1]s env)"; }
proxy_off() { eval "$(%[1]s env --unset)"; }
proxy_status() { %[1]s status; }
%[1]s status --require-running >/dev/null 2>&1 && proxy_on`, cmd)
			if strings.HasSuffix(target, ".fish") {
				snippet = fmt.Sprintf(`function proxy_on
    %[1]s env --shell fish | source
end
function proxy_off
    %[1]s env --shell fish --unset | source
end
function proxy_status
    %[1]s status
end
%[1]s status --require-running >/dev/null 2>&1; and proxy_on`, cmd)
			}
		}
		next, e := block(string(b), snippet)
		if e != nil {
			return changed, e
		}
		if next != string(b) {
			if e = store.Atomic(f, []byte(next), mode); e != nil {
				return changed, e
			}
			changed = append(changed, f)
		}
	}
	return changed, nil
}

func tool(name string, args ...string) error {
	out, e := exec.Command(name, args...).CombinedOutput()
	if e != nil {
		return fmt.Errorf("%s: %w, %s", name, e, strings.TrimSpace(string(out)))
	}
	return nil
}

func Docker(action string, port int, restart bool) (string, error) {
	if runtime.GOOS != "linux" {
		return "", errors.New("Docker integration requires Linux systemd")
	}
	f := "/etc/systemd/system/docker.service.d/boxpilot-cli.conf"
	b, e := os.ReadFile(f)
	if e != nil && !os.IsNotExist(e) {
		return "", e
	}
	if len(b) > 0 && !strings.HasPrefix(string(b), "# boxpilot-cli\n") {
		return "", errors.New("foreign Docker drop-in")
	}
	spec := fmt.Sprintf("# boxpilot-cli\n[Service]\nEnvironment=\"HTTP_PROXY=http://127.0.0.1:%d\" \"HTTPS_PROXY=http://127.0.0.1:%d\" \"NO_PROXY=%s\"\n", port, port, bypass)
	if action == "plan" {
		return spec, nil
	}
	if action == "status" {
		return string(b), nil
	}
	if _, e := os.Stat("/run/systemd/system"); e != nil {
		return "", errors.New("systemd unavailable")
	}
	if action == "enable" {
		if e = store.Atomic(f, []byte(spec), 0644); e != nil {
			return "", e
		}
	} else if len(b) > 0 {
		if e = os.Remove(f); e != nil {
			return "", e
		}
	}
	if e = tool("systemctl", "daemon-reload"); e != nil {
		return "", e
	}
	if restart {
		return "restart requested", tool("systemctl", "try-restart", "docker")
	}
	return "drop-in updated; restart Docker to activate", nil
}

func Service(dir, action string, maintenance bool) (string, error) {
	exe, e := os.Executable()
	if e != nil {
		return "", e
	}
	if strings.ContainsAny(exe+dir, "'\"\n%$\\\x60") && runtime.GOOS != "windows" {
		return "", errors.New("unsupported service path")
	}
	if runtime.GOOS == "windows" {
		return windowsStartup(exe, dir, action, maintenance)
	}
	command := fmt.Sprintf("'%s' --data-dir '%s'", exe, dir)
	if maintenance {
		command += " maintenance run --due"
		if action == "plan" {
			return "*/5 * * * * " + command, nil
		}
	}
	if _, e := os.Stat("/run/systemd/system"); e == nil {
		unit := "boxpilot-cli.service"
		specs := map[string]string{unit: fmt.Sprintf("[Unit]\nDescription=BoxPilot CLI\nAfter=network-online.target\n[Service]\nType=oneshot\nRemainAfterExit=yes\nExecStart=%s start\nExecStop=%s stop\n[Install]\nWantedBy=multi-user.target\n", command, command)}
		if maintenance {
			unit = "boxpilot-cli-maintenance.timer"
			specs = map[string]string{"boxpilot-cli-maintenance.service": "[Service]\nType=oneshot\nExecStart=" + command + "\n", unit: "[Timer]\nOnBootSec=90s\nOnUnitActiveSec=5min\n[Install]\nWantedBy=timers.target\n"}
		}
		if action == "plan" {
			return fmt.Sprint(specs), nil
		}
		if action == "status" {
			b, e := exec.Command("systemctl", "is-enabled", unit).CombinedOutput()
			if e != nil && len(b) == 0 {
				return "", e
			}
			return strings.TrimSpace(string(b)), nil
		}
		if os.Geteuid() != 0 {
			return "", errors.New("system service changes require root")
		}
		if action == "disable" || action == "remove" {
			if e = tool("systemctl", "disable", unit); e != nil {
				return "", e
			}
			if maintenance {
				if e = tool("systemctl", "stop", unit); e != nil {
					return "", e
				}
			}
		}
		if action == "disable" {
			return unit, nil
		}
		for name, v := range specs {
			path := filepath.Join("/etc/systemd/system", name)
			old, err := os.ReadFile(path)
			if err == nil && !strings.HasPrefix(string(old), "# boxpilot-cli\n") {
				return "", errors.New("foreign unit file")
			}
			if action == "remove" {
				if err == nil {
					if e = os.Remove(path); e != nil {
						return "", e
					}
				}
			} else {
				if e = store.Atomic(path, []byte("# boxpilot-cli\n"+v), 0644); e != nil {
					return "", e
				}
			}
		}
		if e = tool("systemctl", "daemon-reload"); e != nil {
			return "", e
		}
		if action == "enable" {
			if maintenance {
				return unit, tool("systemctl", "enable", "--now", unit)
			}
			return unit, tool("systemctl", "enable", unit)
		}
		return unit, nil
	}
	if maintenance {
		return "", fmt.Errorf("install this cron entry: */5 * * * * %s", command)
	}
	return initScript(exe, dir, action)
}

func initScript(exe, dir, action string) (string, error) {
	name := "boxpilot_cli"
	path := "/etc/init.d/" + name
	cmd := fmt.Sprintf("'%s' --data-dir '%s'", exe, dir)
	content := "#!/sbin/openrc-run\n# boxpilot-cli\nstart() { " + cmd + " start; }\nstop() { " + cmd + " stop; }\n"
	change := func(enable bool) error {
		op := "del"
		if enable {
			op = "add"
		}
		return tool("rc-update", op, name, "default")
	}
	switch runtime.GOOS {
	case "freebsd":
		path = "/usr/local/etc/rc.d/" + name
		content = "#!/bin/sh\n# boxpilot-cli\n# PROVIDE: boxpilot_cli\n# REQUIRE: NETWORKING\n. /etc/rc.subr\nname=boxpilot_cli\nrcvar=boxpilot_cli_enable\nstart_cmd=bp_start\nstop_cmd=bp_stop\nbp_start() { " + cmd + " start; }\nbp_stop() { " + cmd + " stop; }\nload_rc_config $name\nrun_rc_command \"$1\"\n"
		change = func(enable bool) error {
			v := "NO"
			if enable {
				v = "YES"
			}
			return tool("sysrc", name+"_enable="+v)
		}
	case "openbsd":
		path = "/etc/rc.d/" + name
		content = "#!/bin/ksh\n# boxpilot-cli\ndaemon='" + exe + "'\n. /etc/rc.d/rc.subr\nrc_start() { " + cmd + " start; }\nrc_stop() { " + cmd + " stop; }\nrc_check() { " + cmd + " status --require-running; }\nrc_cmd \"$1\"\n"
		change = func(enable bool) error {
			v := "disable"
			if enable {
				v = "enable"
			}
			return tool("rcctl", v, name)
		}
	default:
		if _, e := exec.LookPath("rc-update"); e != nil {
			return "", errors.New("no supported service manager")
		}
	}
	if action == "plan" {
		return content, nil
	}
	b, e := os.ReadFile(path)
	if action == "status" {
		return fmt.Sprintf("%s installed=%t", path, e == nil), nil
	}
	if e == nil && !strings.Contains(string(b), "# boxpilot-cli\n") {
		return "", errors.New("foreign startup script")
	}
	if action == "disable" || action == "remove" {
		if e = change(false); e == nil && action == "remove" {
			e = os.Remove(path)
		}
		return path, e
	}
	if e = store.Atomic(path, []byte(content), 0755); e == nil && action == "enable" {
		e = change(true)
	}
	return path, e
}
