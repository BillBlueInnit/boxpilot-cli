package host

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

const proxyJournal = "run/wininet.json"

const inetKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

type proxyState struct {
	Server   *string
	Enabled  *uint64
	Endpoint string
}

func notifyProxy() error {
	fn := windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")
	for _, option := range []uintptr{39, 37} {
		if ok, _, e := fn.Call(0, option, 0, 0); ok == 0 {
			return e
		}
	}
	return nil
}

func currentProxy(key registry.Key) (proxyState, error) {
	var v proxyState
	server, _, e := key.GetStringValue("ProxyServer")
	if e == nil {
		v.Server = &server
	} else if !errors.Is(e, registry.ErrNotExist) {
		return v, e
	}
	on, _, e := key.GetIntegerValue("ProxyEnable")
	if e == nil {
		v.Enabled = &on
	} else if !errors.Is(e, registry.ErrNotExist) {
		return v, e
	}
	return v, nil
}

// WinINET affects the current user. Never overwrite a change by another client.
func SystemProxy(s store.Store, action string, port int) (string, error) {
	b, readErr := s.Read(proxyJournal)
	if action == "disable" && os.IsNotExist(readErr) {
		return "not managed", nil
	}
	if readErr != nil && !os.IsNotExist(readErr) {
		return "", readErr
	}
	var before proxyState
	if readErr == nil {
		if e := store.Decode(b, &before); e != nil {
			return "", e
		}
	}
	access := uint32(registry.QUERY_VALUE)
	if action != "status" {
		access |= registry.SET_VALUE
	}
	key, e := registry.OpenKey(registry.CURRENT_USER, inetKey, access)
	if e != nil {
		return "", e
	}
	defer key.Close()
	now, e := currentProxy(key)
	if e != nil {
		return "", e
	}
	enabled := now.Enabled != nil && *now.Enabled == 1
	owned := readErr == nil && now.Server != nil && *now.Server == before.Endpoint
	if action == "status" {
		return fmt.Sprintf("manual_proxy=%t managed=%t", enabled, owned), nil
	}
	if action == "enable" {
		endpoint := fmt.Sprintf("127.0.0.1:%d", port)
		if owned && enabled && before.Endpoint == endpoint {
			return endpoint, nil
		}
		if readErr == nil {
			return "", errors.New("restore previous managed proxy first")
		}
		if enabled {
			return "", errors.New("another manual proxy is active; refusing to replace it")
		}
		now.Endpoint = endpoint
		if e = s.JSON(proxyJournal, now); e != nil {
			return "", e
		}
		if e = key.SetStringValue("ProxyServer", endpoint); e != nil {
			_ = os.Remove(s.Path(proxyJournal))
			return "", e
		}
		if e = key.SetDWordValue("ProxyEnable", 1); e == nil {
			e = notifyProxy()
		}
		if e != nil {
			_, restore := SystemProxy(s, "disable", 0)
			return "", errors.Join(e, restore)
		}
		return endpoint, nil
	}
	if !owned {
		if e = os.Remove(s.Path(proxyJournal)); e != nil {
			return "", e
		}
		return "external changes preserved", nil
	}
	del := func(k string) error {
		e := key.DeleteValue(k)
		if errors.Is(e, registry.ErrNotExist) {
			return nil
		}
		return e
	}
	if before.Enabled == nil {
		e = del("ProxyEnable")
	} else {
		e = key.SetDWordValue("ProxyEnable", uint32(*before.Enabled))
	}
	if e != nil {
		return "", e
	}
	if before.Server == nil {
		e = del("ProxyServer")
	} else {
		e = key.SetStringValue("ProxyServer", *before.Server)
	}
	if e != nil {
		return "", e
	}
	if e = notifyProxy(); e != nil {
		return "", e
	}
	return "restored", os.Remove(s.Path(proxyJournal))
}
