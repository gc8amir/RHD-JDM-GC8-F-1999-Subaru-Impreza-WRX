package server

import (
	"errors"
	"strings"
)

// btPort is what Windows says about a COM port of its own Bluetooth serial
// service. Pairing a device that offers a serial port gives two such ports:
// an outgoing one, which Windows opens by connecting to the device, and an
// incoming one, on which Windows waits for a device to connect to it. The
// tuner's hardware guide names the outgoing one as the port for SSM
// software other than projectLAMBDA.
type btPort struct {
	Outgoing bool
	// Address is the Bluetooth address of the paired device the port
	// connects to, written 00:11:22:33:44:55; empty for an incoming port.
	Address string
}

// parseBluetoothInstance reads a COM port's device instance id. A port of
// Windows' own Bluetooth stack has an id that begins with BTHENUM\ and holds
// twelve hexadecimal digits between its last '&' and its last '_': the
// address of the paired device it connects to, or twelve zeros for an
// incoming port. (The id is read as in the BluetoothComPort.cs example of
// the 32feet.NET author.) An id of any other form is not recognised: ok is
// false, and nothing is said about the port.
func parseBluetoothInstance(id string) (p btPort, ok bool) {
	if !isBluetoothInstance(id) {
		return btPort{}, false
	}
	amp := strings.LastIndexByte(id, '&')
	us := strings.LastIndexByte(id, '_')
	if amp < 0 || us != amp+13 {
		return btPort{}, false
	}
	digits := strings.ToUpper(id[amp+1 : us])
	zero := true
	for _, c := range digits {
		switch {
		case c == '0':
		case '1' <= c && c <= '9', 'A' <= c && c <= 'F':
			zero = false
		default:
			return btPort{}, false
		}
	}
	if zero {
		return btPort{}, true
	}
	var b strings.Builder
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(digits[i : i+2])
	}
	return btPort{Outgoing: true, Address: b.String()}, true
}

