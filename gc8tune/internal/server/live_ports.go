package server

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"go.bug.st/serial"
)

// hPorts lists the serial ports, with the port the page chooses
// (rememberedPort) and a note on it when the tuner's port is not where it
// was. With port, and device when the page listed that port as the
// outgoing port of a Bluetooth device, the page asks about the port chosen
// on it; without, about the port the ECU last answered on. The port the
// wideband controller holds is not chosen: a note says so. The wideband
// controller last started is given back as well, for the page to fill in
// its choice.
func (sv *Server) hPorts(w http.ResponseWriter, r *http.Request) {
	mem, note := sv.liveMemory()
	ports, inv := sv.portList()
	choice := portChoice{port: mem.LastPort, device: mem.LastDevice}
	if q := r.URL.Query(); q.Has("port") {
		choice = portChoice{port: strings.TrimSpace(q.Get("port")), page: true}
		if d := q.Get("device"); validBluetoothAddress(d) {
			choice.device = strings.ToUpper(d)
		}
	}
	last, lastNote := rememberedPort(choice, ports, inv)
	held := false
	if how := sv.live.held(last); how != "" {
		held = true
		last, lastNote = "", fmt.Sprintf("%s %s, so it is not chosen for the tuner.", last, how)
	}
	out := map[string]any{"ports": ports, "params": allParams(), "last": last, "lastNote": lastNote, "note": note}
	// The port and the device for which no port was chosen: the page sends
	// that device with that port when the port is chosen by hand while the
	// list cannot say what it is (Codex's review of 20:37 UTC on issue 26:
	// on a page opened afresh, the remembered device was not sent then).
	// Not where the port was passed over because a controller holds it.
	if !held && last == "" && lastNote != "" && choice.device != "" {
		out["withheld"] = map[string]string{"port": choice.port, "device": choice.device}
	}
	if mem.Wideband != nil {
		out["wideband"] = mem.Wideband
	}
	writeJSON(w, 200, out)
}

// portChoice is a port to be chosen again in the port list: the one the
// ECU last answered on (kept between runs), or the one chosen on the page,
// with the address of the Bluetooth device it was the outgoing port of,
// when it was one.
type portChoice struct {
	port, device string
	page         bool // chosen on the page
}

// lead names the port, to begin a note on it.
func (c portChoice) lead() string {
	if c.page {
		return fmt.Sprintf("%s, chosen on this page, was listed as the outgoing port of a Bluetooth device.", c.port)
	}
	return fmt.Sprintf("The ECU last answered on %s, the outgoing port of a Bluetooth device.", c.port)
}

// rememberedPort is the port the page chooses for c. When c is the
// outgoing port of a Bluetooth device, the port is looked for by that
// device: c's port while Windows lists it as that device's outgoing port,
// or else the one outgoing port Windows' records give for the device,
// where every record could be read and the port is among those listed; a
// note says so when that is another number. The device's outgoing ports
// are counted in all of the records, also those of ports missing from the
// list. When the device has more than one outgoing port and c's is not one
// of them, when c's number now belongs to another device, to an incoming
// Bluetooth port or to a USB port, when no outgoing port of the device is
// listed, or when the records that would tell could not be read, no port is
// chosen, and note says why; so too where Windows could not be asked which
// device each port belongs to: a device's port is chosen only where the
// records say it is that device's. Where c has no device, the port is
// given by its name (the page chooses it if it lists it).
func rememberedPort(c portChoice, ports []portInfo, inv btInventory) (name, note string) {
	if c.port == "" || c.device == "" {
		return c.port, ""
	}
	if !inv.known {
		return "", fmt.Sprintf("%s Windows could not be asked now which device each port belongs to, so whether %s is still that device's cannot be checked, and no port is chosen. Choose \"Look again\" or \"Find the tuner\".", c.lead(), c.port)
	}
	if id := inv.identify(c.port); id.side == btOutgoing && id.device == c.device {
		for _, p := range ports {
			if strings.EqualFold(p.Name, c.port) {
				return p.Name, ""
			}
		}
	}
	var same []string
	for name, p := range inv.ports {
		if p.Outgoing && p.Address == c.device {
			same = append(same, name)
		}
	}
	sort.Strings(same)
	switch {
	case len(same) == 1 && inv.complete:
		listed := ""
		for _, p := range ports {
			if strings.EqualFold(p.Name, same[0]) {
				listed = p.Name
			}
		}
		if listed == "" {
			return "", fmt.Sprintf("%s Windows' records give %s as the outgoing port of that device, but it is not among the ports listed, so no port is chosen. Choose \"Look again\" or \"Find the tuner\".", c.lead(), same[0])
		}
		lead := fmt.Sprintf("The ECU last answered on %s.", c.port)
		if c.page {
			lead = fmt.Sprintf("%s was chosen on this page.", c.port)
		}
		return listed, fmt.Sprintf("%s Windows now lists the outgoing port of the same Bluetooth device as %s, so %s is chosen.", lead, listed, listed)
	case len(same) > 1:
		return "", fmt.Sprintf("%s Windows now lists more than one outgoing port of that device (%s), so no port is chosen. Choose the one the tuner answers on, or \"Find the tuner\".", c.lead(), strings.Join(same, ", "))
	case len(same) == 1:
		return "", fmt.Sprintf("%s Windows lists %s as an outgoing port of that device, but the records of some ports could not be read, so whether it is the only one is not known, and no port is chosen. Choose it if the tuner answers there, or \"Find the tuner\".", c.lead(), same[0])
	}
	for _, p := range ports {
		if !strings.EqualFold(p.Name, c.port) {
			continue
		}
		switch {
		case p.Bluetooth == btIncoming:
			return "", fmt.Sprintf("%s Windows now lists %s as an incoming Bluetooth port, and no outgoing port of that device, so no port is chosen. Choose \"Find the tuner\", or the tuner's outgoing port.", c.lead(), p.Name)
		case p.Bluetooth == btOutgoing || p.usb || inv.complete:
			return "", fmt.Sprintf("%s %s now belongs to another device, and Windows lists no outgoing port of that one, so no port is chosen. Choose \"Find the tuner\", or the tuner's outgoing port.", c.lead(), p.Name)
		}
		return "", fmt.Sprintf("%s The records of some ports could not be read, so whether %s still belongs to that device is not known, and no port is chosen. Choose \"Look again\", \"Find the tuner\", or the tuner's outgoing port.", c.lead(), p.Name)
	}
	if !inv.complete {
		return "", fmt.Sprintf("%s The records of some ports could not be read, and Windows lists no outgoing port of that device among the others, so no port is chosen. Choose \"Look again\" or \"Find the tuner\".", c.lead())
	}
	return "", fmt.Sprintf("%s Windows lists no outgoing port of that device now, so no port is chosen. Check that the tuner is still paired, then choose \"Look again\" or \"Find the tuner\".", c.lead())
}

