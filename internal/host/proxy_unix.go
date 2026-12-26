//go:build !windows

package host

import (
	"errors"

	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

func SystemProxy(s store.Store, action string, port int) (string, error) {
	if action == "disable" {
		return "", nil
	}
	return "", errors.New("WinINET integration is only available on Windows")
}
