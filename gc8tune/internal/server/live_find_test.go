package server

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// cmdPort is a simulated ECU that keeps the command byte of every request
// written to it, so that a test can say what was sent.
type cmdPort struct {
	*ssm.SimECU
	mu   sync.Mutex
	cmds []byte
	shut bool
}

func (p *cmdPort) Write(b []byte) (int, error) {
	if len(b) > 4 && b[0] == 0x80 {
		p.mu.Lock()
		p.cmds = append(p.cmds, b[4])
		p.mu.Unlock()
	}
	return p.SimECU.Write(b)
}

func (p *cmdPort) Close() error {
	p.mu.Lock()
	p.shut = true
	p.mu.Unlock()
	return p.SimECU.Close()
}

func (p *cmdPort) sent() ([]byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.cmds...), p.shut
}

// findPorts stands for the serial ports of a Windows machine with the tuner
// paired: the tuner's outgoing port answers, its incoming port opens but
// nothing answers, a port of another device cannot be opened, and a
// Bluetooth port whose device is out of reach takes long to open.
type findPorts struct {
	mu     sync.Mutex
	opened map[string][]*cmdPort
	slow   chan struct{}
	answer map[string]bool
}

func newFindPorts(answer ...string) *findPorts {
	f := &findPorts{opened: map[string][]*cmdPort{}, slow: make(chan struct{}), answer: map[string]bool{}}
	for _, n := range answer {
		f.answer[n] = true
	}
	return f
}

func (f *findPorts) list() []string { return []string{"COM3", "COM4", "COM5", "COM6"} }

func (f *findPorts) open(name string) (ssm.Port, error) {
	switch name {
	case "COM5":
		return nil, errors.New("made-up fault: access is denied")
	case "COM6":
		<-f.slow
	}
	p := &cmdPort{SimECU: ssm.NewSimECU()}
	p.Echo = true
	p.Mute = !f.answer[name]
	f.mu.Lock()
	f.opened[name] = append(f.opened[name], p)
	f.mu.Unlock()
	return p, nil
}

func (f *findPorts) ports(name string) []*cmdPort {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*cmdPort(nil), f.opened[name]...)
}

type findReply struct {
	Results []struct {
		Port     string `json:"port"`
		Answered bool   `json:"answered"`
		ROMID    string `json:"romId"`
		Note     string `json:"note"`
	} `json:"results"`
	Found string `json:"found"`
	Note  string `json:"note"`
}

type portsReply struct {
	Ports []struct {
		Name string `json:"name"`
		Sim  bool   `json:"sim"`
	} `json:"ports"`
	Last string `json:"last"`
	Note string `json:"note"`
}

// "Find the tuner" asks every port at once for the ECU's identification,
// and nothing else. The one port an ECU answers on is chosen and kept for
// next time; every other port says why it was not it; a port that takes
// long to open does not hold up the answer beyond the wait.
func TestFindTheTunerAsksEveryPortToIdentifyAndNothingElse(t *testing.T) {
	ports := newFindPorts("COM4")
	defer close(ports.slow)
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.ListPorts = ports.list
		cfg.ProbeWait = 3500 * time.Millisecond
	})
	var got findReply
	began := time.Now()
	a.must("POST", "/api/live/find", nil, &got)
	if took := time.Since(began); took > 6*time.Second {
		t.Errorf("the search took %s; a slow port should hold it up no longer than the wait", took)
	}
	if got.Found != "COM4" || !strings.Contains(got.Note, "COM4") {
		t.Fatalf("found %q (%q), want COM4", got.Found, got.Note)
	}
	if len(got.Results) != 4 {
		t.Fatalf("results: %+v", got.Results)
	}
	notes := map[string]string{}
	for _, r := range got.Results {
		notes[r.Port] = r.Note
		if r.Answered != (r.Port == "COM4") {
			t.Errorf("%s: answered %v", r.Port, r.Answered)
		}
		if r.Port == "COM4" && r.ROMID != "1604680405" {
			t.Errorf("COM4: firmware id %q", r.ROMID)
		}
	}
	if !strings.Contains(notes["COM3"], "nothing answered") || !strings.Contains(notes["COM5"], "access is denied") || !strings.Contains(notes["COM6"], "no answer within") {
		t.Errorf("notes per port: %q", notes)
	}
	// Only "identify" was sent, to every port that opened, and each was
	// closed again.
	for _, name := range []string{"COM3", "COM4"} {
		ps := ports.ports(name)
		if len(ps) != 1 {
			t.Fatalf("%s was opened %d times", name, len(ps))
		}
		cmds, shut := ps[0].sent()
		if len(cmds) == 0 || !shut {
			t.Errorf("%s: requests %x, closed %v", name, cmds, shut)
		}
		for _, c := range cmds {
			if c != 0xBF {
				t.Errorf("%s: a request other than identify was sent: %#x", name, c)
			}
		}
		if ps[0].Refused != 0 {
			t.Errorf("%s: %d refused requests", name, ps[0].Refused)
		}
	}
	// The port is remembered and offered first next time; the simulated
	// car was not asked.
	var pr portsReply
	a.must("GET", "/api/live/ports", nil, &pr)
	if pr.Last != "COM4" || pr.Note != "" {
		t.Errorf("ports: last %q, note %q", pr.Last, pr.Note)
	}
	if mem, _ := a.sv.liveMemory(); mem.LastPort != "COM4" {
		t.Errorf("remembered port %q", mem.LastPort)
	}
}

