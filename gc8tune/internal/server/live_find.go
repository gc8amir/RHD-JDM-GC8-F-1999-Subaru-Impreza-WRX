package server

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"gc8tune/internal/ssm"
)

// defaultProbeWait is how long "Find the tuner" waits for one port. Opening
// the outgoing Bluetooth port of a tuner that is not in reach makes Windows
// try to reach it first, which can take this long.
const defaultProbeWait = 20 * time.Second

// defaultProbeCloseWait is how long the search waits for a port it opened
// to be closed again before it reports on it. Until the port is closed,
// Connect cannot open it.
const defaultProbeCloseWait = 5 * time.Second

// probeResult is what one port did when it was asked to identify the ECU.
type probeResult struct {
	Port     string `json:"port"`
	Answered bool   `json:"answered"`
	ROMID    string `json:"romId,omitempty"`
	SSMID    string `json:"ssmId,omitempty"`
	Note     string `json:"note,omitempty"`
	// Held is set when the search opened the port and had not got it
	// closed again when it reported.
	Held bool `json:"held,omitempty"`
	// Skipped is set for the port of the wideband controller: the search
	// did not open it.
	Skipped bool `json:"skipped,omitempty"`
	// at is what Windows' records said of the port, for a port that
	// answered, while it was still open on the ECU's answer.
	at portIdentity
}

type findAnswer struct {
	Results []probeResult `json:"results"`
	// Found is the one port an ECU answered on; empty when none did, when
	// more than one did, when Windows' records of it changed during the
	// search, and when, for a port they listed as one of Windows'
	// Bluetooth serial ports before the search, they did not say what it
	// was while the ECU answered.
	Found string `json:"found,omitempty"`
	// FoundDevice is the Bluetooth device Windows listed Found as the
	// outgoing port of while the ECU answered on it, when it did.
	FoundDevice string `json:"foundDevice,omitempty"`
	Note        string `json:"note"`
}

// errLinkBusy refuses to look for the tuner while the live link holds a port.
var errLinkBusy = errors.New("disconnect first: while the live link is connected or trying to connect, its port is in use, and asking the other ports would hold up nothing but could take over the port of the link")

// findTuner asks every serial port of the machine, at the same time, for
// the ECU's identification: the one request of the protocol that only
// identifies, the same one Connect begins with. Nothing else is sent. The
// port a wideband controller holds is not opened: the answer lists it as
// skipped. The port an ECU answers on is remembered for next time when it
// is the only one. The link must be off; Connect waits until the search is
// over, and the start of the wideband controller is refused until then.
func (sv *Server) findTuner() (findAnswer, error) {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	if st := sv.live.status().State; st != "off" {
		return findAnswer{}, errLinkBusy
	}
	// The start of the wideband controller is refused from now until the
	// search is over (see startController): finding is set before the
	// search is counted.
	sv.finding.Store(true)
	sv.searches.Add(1)
	defer sv.finding.Store(false)
	var names []string
	incoming := map[string]bool{}
	// What Windows' records say of the ports before any is opened. Those of
	// a port the ECU answers on are read again while that port is still
	// open on the answer (see probe and bindIdentity); records read once a
	// port has been closed again say nothing of the device that answered.
	listed, inv := sv.portList()
	out := findAnswer{Results: []probeResult{}}
	only := ""
	for _, p := range listed {
		if p.Sim {
			continue
		}
		if how := sv.live.held(p.Name); how != "" {
			out.Results = append(out.Results, probeResult{Port: p.Name, Skipped: true,
				Note: "not asked: it " + how + ", so it was not opened and nothing was sent to it"})
			only = how
			continue
		}
		names = append(names, p.Name)
		incoming[p.Name] = p.Bluetooth == btIncoming
	}
	if len(names) == 0 {
		out.Note = "No serial port is listed. Pair the tuner in the Windows Bluetooth settings (with the ignition on and the tuner plugged in), then look again."
		if len(out.Results) == 1 {
			out.Note = "No port was asked: the only serial port listed " + only + ". Pair the tuner in the Windows Bluetooth settings (with the ignition on and the tuner plugged in), then look again."
		} else if len(out.Results) > 1 {
			out.Note = "No port was asked: every serial port listed is held by a wideband controller. Pair the tuner in the Windows Bluetooth settings (with the ignition on and the tuner plugged in), then look again."
		}
		return out, nil
	}
	wait := sv.cfg.ProbeWait
	if wait <= 0 {
		wait = defaultProbeWait
	}
	closeWait := sv.cfg.ProbeCloseWait
	if closeWait <= 0 {
		closeWait = defaultProbeCloseWait
	}
	results := make(chan probeResult, len(names))
	for _, n := range names {
		go func(name string) { results <- sv.probe(name, wait, closeWait, incoming[name]) }(n)
	}
	for range names {
		out.Results = append(out.Results, <-results)
	}
	sort.Slice(out.Results, func(i, j int) bool { return out.Results[i].Port < out.Results[j].Port })
	var answered []string
	held := map[string]bool{}
	at := map[string]portIdentity{}
	for _, r := range out.Results {
		if r.Answered {
			answered = append(answered, r.Port)
			held[r.Port], at[r.Port] = r.Held, r.at
		}
	}
	switch len(answered) {
	case 0:
		out.Note = "No port answered. Check that the ignition is on, that the tuner is plugged into the diagnostic connector and paired, and that projectLAMBDA is closed (only one program can hold the port)."
	case 1:
		found := answered[0]
		before := inv.identify(found)
		id, was, now, clash := bindIdentity(before, at[found])
		if clash {
			out.Note = fmt.Sprintf("The ECU answered on %s, but Windows' records of that port changed during the search: it was %s, and while the ECU answered it was %s. Which device answered is not known, so no port is chosen or remembered. Choose \"Look again\", then \"Find the tuner\" again, or the tuner's outgoing port.", found, was, now)
			break
		}
		if before.side != "" && !at[found].known {
			// A port of Windows' Bluetooth serial service is taken as the
			// one that answered only where the records say so again while
			// it answers.
			out.Note = fmt.Sprintf("The ECU answered on %s, which was %s before the search, but while it answered Windows' records could not be read, or not all of them, and did not say what %s is. Which device answered is not known, so no port is chosen or remembered. Choose \"Look again\", then \"Find the tuner\" again, or the tuner's outgoing port.", found, before, found)
			break
		}
		out.Found = found
		if id.side == btOutgoing {
			out.FoundDevice = id.device
		}
		out.Note = fmt.Sprintf("The ECU answered on %s. It is chosen, and remembered for next time.", out.Found)
		if held[out.Found] {
			out.Note += fmt.Sprintf(" The search had not got the port closed again after %.0f s. If Connect says the port is in use, wait a moment and connect again.", closeWait.Seconds())
		}
		sv.rememberPort(out.Found, id)
	default:
		out.Note = fmt.Sprintf("An ECU answered on more than one port (%s). Choose the one you mean.", strings.Join(answered, ", "))
	}
	return out, nil
}

