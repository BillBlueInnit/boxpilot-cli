//go:build !linux && !windows

package tproxy

func admin() bool { return false }

func tunAvailable() (bool, string) { return false, "Linux required" }
