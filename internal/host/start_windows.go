package host

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func windowsStartup(exe, dir, action string, maintenance bool) (string, error) {
	if strings.ContainsAny(exe+dir, "\"\n") {
		return "", errors.New("invalid task path")
	}
	line := fmt.Sprintf(`"%s" --data-dir "%s"`, exe, dir)
	if maintenance {
		name := "BoxPilot CLI maintenance"
		line += " maintenance run --due"
		switch action {
		case "plan":
			return line, nil
		case "status":
			b, e := exec.Command("schtasks.exe", "/Query", "/TN", name).CombinedOutput()
			return string(b), e
		case "remove", "disable":
			return name, tool("schtasks.exe", "/Delete", "/TN", name, "/F")
		default:
			return name, tool("schtasks.exe", "/Create", "/SC", "MINUTE", "/MO", "5", "/TN", name, "/TR", line, "/IT")
		}
	}
	line += " start"
	if action == "plan" {
		return line, nil
	}
	flags := uint32(registry.QUERY_VALUE)
	if action != "status" {
		flags |= registry.SET_VALUE
	}
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, flags)
	if e != nil {
		return "", e
	}
	defer k.Close()
	const name = "BoxPilot CLI"
	old, _, e := k.GetStringValue(name)
	if e != nil && !errors.Is(e, registry.ErrNotExist) {
		return "", e
	}
	if action == "status" {
		return old, nil
	}
	if old != "" && old != line {
		return "", errors.New("logon entry is owned by a different installation")
	}
	if action == "remove" || action == "disable" {
		if old == "" {
			return "disabled", nil
		}
		return "disabled", k.DeleteValue(name)
	}
	if len(line) > 260 {
		return "", errors.New("startup command too long")
	}
	return "enabled for current user", k.SetStringValue(name, line)
}
