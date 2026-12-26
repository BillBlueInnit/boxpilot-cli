package tproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/host"
	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
	"github.com/BillBlueInnit/boxpilot-cli/internal/store"
)

// The journal lives outside the user's profile. Persist intent before each
// change so that a separate guard can unwind after an interrupted apply.
var journal = store.Store{Dir: "/run/boxpilot-cli"}

const stateFile = "tproxy.json"

type Lease struct {
	Plan  Plan   `json:"plan"`
	Owner string `json:"owner"`
	ID    string `json:"id"`
	PID   int    `json:"pid"`
	Key   string `json:"identity"`
	Until int64  `json:"confirm_before"`
	Done  int    `json:"steps"`
}

type step struct {
	do   func() error
	undo func() error
}

func call(stdin, bin string, args ...string) func() error {
	return func() error { _, e := run(stdin, bin, args...); return e }
}

func remove(bin string, args ...string) func() error {
	return func() error {
		out, e := run("", bin, args...)
		for _, msg := range []string{"No such file", "No such process", "Cannot find device", "Bad rule (does a matching rule exist", "No chain/target/match", "FIB table does not exist"} {
			if strings.Contains(out, msg) {
				return nil
			}
		}
		return e
	}
}

func (p Plan) steps() []step {
	var steps []step
	for _, af := range p.families() {
		table := fmt.Sprint(p.Table)
		dst := "0.0.0.0/0"
		if af == "-6" {
			dst = "::/0"
		}
		for _, args := range [][]string{{"route", "local", dst, "dev", "lo", "table", table}, {"rule", "priority", table, "fwmark", "0x1ed5", "lookup", table}} {
			op := func(verb string) []string { return append([]string{af, args[0], verb}, args[1:]...) }
			steps = append(steps, step{call("", "ip", op("add")...), remove("ip", op("del")...)})
		}
		bin := xt(af)
		if slices.Contains(p.NAT, af) {
			for _, mark := range []string{"0x1ed4", "0x1ed5"} {
				rule := []string{"-m", "mark", "--mark", mark, "-m", "comment", "--comment", "boxpilot-cli", "-j", "RETURN"}
				steps = append(steps, step{call("", bin, append([]string{"-t", "nat", "-I", "OUTPUT", "1"}, rule...)...), remove(bin, append([]string{"-t", "nat", "-D", "OUTPUT"}, rule...)...)})
			}
		}
	}
	if p.Backend == "nft" {
		return append(steps, step{call(p.NFT(), "nft", "-f", "-"), remove("nft", "delete", "table", "inet", prefix)})
	}
	for _, af := range p.families() {
		bin := xt(af)
		steps = append(steps, step{call(p.Restore(af), bin+"-restore", "--noflush"), func() error {
			del := func(args ...string) error { return remove(bin, append([]string{"-t", "mangle"}, args...)...)() }
			err := errors.Join(del("-D", "OUTPUT", "-j", "BPCLI_OUT"), del("-D", "PREROUTING", "-i", "lo", "-j", "BPCLI_PRE"))
			if p.LAN != "" {
				err = errors.Join(err, del("-D", "PREROUTING", "-i", p.LAN, "-j", "BPCLI_PRE"))
			}
			for _, chain := range []string{"BPCLI_PRE", "BPCLI_OUT"} {
				if e := del("-X", chain); e != nil {
					err = errors.Join(err, del("-F", chain), del("-X", chain))
				}
			}
			return err
		}})
	}
	return steps
}

func readLease() (Lease, error) {
	var l Lease
	b, e := journal.Read(stateFile)
	if e == nil {
		e = store.Decode(b, &l)
	}
	return l, e
}

func Owned(owner string) (Lease, error) {
	l, e := readLease()
	if e == nil && l.Owner != owner {
		return Lease{}, errors.New("TProxy belongs to a different data directory")
	}
	return l, e
}

func approved(owner string, p Plan) bool {
	b, e := os.ReadFile(store.Store{Dir: owner}.Path("run/confirmed-plan.json"))
	if e != nil {
		return false
	}
	data, _ := json.Marshal(p)
	return bytes.Equal(data, b)
}

