package server

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"gc8tune/internal/ssm"
)

// defaultProbeWait is how long "Find the tuner" waits for one port. Opening
// the outgoing Bluetooth port of a tuner that is not in reach makes Windows
// try to reach it first, which can take this long.
const defaultProbeWait = 20 * time.Second

// probeResult is what one port did when it was asked to identify the ECU.
type probeResult struct {
	Port     string `json:"port"`
	Answered bool   `json:"answered"`
	ROMID    string `json:"romId,omitempty"`
	SSMID    string `json:"ssmId,omitempty"`
	Note     string `json:"note,omitempty"`
}

type findAnswer struct {
	Results []probeResult `json:"results"`
	// Found is the one port an ECU answered on; empty when none did, or
	// more than one did.
	Found string `json:"found,omitempty"`
	Note  string `json:"note"`
}

// errLinkBusy refuses to look for the tuner while the live link holds a port.
var errLinkBusy = errors.New("disconnect first: while the live link is connected or trying to connect, its port is in use, and asking the other ports would hold up nothing but could take over the port of the link")

// findTuner asks every serial port of the machine, at the same time, for
// the ECU's identification: the one request of the protocol that only
// identifies, the same one Connect begins with. Nothing else is sent. The
// port an ECU answers on is remembered for next time when it is the only
// one. The link must be off; Connect waits until the search is over.
func (sv *Server) findTuner() (findAnswer, error) {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	if st := sv.live.status().State; st != "off" {
		return findAnswer{}, errLinkBusy
	}
	var names []string
	for _, p := range sv.listPorts() {
		if !p.Sim {
			names = append(names, p.Name)
		}
	}
	out := findAnswer{Results: []probeResult{}}
	if len(names) == 0 {
		out.Note = "No serial port is listed. Pair the tuner in the Windows Bluetooth settings (with the ignition on and the tuner plugged in), then look again."
		return out, nil
	}
	wait := sv.cfg.ProbeWait
	if wait <= 0 {
		wait = defaultProbeWait
	}
	results := make(chan probeResult, len(names))
	for _, n := range names {
		go func(name string) { results <- sv.probe(name, wait) }(n)
	}
	for range names {
		out.Results = append(out.Results, <-results)
	}
	sort.Slice(out.Results, func(i, j int) bool { return out.Results[i].Port < out.Results[j].Port })
	var answered []string
	for _, r := range out.Results {
		if r.Answered {
			answered = append(answered, r.Port)
		}
	}
	switch len(answered) {
	case 0:
		out.Note = "No port answered. Check that the ignition is on, that the tuner is plugged into the diagnostic connector and paired, and that projectLAMBDA is closed (only one program can hold the port)."
	case 1:
		out.Found = answered[0]
		out.Note = fmt.Sprintf("The ECU answered on %s. It is chosen, and remembered for next time.", out.Found)
		sv.rememberPort(out.Found)
	default:
		out.Note = fmt.Sprintf("An ECU answered on more than one port (%s). Choose the one you mean.", strings.Join(answered, ", "))
	}
	return out, nil
}

// probe opens one port, asks for the identification and closes the port.
// A port that has not answered within wait is reported as such; it is
// closed when its opening or its request comes back.
func (sv *Server) probe(name string, wait time.Duration) probeResult {
	type got struct {
		info *ssm.ECUInfo
		err  error
	}
	ch := make(chan got, 1)
	go func() {
		p, err := sv.cfg.OpenPort(name)
		if err != nil {
			ch <- got{err: fmt.Errorf("could not be opened: %v", err)}
			return
		}
		defer p.Close()
		c := ssm.NewClient(p)
		c.Retries = 1
		info, err := c.Init()
		ch <- got{info: info, err: err}
	}()
	select {
	case g := <-ch:
		r := probeResult{Port: name}
		switch {
		case g.err == nil:
			r.Answered, r.ROMID, r.SSMID = true, g.info.ROMID, g.info.SSMID
		case errors.Is(g.err, ssm.ErrDamaged):
			r.Note = "something answered, but each answer arrived damaged (wrong checksum); look again, and if this port keeps doing it, check that the tuner sits firmly in the diagnostic connector"
		case errors.Is(g.err, ssm.ErrNoAnswer):
			r.Note = "opened, but nothing answered (the tuner's incoming port does this, and so does any port with no ECU behind it)"
		default:
			r.Note = g.err.Error()
		}
		return r
	case <-time.After(wait):
		return probeResult{Port: name, Note: fmt.Sprintf("no answer within %.0f s (a Bluetooth port whose device is out of reach can take this long to open); it is closed as soon as it lets go", wait.Seconds())}
	}
}

func (sv *Server) hFind(w http.ResponseWriter, r *http.Request) {
	out, err := sv.findTuner()
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, out)
}
