package server

import "strings"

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
	if len(id) < 8 || !strings.EqualFold(id[:8], `BTHENUM\`) {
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