func Apply(owner string, p Plan, pid int, key string, timeout time.Duration) (Lease, error) {
	if runtime.GOOS != "linux" || !admin() || pid <= 1 || key == "" || host.Identity(pid) != key {
		return Lease{}, errors.New("TProxy requires Linux NET_ADMIN and a verified running core")
	}
	unlock, e := journal.Lock()
	if e != nil {
		return Lease{}, e
	}
	defer unlock()
	if _, e := readLease(); !os.IsNotExist(e) {
		return Lease{}, errors.New("existing TProxy lease, inspect status or repair")
	}
	if e = p.CheckFree(); e != nil {
		return Lease{}, e
	}
	if approved(owner, p) {
		timeout = 0
	}
	l := Lease{Plan: p, Owner: owner, ID: model.Token(), PID: pid, Key: key, Until: time.Now().Add(timeout).Unix()}
	if e = journal.JSON(stateFile, l); e != nil {
		return l, e
	}
	exe, e := os.Executable()
	if e == nil {
		_, e = host.Detached(journal.Path("guard.log"), exe, "__guard", l.ID)
	}
	if e != nil {
		return l, errors.Join(e, cleanup(l))
	}
	ready := journal.Path("guard-" + l.ID)
	defer os.Remove(ready)
	for n := 0; ; n++ {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if n >= 100 {
			return l, errors.Join(errors.New("rollback guard not ready"), cleanup(l))
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, s := range p.steps() {
		l.Done++
		if e = journal.JSON(stateFile, l); e == nil {
			e = s.do()
		}
		if e != nil {
			l.Done--
			return l, errors.Join(e, cleanup(l))
		}
	}
	if e = l.Verify(); e != nil {
		return l, errors.Join(e, cleanup(l))
	}
	if timeout == 0 {
		l.Until = 0
	} else {
		l.Until = time.Now().Add(timeout).Unix()
	}
	if e = journal.JSON(stateFile, l); e != nil {
		return l, errors.Join(e, cleanup(l))
	}
	return l, nil
}

func (l Lease) Verify() error {
	if l.Key == "" || host.Identity(l.PID) != l.Key {
		return errors.New("core exited")
	}
	for _, af := range l.Plan.families() {
		r, e := run("", "ip", af, "rule", "show")
		if e != nil {
			return e
		}
		if !strings.Contains(r, "0x1ed5") || !strings.Contains(r, fmt.Sprint(l.Plan.Table)) {
			return errors.New("policy missing")
		}
		r, e = run("", "ip", af, "route", "show", "table", fmt.Sprint(l.Plan.Table))
		if e != nil {
			return e
		}
		if !strings.Contains(r, "dev lo") {
			return errors.New("loopback route missing")
		}
		if l.Plan.Backend == "iptables" {
			s, e := run("", xt(af), "-t", "mangle", "-S")
			if e != nil {
				return e
			}
			if !strings.Contains(s, "-j BPCLI_OUT") || !strings.Contains(s, "-j BPCLI_PRE") || !strings.Contains(s, "-j TPROXY") {
				return errors.New("missing transparent chains")
			}
		}
	}
	if l.Plan.Backend == "nft" {
		s, e := run("", "nft", "list", "table", "inet", prefix)
		if e != nil {
			return e
		}
		if !strings.Contains(s, "tproxy") || !strings.Contains(s, "hook output") {
			return errors.New("missing nft hooks")
		}
	}
	return nil
}

func cleanup(l Lease) error {
	steps := l.Plan.steps()
	if l.Done < 0 || l.Done > len(steps) {
		return errors.New("network tools changed; inspect TProxy journal")
	}
	steps = steps[:l.Done]
	slices.Reverse(steps)
	var err error
	for _, s := range steps {
		err = errors.Join(err, s.undo())
	}
	if err != nil {
		return fmt.Errorf("incomplete TProxy rollback: %w", err)
	}
	return os.Remove(journal.Path(stateFile))
}

func Release(owner string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	if _, e := os.Stat(journal.Path(stateFile)); os.IsNotExist(e) {
		return nil
	}
	unlock, e := journal.Lock()
	if e != nil {
		return e
	}
	defer unlock()
	l, e := Owned(owner)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	return cleanup(l)
}

func Confirm(owner, id string) error {
	unlock, e := journal.Lock()
	if e != nil {
		return e
	}
	defer unlock()
	l, e := Owned(owner)
	if e != nil {
		return e
	}
	if l.ID != id || l.Until <= time.Now().Unix() {
		return errors.New("invalid or expired confirmation")
	}
	if e = l.Verify(); e != nil {
		return e
	}
	l.Until = 0
	b, _ := json.Marshal(l.Plan)
	if e = (store.Store{Dir: owner}).Write("run/confirmed-plan.json", b); e != nil {
		return e
	}
	return journal.JSON(stateFile, l)
}

func Guard(id string) error {
	if runtime.GOOS != "linux" || !admin() {
		return errors.New("Linux NET_ADMIN required")
	}
	lease, e := readLease()
	if e != nil || id != lease.ID {
		return errors.New("missing lease")
	}
	if e = journal.Write("guard-"+lease.ID, []byte("ready")); e != nil {
		return e
	}
	for {
		time.Sleep(time.Second)
		l, e := readLease()
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil {
			return e
		}
		if l.ID != id {
			return nil
		}
		if l.Until > 0 && time.Now().Unix() >= l.Until || host.Identity(l.PID) != l.Key {
			unlock, e := journal.Lock()
			if e != nil {
				continue
			}
			l, e = readLease()
			if e == nil && l.ID == id && (l.Until > 0 && time.Now().Unix() >= l.Until || host.Identity(l.PID) != l.Key) {
				e = cleanup(l)
				if e == nil && host.Identity(l.PID) == l.Key {
					e = host.Term(l.PID)
				}
				unlock()
				return e
			}
			unlock()
		}
	}
}