// Two ports that answer: the owner chooses, and nothing is remembered.
func TestFindTheTunerWithTwoAnsweringPortsChoosesNone(t *testing.T) {
	ports := newFindPorts("COM3", "COM4")
	close(ports.slow)
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.ListPorts = ports.list
		cfg.ProbeWait = 3 * time.Second
	})
	var got findReply
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "" || !strings.Contains(got.Note, "more than one port (COM3, COM4") {
		t.Errorf("found %q (%q)", got.Found, got.Note)
	}
	if mem, _ := a.sv.liveMemory(); mem.LastPort != "" {
		t.Errorf("a port was remembered: %q", mem.LastPort)
	}
}

// While the link is up its port is in use: the search is refused, and the
// link is left alone.
func TestFindTheTunerIsRefusedWhileConnected(t *testing.T) {
	ports := newFindPorts("COM4")
	close(ports.slow)
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.ListPorts = ports.list
	})
	connectAndWait(t, a, "COM4")
	code, msg := a.errorOf("POST", "/api/live/find", nil)
	if code != 409 || !strings.Contains(msg, "disconnect first") {
		t.Errorf("find while connected: %d %q", code, msg)
	}
	if n := len(ports.ports("COM3")); n != 0 {
		t.Errorf("COM3 was opened %d times while the link was up", n)
	}
	waitForPolls(t, a, 2)
}

// A port that opens only after the search has reported is closed without a
// request. (Codex's reproduction from its review of the reconnect code,
// companion repository 9d32698, with its positive control.)
func TestIndependentFindDoesNotWriteAfterReportingTimeout(t *testing.T) {
	for _, delayed := range []bool{false, true} {
		name := map[bool]string{false: "normal", true: "late_open"}[delayed]
		t.Run(name, func(t *testing.T) {
			p := &cmdPort{SimECU: ssm.NewSimECU()}
			release := make(chan struct{})
			a := newAppWith(t, func(cfg *Config) {
				cfg.ListPorts = func() []string { return []string{"COM7"} }
				cfg.ProbeWait = 100 * time.Millisecond
				cfg.OpenPort = func(string) (ssm.Port, error) {
					if delayed {
						<-release
					}
					return p, nil
				}
			})
			var reply findReply
			a.must("POST", "/api/live/find", nil, &reply)
			before, _ := p.sent()
			close(release)
			if !within(time.Second, func() bool { _, closed := p.sent(); return closed }) {
				t.Fatal("returned handle was not closed")
			}
			after, _ := p.sent()
			t.Logf("found=%q, commands before HTTP result=%x, after releasing opener=%x", reply.Found, before, after)
			if delayed {
				if reply.Found != "" || len(before) != 0 || len(after) != 0 {
					t.Error("expired discovery sent a request after it returned")
				}
			} else if reply.Found != "COM7" || len(after) != 1 || after[0] != 0xbf {
				t.Fatal("positive control failed")
			}
		})
	}
}

// A port that opened in time but had not answered when the search reported
// gets no second request: the one that was out stays the only one, and the
// port is closed.
func TestASearchThatHasReportedSendsNoSecondRequest(t *testing.T) {
	p := &cmdPort{SimECU: ssm.NewSimECU()}
	p.Mute = true
	a := newAppWith(t, func(cfg *Config) {
		cfg.ListPorts = func() []string { return []string{"COM7"} }
		cfg.ProbeWait = 300 * time.Millisecond
		cfg.OpenPort = func(string) (ssm.Port, error) { return p, nil }
	})
	var reply findReply
	a.must("POST", "/api/live/find", nil, &reply)
	if reply.Found != "" || len(reply.Results) != 1 || reply.Results[0].Answered {
		t.Fatalf("a port that says nothing was reported as %+v", reply)
	}
	if !strings.Contains(reply.Results[0].Note, "nothing more is sent to it") {
		t.Errorf("the note does not say that nothing more is sent: %q", reply.Results[0].Note)
	}
	// The request that was out is waited for (1.2 s); the second try the
	// client would make then is refused, and the port is closed.
	if !within(4*time.Second, func() bool { _, closed := p.sent(); return closed }) {
		t.Fatal("the port was not closed")
	}
	if sent, _ := p.sent(); len(sent) != 1 || sent[0] != 0xbf {
		t.Errorf("requests sent to a port the search had reported on: %x, want the one identify request that was out", sent)
	}
}