// isBluetoothInstance says whether a device instance id is one of Windows'
// own Bluetooth stack: it begins with BTHENUM\.
func isBluetoothInstance(id string) bool {
	return len(id) >= 8 && strings.EqualFold(id[:8], `BTHENUM\`)
}

// btInventory is what Windows' device records said, when they were read,
// about which COM ports belong to its own Bluetooth serial service.
type btInventory struct {
	// ports holds, by port name in capitals, each port whose records were
	// read and say that it belongs to that service.
	ports map[string]btPort
	// known is set when Windows could be asked.
	known bool
	// complete is set when every present port's records were read and
	// understood. Only then is a port missing from ports one that does not
	// belong to that service; otherwise it may be any port, the tuner's
	// among them.
	complete bool
}

// portRecord is what was read of one present port's device records: its
// device instance id and the COM port name kept for it. A record without
// a port name (none is kept for it) has an empty name and no nameErr.
type portRecord struct {
	id      string
	idErr   error
	name    string
	nameErr error
}

// maxPortDevices bounds the walk through the present ports. A walk that
// reaches it is cut short, and what it read is incomplete.
const maxPortDevices = 256

// errTooManyPorts ends a walk through more present ports than
// maxPortDevices.
var errTooManyPorts = errors.New("more present ports than the walk reads")

// portRecordSource is how a walk reads the records of the present ports
// (systemBluetoothPorts on Windows): next moves to record i and says
// whether there is one (false at the walk's normal end) or what cut the
// walk short; id and name read the device instance id and the port name of
// the record moved to; noName says whether an error of name says that
// Windows keeps no port name for the device.
type portRecordSource struct {
	next   func(i int) (bool, error)
	id     func() (string, error)
	name   func() (string, error)
	noName func(error) bool
}

// walkPortRecords reads the records of src, up to maxPortDevices, and says
// what ended the walk (nil for its normal end). The port name of every
// record is read, not only of those of the Bluetooth serial service, and
// also where the record's id could not be read: a name another record
// gives too leaves it unknown which device the port leads to
// (readBluetoothRecords; Codex's review of 20:37 UTC on issue 26: the name
// of a record whose id could not be read was not read, and the port of the
// service with that name was taken as its device's). A record of no port
// of Windows' Bluetooth stack for which Windows keeps no name gives none.
func walkPortRecords(src portRecordSource) ([]portRecord, error) {
	var records []portRecord
	for i := 0; ; i++ {
		more, err := src.next(i)
		if err != nil {
			return records, err
		}
		if !more {
			return records, nil
		}
		if i == maxPortDevices {
			return records, errTooManyPorts
		}
		var r portRecord
		r.id, r.idErr = src.id()
		r.name, r.nameErr = src.name()
		if r.nameErr != nil && !isBluetoothInstance(r.id) && src.noName(r.nameErr) {
			r.name, r.nameErr = "", nil
		}
		records = append(records, r)
	}
}

// readBluetoothRecords sorts the records of the present ports into a
// btInventory. end is what ended the walk through them: nil for its normal
// end (Windows said there were no more), anything else for a walk cut
// short. The inventory is complete only when the walk ended normally and
// every record needed was read and understood. An id that could not be
// read, an id of Windows' Bluetooth stack of a form parseBluetoothInstance
// does not know, a port name that could not be read, or a port of that
// service without a port name leaves it incomplete. So does a port name
// given to two records that say different things, where one of them is a
// record of Windows' Bluetooth stack, or may be one: a record whose id
// could not be read may be any device's. Whichever device the port leads
// to, it is not known, and that port is left out. Two records of the same
// Bluetooth port, or two of other devices, are no such clash.
func readBluetoothRecords(records []portRecord, end error) btInventory {
	inv := btInventory{ports: map[string]btPort{}, known: true, complete: end == nil}
	// claim is what one record says of the port name it gives: a port of
	// Windows' Bluetooth serial service (bt), or, for any other record,
	// the record itself (id), with stack set for a record of Windows'
	// Bluetooth stack of a form not understood.
	type claim struct {
		bt    btPort
		id    string
		stack bool
	}
	claims := map[string]map[claim]bool{}
	var names []string
	add := func(name string, c claim) {
		name = strings.ToUpper(name)
		if claims[name] == nil {
			claims[name] = map[claim]bool{}
			names = append(names, name)
		}
		claims[name][c] = true
	}
	for _, r := range records {
		if r.idErr != nil {
			inv.complete = false
			// Which device the record is cannot be told: the name it
			// gives is claimed as by a record of the stack of a form not
			// understood ("?" is no device instance id).
			if r.nameErr == nil && r.name != "" {
				add(r.name, claim{id: "?", stack: true})
			}
			continue
		}
		bt, ok := parseBluetoothInstance(r.id)
		stack := isBluetoothInstance(r.id)
		if stack && !ok {
			inv.complete = false
		}
		if r.nameErr != nil || r.name == "" && stack {
			// A port name that could not be read may be any, the tuner's
			// among them.
			inv.complete = false
			continue
		}
		if r.name == "" {
			continue
		}
		c := claim{bt: bt}
		if !ok {
			c = claim{id: strings.ToUpper(r.id), stack: stack}
		}
		add(r.name, c)
	}
	for _, name := range names {
		cs := claims[name]
		var port btPort
		recognized, stack := false, false
		for c := range cs {
			switch {
			case c.id == "":
				recognized, port = true, c.bt
			case c.stack:
				stack = true
			}
		}
		switch {
		case !recognized && !stack:
			// Ports of other devices only: not ports of the service.
		case len(cs) > 1:
			// Records that say different things give this name, one of
			// them of the Bluetooth stack.
			inv.complete = false
		case recognized:
			inv.ports[name] = port
		}
		// A record of the stack of a form not understood, alone with its
		// name, has left the inventory incomplete already.
	}
	return inv
}

// portIdentity is what Windows' records said of one port when they were
// read.
type portIdentity struct {
	// known is set when the records say what the port is: a port of
	// Windows' own Bluetooth serial service (side), or, where every record
	// was read and the port has none, a port that does not belong to it.
	known  bool
	side   string // btOutgoing or btIncoming; "" for a port that does not belong to that service
	device string // the address of the paired device, for an outgoing port
}

// identify says what inv says of port.
func (inv btInventory) identify(port string) portIdentity {
	if !inv.known {
		return portIdentity{}
	}
	if p, ok := inv.ports[strings.ToUpper(port)]; ok {
		if p.Outgoing {
			return portIdentity{known: true, side: btOutgoing, device: p.Address}
		}
		return portIdentity{known: true, side: btIncoming}
	}
	if inv.complete {
		return portIdentity{known: true}
	}
	return portIdentity{}
}

// String says what the port is, for a message.
func (id portIdentity) String() string {
	switch {
	case !id.known:
		return "a port Windows said nothing about"
	case id.side == btOutgoing:
		return "the outgoing port of Bluetooth device " + id.device
	case id.side == btIncoming:
		return "the incoming port of Windows' Bluetooth serial service"
	}
	return "a port that is not one of Windows' Bluetooth serial ports"
}

// bindIdentity takes reads of one port, made at different moments while
// one ECU answered on it, as reads of one endpoint: those that are known
// must agree. It returns what they agree on (unknown when none is known)
// or, when two known reads differ, clash with the first known read and
// the one that differs from it.
func bindIdentity(reads ...portIdentity) (id, was, now portIdentity, clash bool) {
	for _, r := range reads {
		switch {
		case !r.known:
		case !id.known:
			id = r
		case r != id:
			return portIdentity{}, id, r, true
		}
	}
	return id, portIdentity{}, portIdentity{}, false
}