// portDevice returns the Bluetooth address of the device behind port when
// Windows lists it as an outgoing port of its own Bluetooth serial service.
func (sv *Server) portDevice(port string) string {
	return sv.btInventory().identify(port).device
}

// incomingPort says whether Windows lists port as the incoming port of its
// own Bluetooth serial service.
func (sv *Server) incomingPort(port string) bool {
	return sv.btInventory().identify(port).side == btIncoming
}

// portErrorCoder is what go.bug.st/serial's errors carry. On Windows it
// reports "access denied" as PortBusy and "file not found" as
// PortNotFound when it opens a port; any other error comes as the system
// gives it. Windows opens a serial port for one program at a time, and the
// open fails while another has it (Microsoft's documentation of
// communications resource handles); which error it then gives is not
// documented there, so a busy port is said to be probably in use.
type portErrorCoder interface{ Code() serial.PortErrorCode }

// errText is an error's text without the full stop Windows ends its own
// messages with.
func errText(err error) string { return strings.TrimRight(err.Error(), ". ") }

// openReason says in a few words why a port could not be opened.
func openReason(err error) string {
	var coded portErrorCoder
	if errors.As(err, &coded) {
		switch coded.Code() {
		case serial.PortBusy:
			return "busy, probably because another program has it open (" + errText(err) + ")"
		case serial.PortNotFound:
			return "it is not there (" + errText(err) + ")"
		}
	}
	return errText(err)
}

// openFailure says why port could not be opened at Connect, and what to do
// about it.
func (sv *Server) openFailure(port string, err error) string {
	var coded portErrorCoder
	if errors.As(err, &coded) {
		switch coded.Code() {
		case serial.PortBusy:
			return fmt.Sprintf("%s is busy (%s): another program probably has it open, and only one program can hold a serial port at a time. Close projectLAMBDA, or any other program that has the port open, and connect again. If \"Find the tuner\" asked this port a moment ago, wait a few seconds and connect again.", port, errText(err))
		case serial.PortNotFound:
			return fmt.Sprintf("%s is not there (%s). Windows may have given the tuner another port number, or the pairing may have been removed. Choose \"Look again\", or \"Find the tuner\", which asks every port listed that the wideband controller does not hold.", port, errText(err))
		}
	}
	msg := fmt.Sprintf("%s could not be opened: %s.", port, errText(err))
	if sv.portDevice(port) != "" {
		return msg + " Windows opens an outgoing Bluetooth port by connecting to the device behind it, so the tuner has to have power and be in reach: check that it sits in the diagnostic connector, that the ignition is on and that the computer is near the car, then connect again. Check also that no other program (projectLAMBDA included) has the port open."
	}
	return msg + " Check that the tuner is powered and paired, and that no other program (projectLAMBDA included) has the port open."
}

// validBluetoothAddress says whether s is written as rememberPort keeps a
// Bluetooth address: six pairs of hexadecimal digits joined by colons.
func validBluetoothAddress(s string) bool {
	if len(s) != 17 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i%3 == 2 {
			if c != ':' {
				return false
			}
			continue
		}
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}