// A probeGate takes back a search's leave to send. Once the search has
// reported on a port it sends nothing more to it: a request that was going
// out at that moment may still go out, none begins after it.
type probeGate struct{ state atomic.Int32 }

const (
	gateIdle    = iota // nothing is being sent
	gateSending        // a request is going out
	gateShut           // the search has reported: nothing more is sent
)

func (g *probeGate) shut() { g.state.Store(gateShut) }

// errSearchOver is what a request gets that comes too late.
var errSearchOver = errors.New("the search had already reported on this port")

// gatedPort is a port that sends only while its gate lets it.
type gatedPort struct {
	ssm.Port
	gate *probeGate
}

func (p gatedPort) Write(b []byte) (int, error) {
	if !p.gate.state.CompareAndSwap(gateIdle, gateSending) {
		return 0, errSearchOver
	}
	// A gate shut meanwhile stays shut.
	defer p.gate.state.CompareAndSwap(gateSending, gateIdle)
	return p.Port.Write(b)
}

// probe opens one port, asks for the identification and closes the port.
// A port that has not answered within wait is reported as such, and from
// then on nothing more is sent to it: one that opens only later is closed
// without a request. A port that did open in time is reported once it is
// closed again, so that Connect finds it free; one that has not closed
// within closeWait is reported as still held. incoming is set for a port
// Windows lists as the incoming port of its Bluetooth serial service. On a
// port that answered, Windows' records are read before the port is closed,
// as close to the answer as they can be read: records read once it is
// closed may already speak of another device.
func (sv *Server) probe(name string, wait, closeWait time.Duration, incoming bool) probeResult {
	type got struct {
		info *ssm.ECUInfo
		err  error
		at   portIdentity
	}
	gate := &probeGate{}
	ch := make(chan got, 1)
	released := make(chan struct{}) // closed when the port is closed again, or could not be opened
	// The port is noted as being opened for the ECU from here until it is
	// closed again or could not be opened, also where the search has
	// reported on it before that: the wideband controller is not started
	// on it meanwhile (see live.openingForECU).
	end := sv.live.openingForECU(name, true)
	go func() {
		defer close(released)
		defer end()
		p, err := sv.cfg.OpenPort(name)
		if err != nil {
			ch <- got{err: fmt.Errorf("could not be opened: %s", openReason(err))}
			return
		}
		defer p.Close()
		c := ssm.NewClient(gatedPort{Port: p, gate: gate})
		c.Retries = 1
		info, err := c.Init()
		g := got{info: info, err: err}
		if err == nil {
			g.at = sv.btInventory().identify(name)
		}
		ch <- g
	}()
	select {
	case g := <-ch:
		r := probeResult{Port: name}
		switch {
		case g.err == nil:
			r.Answered, r.ROMID, r.SSMID, r.at = true, g.info.ROMID, g.info.SSMID, g.at
		case errors.Is(g.err, ssm.ErrDamaged):
			r.Note = "something answered, but each answer arrived damaged (wrong checksum); look again, and if this port keeps doing it, check that the tuner sits firmly in the diagnostic connector"
		case errors.Is(g.err, ssm.ErrNoAnswer) && incoming:
			r.Note = "opened, but nothing answered: Windows lists it as the incoming port of its Bluetooth serial service, on which Windows waits for a device to connect to the computer, and the tuner is reached through its outgoing port"
		case errors.Is(g.err, ssm.ErrNoAnswer):
			r.Note = "opened, but nothing answered (the tuner's incoming port does this, and so does any port with no ECU behind it)"
		default:
			r.Note = g.err.Error()
		}
		t := time.NewTimer(closeWait)
		defer t.Stop()
		select {
		case <-released:
		case <-t.C:
			r.Held = true
			if r.Note != "" {
				r.Note += "; "
			}
			r.Note += fmt.Sprintf("the search had not got this port closed again after %.0f s, and until it is closed no program can open it", closeWait.Seconds())
		}
		return r
	case <-time.After(wait):
		gate.shut()
		return probeResult{Port: name, Note: fmt.Sprintf("no answer within %.0f s (a Bluetooth port whose device is out of reach can take this long to open); nothing more is sent to it, and it is closed as soon as it lets go", wait.Seconds())}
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
