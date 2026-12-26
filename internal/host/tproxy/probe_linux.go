package tproxy

import (
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func admin() bool {
	b, _ := os.ReadFile("/proc/self/status")
	for _, s := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(s, "CapEff:"); ok {
			n, _ := strconv.ParseUint(strings.TrimSpace(v), 16, 64)
			return n&(1<<unix.CAP_NET_ADMIN) != 0
		}
	}
	return false
}

func tunAvailable() (bool, string) {
	if !admin() {
		return false, "requires CAP_NET_ADMIN"
	}
	f, e := os.OpenFile("/dev/net/tun", os.O_RDWR, 0)
	if e != nil {
		return false, e.Error()
	}
	defer f.Close()
	if _, e := unix.IoctlGetInt(int(f.Fd()), unix.TUNGETFEATURES); e != nil {
		return false, e.Error()
	}
	return true, "TUN device ready"
}
