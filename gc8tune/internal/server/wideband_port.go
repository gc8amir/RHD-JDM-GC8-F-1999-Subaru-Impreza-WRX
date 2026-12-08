package server

import (
	"strings"
	"time"

	"go.bug.st/serial"
)

// The port of a wideband controller.
//
// The owner's controller is an AEM 30-0310. AEM's manual for it (document
// 10-0310) gives its serial output: RS-232 on the blue wire, 9600 bit/s,
// 8 data bits, no parity, 1 stop bit, and "the value followed by a carriage
// return and line feed", lambda or AFR as the unit is set. The program only
// listens to that output. The port is opened with both modem control lines
// (DTR and RTS) held low, and the program holds it as a controllerPort: a
// port that can be read, given a read timeout and closed. Nothing else can
// be done with it, so nothing can be written to it, no break can be sent
// on it and its control lines are not changed after it was opened.

// controllerBaud is the speed of the controller's serial output (AEM's
// manual, document 10-0310).
const controllerBaud = 9600

// controllerPort is the port of a wideband controller as the program holds
// it. It has no way to write.
type controllerPort interface {
	Read(p []byte) (int, error)
	SetReadTimeout(t time.Duration) error
	Close() error
}

// controllerMode is how the port of a wideband controller is opened: as
// AEM's manual gives the controller's output, with DTR and RTS held low.
// The serial library raises both when it is not told how to set them.
func controllerMode() *serial.Mode {
	return &serial.Mode{
		BaudRate:          controllerBaud,
		DataBits:          8,
		Parity:            serial.NoParity,
		StopBits:          serial.OneStopBit,
		InitialStatusBits: &serial.ModemOutputBits{DTR: false, RTS: false},
	}
}

// readOnlyPort is an open serial port that can only be read, given a read
// timeout and closed. The port it holds is not exported, and it has no
// other method.
type readOnlyPort struct {
	port serial.Port
}

func (p readOnlyPort) Read(b []byte) (int, error)           { return p.port.Read(b) }
func (p readOnlyPort) SetReadTimeout(t time.Duration) error { return p.port.SetReadTimeout(t) }
func (p readOnlyPort) Close() error                         { return p.port.Close() }

// onlyRead returns p as a port that can only be read, given a read timeout
// and closed.
func onlyRead(p serial.Port) controllerPort { return readOnlyPort{port: p} }

// serialOpen opens a serial port in the given mode: the serial library's
// own, which tests stand in for to see how openController calls it.
var serialOpen = serial.Open

// openController opens the port of a wideband controller.
func openController(name string) (controllerPort, error) {
	p, err := serialOpen(name, controllerMode())
	if err != nil {
		return nil, err
	}
	return onlyRead(p), nil
}

// portKey is what two names of one serial port have in common: the name
// without the \\.\ the serial library puts in front of it on Windows, in
// capitals.
func portKey(name string) string {
	return strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(name), `\\.\`))
}
