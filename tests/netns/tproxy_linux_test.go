//go:build linux

// Run only under the dedicated CI wrapper in a fresh mount/network namespace.
package netns_test

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTransparent(t *testing.T) {
	if os.Getenv("BOXPILOT_ISOLATED_NETNS") != "1" {
		t.Skip("requires disposable Linux network and mount namespaces")
	}
	if os.Getuid() != 0 {
		t.Fatal("test needs namespace root")
	}
	first, err := exec.Command("ip", "-o", "link", "show").Output()
	if err != nil || strings.Count(string(first), "\n") != 1 || !strings.Contains(string(first), "lo:") {
		t.Fatal("expected a fresh network namespace")
	}
	exe, core := os.Getenv("BOXPILOT_TEST_BIN"), os.Getenv("SING_BOX")
	if !filepath.IsAbs(exe) || !filepath.IsAbs(core) {
		t.Fatal("absolute test binary paths required")
	}
	t.Setenv("BOXPILOT_CLI_DATA_DIR", t.TempDir())
	run := func(cmd string, args ...string) string {
		t.Helper()
		b, e := exec.Command(cmd, args...).CombinedOutput()
		if e != nil {
			logs, _ := os.ReadFile(filepath.Join(os.Getenv("BOXPILOT_CLI_DATA_DIR"), "run", "sing-box.log"))
			t.Fatalf("%s %v: %s %v\n%s", cmd, args, b, e, logs)
		}
		return string(b)
	}
	bp := func(args ...string) string { t.Helper(); return run(exe, args...) }
	run("ip", "link", "set", "lo", "up")
	run("ip", "link", "add", "dummy0", "type", "dummy")
	run("ip", "addr", "add", "192.0.2.1/24", "dev", "dummy0")
	run("ip", "link", "set", "dummy0", "up")
	run("ip", "route", "add", "default", "dev", "dummy0")
	run("ip", "route", "add", "blackhole", "198.51.100.0/24", "table", "100")
	// An inbound TCP service on an arbitrary port must still reach its client.
	// Use a second namespace so the destination is neither local nor RFC1918.
	if os.Getenv("BOXPILOT_TEST_REPLY") == "1" {
		run("ip", "netns", "add", "bpclient")
		t.Cleanup(func() { _ = exec.Command("ip", "netns", "del", "bpclient").Run() })
		run("ip", "link", "add", "lan0", "type", "veth", "peer", "name", "client0")
		run("ip", "link", "set", "client0", "netns", "bpclient")
		run("ip", "addr", "add", "198.51.100.1/24", "dev", "lan0")
		run("ip", "link", "set", "lan0", "up")
		run("ip", "-n", "bpclient", "addr", "add", "198.51.100.2/24", "dev", "client0")
		run("ip", "-n", "bpclient", "link", "set", "client0", "up")
	}
	// A tiny HTTP CONNECT proxy proves that a transparent TCP flow crossed the
	// real core. The documentation address has no listener or external route.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, e := listener.Accept()
			if e != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(10 * time.Second))
				r := bufio.NewReader(conn)
				req, e := http.ReadRequest(r)
				if e != nil || req.Method != "CONNECT" {
					return
				}
				fmt.Fprint(conn, "HTTP/1.1 200 OK\n\n")
				if _, e = http.ReadRequest(r); e == nil {
					fmt.Fprint(conn, "HTTP/1.1 200 OK\nContent-Length: 6\nConnection: close\n\nprobed")
				}
			}()
		}
	}()
	bp("init", "--non-interactive", "--core", core, "--access", "auto", "--fallback", "proxy", "--preset", "custom")
	dns, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer dns.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, e := dns.ReadFrom(buf)
			if e != nil {
				return
			}
			if n < 17 {
				continue
			}
			end := 12
			for end < n && buf[end] != 0 {
				end += int(buf[end]) + 1
			}
			end += 5
			if end > n {
				continue
			}
			reply := append([]byte{}, buf[:end]...)
			reply[2] = 0x81
			reply[3] = 0x80
			reply[10] = 0
			reply[11] = 0
			binary.BigEndian.PutUint16(reply[6:], 1)
			reply = append(reply, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 203, 0, 113, 42)
			_, _ = dns.WriteTo(reply, addr)
		}
	}()
	bp("config", "set", "direct_dns", "udp://"+dns.LocalAddr().String())
	if os.Getenv("BOXPILOT_TEST_IPV6") == "1" {
		bp("config", "set", "ipv6", "true")
	}
	file := filepath.Join(t.TempDir(), "links")
	if err = os.WriteFile(file, []byte("http://"+listener.Addr().String()+"#fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	bp("node", "import", "--file", file)
	t.Cleanup(func() { _ = exec.Command(exe, "stop").Run() })
	var status struct {
		ID     string `json:"confirm_id"`
		Active string
	}
	resp := bp("start", "--json")
	if e := json.Unmarshal([]byte(resp), &status); e != nil || status.ID == "" || status.Active != "tproxy" {
		t.Fatalf("%v %s", e, resp)
	}
	bp("tproxy", "status")
	bp("tproxy", "confirm", status.ID)
	if os.Getenv("BOXPILOT_TEST_REPLY") == "1" {
		addr, err := net.Listen("tcp4", "198.51.100.1:22222")
		if err != nil {
			t.Fatal(err)
		}
		defer addr.Close()
		go func() {
			conn, e := addr.Accept()
			if e != nil {
				return
			}
			defer conn.Close()
			fmt.Fprint(conn, "reply-ok\n")
		}()
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		run("ip", "netns", "exec", "bpclient", "env", "BP_REPLY_CLIENT=1", self, "-test.run=^TestReplyClient$")
	}
	client := http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{}}
	r, e := client.Get("http://203.0.113.101:18080")
	if e != nil {
		t.Fatal(e)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(b) != "probed" {
		t.Fatal("proxy was not reached")
	}
	bp("mode", "direct")
	query := []byte{0x50, 0x12, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 5, 'p', 'r', 'o', 'b', 'e', 7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 0, 0, 1, 0, 1}
	targets := []string{"192.168.50.10:53"}
	if os.Getenv("BOXPILOT_TEST_IPV6") == "1" {
		run("ip", "-6", "addr", "add", "2001:db8:1234::1/64", "dev", "dummy0", "nodad")
		run("ip", "-6", "route", "add", "default", "dev", "dummy0")
		targets = append(targets, "[fd00:42::2]:53")
	}
	for _, dst := range targets {
		conn, e := net.Dial("udp", dst)
		if e != nil {
			t.Fatal(e)
		}
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = conn.Write(query)
		response := make([]byte, 1024)
		n, e := conn.Read(response)
		conn.Close()
		if e != nil || n < 16 || response[n-1] != 42 {
			t.Fatalf("private DNS %s %v %x", dst, e, response[:n])
		}
	}
	bp("stop")
	bp("stop")
	if !strings.Contains(run("ip", "route", "show", "table", "100"), "198.51.100.0/24") {
		t.Fatal("touched foreign rule")
	}
	if strings.Contains(run("ip", "rule", "show"), "0x1ed5") {
		t.Fatal("mark left installed")
	}
	// Force a new confirmation by choosing another port. No confirmation should
	// leave any policy rule behind, even after the initiating command exits.
	bp("config", "set", "tproxy_port", "17893")
	bp("tproxy", "apply", "--confirm-within", "15s")
	time.Sleep(19 * time.Second)
	if strings.Contains(run("ip", "rule", "show"), "0x1ed5") {
		t.Fatal("guard did not roll back")
	}
	bp("config", "set", "tproxy_port", "7893")
	var rec struct {
		PID     int
		State   string
		Confirm string `json:"confirm_id"`
	}
	if err = json.Unmarshal([]byte(bp("start", "--json")), &rec); err != nil || rec.PID < 2 || rec.Confirm != "" || rec.State != "running" {
		t.Fatal("expected confirmed restart", rec, err)
	}
	proc, err := os.FindProcess(rec.PID)
	if err != nil {
		t.Fatal(err)
	}
	if err = proc.Kill(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * time.Second)
	if strings.Contains(run("ip", "rule", "show"), "0x1ed5") {
		t.Fatal("crash left policy route")
	}
	run("ip", "rule", "add", "priority", "20165", "fwmark", "0x1ed5", "lookup", "100")
	if err = exec.Command(exe, "start").Run(); err == nil {
		t.Fatal("ignored policy conflict")
	}
	if !strings.Contains(run("ip", "rule", "show"), "0x1ed5") {
		t.Fatal("removed foreign policy")
	}
	run("ip", "rule", "del", "priority", "20165", "fwmark", "0x1ed5", "lookup", "100")
}

func TestReplyClient(t *testing.T) {
	if os.Getenv("BP_REPLY_CLIENT") != "1" {
		t.Skip("started by TestTransparent")
	}
	conn, e := net.DialTimeout("tcp4", "198.51.100.1:22222", 4*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	v, e := bufio.NewReader(conn).ReadString('\n')
	if e != nil || v != "reply-ok\n" {
		t.Fatal(v, e)
	}
}
