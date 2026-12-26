//go:build !windows

package host

import "errors"

func windowsStartup(string, string, string, bool) (string, error) { return "", errors.ErrUnsupported }
