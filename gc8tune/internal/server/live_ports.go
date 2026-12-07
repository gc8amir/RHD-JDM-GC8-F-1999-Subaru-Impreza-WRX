package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.bug.st/serial"
)

// hPorts lists the serial ports, with the port the page chooses first
// (rememberedPort) and a note on it when the tuner's port is not where it
// was.
func (sv *Server) hPorts(w http.ResponseWriter, r *http.Request) {
	mem, note := sv.liveMemory()
	ports, btKnown := sv.portList()
	last, lastNote := rememberedPort(mem, ports, btKnown)
	writeJSON(w, 200, map[string]any{"ports": ports, "params": allParams(), "last": last, "lastNote": lastNote, "note": note})
}

// rememberedPort is the port the page chooses first: the one the ECU last
// answered on. When that was an outgoing Bluetooth port, the address of the
// device behind it was kept as well (rememberPort), and the port is looked
// for by that address. A port Windows has given another number is found
// under its new one. A port that has the old number but belongs to another
// device, or is an incoming Bluetooth port or a USB port, is not chosen,
// and when the device has no outgoing port listed, no port is: note says
// why. Where Windows could not be asked which device each port belongs to,
// or only the name was kept, the port is given by its name (the page
// chooses it if it lists it).
func rememberedPort(mem liveSettings, ports []portInfo, btKnown bool) (name, note string) {
	if mem.LastPort == "" || mem.LastDevice == "" || !btKnown {
		return mem.LastPort, ""
	}
	for _, p := range ports {
		if p.Bluetooth == btOutgoing && p.Device == mem.LastDevice {
			if !strings.EqualFold(p.Name, mem.LastPort) {
				note = fmt.Sprintf("The ECU last answered on %s. Windows now lists the outgoing port of the same Bluetooth device as %s, so %s is chosen.", mem.LastPort, p.Name, p.Name)
			}
			return p.Name, note
		}
	}
	for _, p := range ports {
		if !strings.EqualFold(p.Name, mem.LastPort) {
			continue
		}
		switch {
		case p.Bluetooth == btIncoming:
			return "", fmt.Sprintf("The ECU last answered on %s, the outgoing port of a Bluetooth device. Windows now lists %s as an incoming Bluetooth port, and no outgoing port of that device, so no port is chosen. Choose \"Find the tuner\", or the tuner's outgoing port.", mem.LastPort, p.Name)
		case p.Bluetooth == btOutgoing || p.usb:
			return "", fmt.Sprintf("The ECU last answered on %s, the outgoing port of a Bluetooth device. %s now belongs to another device, and Windows lists no outgoing port of that one, so no port is chosen. Choose \"Find the tuner\", or the tuner's outgoing port.", mem.LastPort, p.Name)
		}
		// Windows says nothing of the device behind this port.
		return p.Name, ""
	}
	return "", fmt.Sprintf("The ECU last answered on %s, the outgoing port of a Bluetooth device. Windows lists no outgoing port of that device now, so no port is chosen. Check that the tuner is still paired, then choose \"Look again\" or \"Find the tuner\".", mem.LastPort)
}

// portDevice returns the Bluetooth address of the device behind port when
// Windows lists it as an outgoing port of its own Bluetooth serial service,
// and whether Windows could be asked.
func (sv *Server) portDevice(port string) (device string, known bool) {
	bt, known := sv.bluetoothPorts()
	if p, ok := bt[strings.ToUpper(port)]; ok && p.Outgoing {
		return p.Address, known
	}
	return "", known
}

// incomingPort says whether Windows lists port as the incoming port of its
// own Bluetooth serial service.
func (sv *Server) incomingPort(port string) bool {
	bt, _ := sv.bluetoothPorts()
	p, ok := bt[strings.ToUpper(port)]
	return ok && !p.Outgoing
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
			return fmt.Sprintf("%s is not there (%s). Windows may have given the tuner another port number, or the pairing may have been removed. Choose \"Look again\", or \"Find the tuner\", which asks every port listed.", port, errText(err))
		}
	}
	msg := fmt.Sprintf("%s could not be opened: %s.", port, errText(err))
	if device, _ := sv.portDevice(port); device != "" {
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
