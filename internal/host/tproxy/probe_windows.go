package tproxy

import "golang.org/x/sys/windows"

func admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func tunAvailable() (bool, string) {
	if admin() {
		return true, "elevated token, driver checked on launch"
	}
	return false, "run in an elevated terminal to use TUN"
}
