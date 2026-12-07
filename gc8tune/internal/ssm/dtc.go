package ssm

import (
	"errors"
	"fmt"
	"sort"
)

// Trouble codes on ECUs of this generation are plain memory bits: one block
// of bytes holds the faults present right now, a second block the faults the
// ECU has memorised. Reading them is an ordinary address read. Clearing them
// is a write and is deliberately not implemented here.
//
// The layout (block addresses, which bit belongs to which two-digit Subaru
// code) is the one the open-source FreeSSM project uses for ECUs that report
// Subaru-format codes. The descriptions are this project's own wording.
const (
	dtcCurrent = 0x8E // first byte of the "present now" block
	dtcStored  = 0xA4 // first byte of the "memorised" block
	dtcBytes   = 11
)

type dtcDef struct {
	byteNo, bit int // byte within the block, bit 1 (least significant) .. 8
	code        string
	text        string
}

var dtcDefs = []dtcDef{
	{0, 8, "11", "Crankshaft position sensor"},
	{0, 7, "12", "Starter switch signal"},
	{0, 6, "13", "Camshaft position sensor"},
	{0, 5, "18", "Electrical load signal"},
	{0, 4, "21", "Coolant temperature sensor"},
	{0, 3, "22", "Knock sensor"},
	{0, 2, "23", "Mass airflow sensor"},
	{0, 1, "24", "Idle air control valve"},
	{1, 8, "26", "Intake air temperature sensor"},
	{1, 7, "28", "Second knock sensor"},
	{1, 6, "29", "Second crankshaft position sensor"},
	{1, 5, "31", "Throttle position sensor"},
	{1, 4, "32", "Oxygen sensor"},
	{1, 3, "33", "Vehicle speed sensor"},
	{1, 2, "35", "Canister purge control solenoid"},
	{1, 1, "37", "Rear oxygen sensor"},
	{2, 8, "38", "Torque control signal 1"},
	{2, 7, "38", "Torque control signal 2"},
	{2, 6, "38", "Torque permission signal"},
	{2, 5, "39", "Traction control signal"},
	{2, 4, "42", "Idle switch"},
	{2, 3, "43", "Accelerator pedal switch"},
	{2, 2, "44", "Boost control solenoid (wastegate duty output)"},
	{2, 1, "45", "Pressure sensor / pressure source switching"},
	{3, 7, "49", "CO adjustment resistor"},
	{3, 6, "51", "Neutral position switch"},
	{3, 5, "54", "Air intake system"},
	{5, 8, "53", "Immobiliser: antenna"},
	{5, 7, "53", "Immobiliser: reference code mismatch"},
	{5, 6, "53", "Immobiliser: circuit fault"},
	{5, 5, "53", "Immobiliser: communication timeout"},
	{5, 4, "53", "Immobiliser: key communication"},
	{5, 3, "53", "Immobiliser: key not registered"},
	{5, 2, "53", "Immobiliser: engine ECU memory"},
	{5, 1, "53", "Immobiliser: immobiliser unit memory"},
	{6, 5, "85", "Charging system"},
	{6, 2, "88", "Fuel pump circuit"},
	{7, 4, "24", "Idle air control valve circuit"},
	{7, 3, "24", "Idle air control valve stuck"},
	{7, 7, "92", "Alternator control signal"},
}

// Code is one trouble code the ECU reports.
type Code struct {
	Code    string `json:"code"`    // Subaru two-digit code, "" when the bit is not in the table
	Text    string `json:"text"`    // short description
	Current bool   `json:"current"` // fault present now
	Stored  bool   `json:"stored"`  // fault memorised
	Where   string `json:"where"`   // block byte and bit, for cross-checking with other tools
}

// ErrCodeFormat means the ECU reports trouble codes in a layout this tool
// does not decode.
var ErrCodeFormat = errors.New("ssm: this ECU reports trouble codes in a format this tool does not decode")

// SubaruCodes reports whether the ECU uses the two-digit Subaru code layout
// (as opposed to OBD-II style P-codes).
func (e *ECUInfo) SubaruCodes() bool { return e.Supports(30, 8) }

// ReadCodes reads the trouble code memory. It only reads; nothing is cleared.
func (c *Client) ReadCodes(info *ECUInfo) ([]Code, error) {
	if info == nil || !info.SubaruCodes() {
		return nil, ErrCodeFormat
	}
	addrs := make([]uint32, 0, 2*dtcBytes)
	for i := 0; i < dtcBytes; i++ {
		addrs = append(addrs, dtcCurrent+uint32(i))
	}
	for i := 0; i < dtcBytes; i++ {
		addrs = append(addrs, dtcStored+uint32(i))
	}
	raw, err := c.ReadBytes(addrs)
	if err != nil {
		return nil, err
	}
	return decodeCodes(raw[:dtcBytes], raw[dtcBytes:]), nil
}

func decodeCodes(cur, mem []byte) []Code {
	known := map[[2]int]dtcDef{}
	for _, d := range dtcDefs {
		known[[2]int{d.byteNo, d.bit}] = d
	}
	var out []Code
	for b := 0; b < dtcBytes; b++ {
		for bit := 1; bit <= 8; bit++ {
			m := byte(1) << (bit - 1)
			isCur, isMem := cur[b]&m != 0, mem[b]&m != 0
			if !isCur && !isMem {
				continue
			}
			c := Code{Current: isCur, Stored: isMem, Where: fmt.Sprintf("byte %d bit %d", b+1, bit)}
			if d, ok := known[[2]int{b, bit}]; ok {
				c.Code, c.Text = d.code, d.text
			} else {
				c.Text = "Code not in this tool's list"
			}
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Current != out[j].Current {
			return out[i].Current
		}
		return out[i].Code < out[j].Code
	})
	return out
}
