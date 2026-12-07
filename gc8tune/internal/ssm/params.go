package ssm

import (
	"fmt"
	"slices"
	"time"

	"gc8tune/internal/logdata"
)

// Param is one value the ECU can report.
type Param struct {
	ID    string // stable identifier used in the UI and in settings
	Name  string
	Key   string // canonical log channel, "" when the tool has no use for it beyond display
	Units string
	Addr  uint32
	Size  int // bytes, 1 or 2 (big-endian)
	// CapByte/CapBit locate the flag in the identification answer that says
	// the ECU supports the parameter (0 = no flag; the address is tried as is).
	CapByte, CapBit int
	// Bit selects one bit of the byte for a switch (1 = least significant);
	// 0 for an analogue value.
	Bit int
	// Conv turns the raw number into Units.
	Conv func(raw float64) float64
	// Unverified marks addresses taken from a generic definition that may
	// not apply to this particular ECU.
	Unverified bool
	// Core parameters are the ones the auto-tune modules use.
	Core bool
}

const psiToKPa = 6.894757

// Params is the standard SSM2 parameter set relevant to this car. Addresses,
// capability flags and scaling are those of the open-source RomRaider logger
// definition ("SSM base"); units are converted to the ones this tool uses.
var Params = []Param{
	{ID: "rpm", Name: "Engine speed", Key: logdata.RPM, Units: "rpm", Addr: 0x0E, Size: 2, CapByte: 1, CapBit: 1, Conv: func(v float64) float64 { return v / 4 }, Core: true},
	{ID: "maf", Name: "Mass airflow", Key: logdata.MAF, Units: "g/s", Addr: 0x13, Size: 2, CapByte: 2, CapBit: 5, Conv: func(v float64) float64 { return v / 100 }, Core: true},
	{ID: "maf_v", Name: "MAF sensor voltage", Key: logdata.MAFVolts, Units: "V", Addr: 0x1D, Size: 1, CapByte: 3, CapBit: 7, Conv: func(v float64) float64 { return v * 0.02 }, Core: true},
	{ID: "tps", Name: "Throttle opening", Key: logdata.TPS, Units: "%", Addr: 0x15, Size: 1, CapByte: 2, CapBit: 4, Conv: func(v float64) float64 { return v * 100 / 255 }, Core: true},
	{ID: "ect", Name: "Coolant temperature", Key: logdata.ECT, Units: "°C", Addr: 0x08, Size: 1, CapByte: 1, CapBit: 7, Conv: func(v float64) float64 { return v - 40 }, Core: true},
	{ID: "iat", Name: "Intake air temperature", Key: logdata.IAT, Units: "°C", Addr: 0x12, Size: 1, CapByte: 2, CapBit: 6, Conv: func(v float64) float64 { return v - 40 }, Core: true},
	{ID: "stft", Name: "Short-term fuel trim", Key: logdata.STFT, Units: "%", Addr: 0x09, Size: 1, CapByte: 1, CapBit: 6, Conv: func(v float64) float64 { return (v - 128) * 100 / 128 }, Core: true},
	{ID: "ltft", Name: "Long-term fuel trim", Key: logdata.LTFT, Units: "%", Addr: 0x0A, Size: 1, CapByte: 1, CapBit: 5, Conv: func(v float64) float64 { return (v - 128) * 100 / 128 }, Core: true},
	{ID: "map", Name: "Manifold absolute pressure", Key: logdata.MAP, Units: "kPa", Addr: 0x0D, Size: 1, CapByte: 1, CapBit: 2, Conv: func(v float64) float64 { return v * 37 / 255 * psiToKPa }, Core: true},
	{ID: "boost", Name: "Manifold relative pressure", Key: logdata.Boost, Units: "kPa", Addr: 0x24, Size: 1, CapByte: 4, CapBit: 8, Conv: func(v float64) float64 { return (v - 128) * 37 / 255 * psiToKPa }},
	{ID: "baro", Name: "Atmospheric pressure", Key: logdata.Baro, Units: "kPa", Addr: 0x23, Size: 1, CapByte: 3, CapBit: 1, Conv: func(v float64) float64 { return v * 37 / 255 * psiToKPa }},
	{ID: "ign", Name: "Ignition timing", Key: logdata.Ignition, Units: "°", Addr: 0x11, Size: 1, CapByte: 2, CapBit: 7, Conv: func(v float64) float64 { return (v - 128) / 2 }, Core: true},
	// The composite value at 0x22 is not verified feedback retard on AE481.
	{ID: "knock", Name: "Diagnostic knock signal (unverified)", Units: "°", Addr: 0x22, Size: 1, CapByte: 3, CapBit: 2, Conv: func(v float64) float64 { return (v - 128) / 2 }, Core: true},
	{ID: "ign_learned", Name: "Learned ignition timing", Units: "°", Addr: 0x28, Size: 1, CapByte: 4, CapBit: 4, Conv: func(v float64) float64 { return (v - 128) / 2 }},
	{ID: "o2", Name: "Front oxygen sensor", Key: logdata.O2Front, Units: "V", Addr: 0x16, Size: 2, CapByte: 2, CapBit: 3, Conv: func(v float64) float64 { return v * 0.005 }, Core: true},
	{ID: "o2_rear", Name: "Rear oxygen sensor", Units: "V", Addr: 0x18, Size: 2, CapByte: 2, CapBit: 2, Conv: func(v float64) float64 { return v * 0.005 }},
	{ID: "lambda", Name: "Diagnostic front A/F signal", Key: logdata.DiagnosticLambda, Units: "λ", Addr: 0x46, Size: 1, CapByte: 8, CapBit: 6, Conv: func(v float64) float64 { return v / 128 }},
	{ID: "inj_pw", Name: "Injector pulse width", Key: logdata.InjPW, Units: "ms", Addr: 0x20, Size: 1, CapByte: 3, CapBit: 4, Conv: func(v float64) float64 { return v * 0.256 }, Core: true},
	{ID: "wg", Name: "Wastegate duty", Key: logdata.WGDuty, Units: "%", Addr: 0x30, Size: 1, CapByte: 5, CapBit: 4, Conv: func(v float64) float64 { return v * 100 / 255 }, Core: true},
	{ID: "batt", Name: "Battery voltage", Key: logdata.Battery, Units: "V", Addr: 0x1C, Size: 1, CapByte: 3, CapBit: 8, Conv: func(v float64) float64 { return v * 0.08 }},
	{ID: "speed", Name: "Vehicle speed", Key: logdata.Speed, Units: "km/h", Addr: 0x10, Size: 1, CapByte: 2, CapBit: 8, Conv: func(v float64) float64 { return v }},
	{ID: "idle_duty", Name: "Idle valve duty", Key: logdata.IdleDuty, Units: "%", Addr: 0x35, Size: 1, CapByte: 6, CapBit: 7, Conv: func(v float64) float64 { return v / 2 }},
	// Optional ECU-reported values. Keep the standard diagnostic labels and units
	// distinct from vendor-specific log channels or measurements of the hardware.
	// https://github.com/RomRaider/RomRaider/blob/ae70bd8687d4634d837f1cac289da293bb77a726/definitions/log_defs.xml#L93-L114
	{ID: "idle_steps", Name: "Idle speed control valve step count", Units: "steps", Addr: 0x38, Size: 1, CapByte: 6, CapBit: 4, Conv: func(v float64) float64 { return v }},
	{ID: "purge_duty", Name: "Canister purge valve duty", Units: "%", Addr: 0x32, Size: 1, CapByte: 5, CapBit: 2, Conv: func(v float64) float64 { return v * 100 / 255 }},
	{ID: "alternator_duty", Name: "Alternator duty", Units: "%", Addr: 0x3A, Size: 1, CapByte: 6, CapBit: 2, Conv: func(v float64) float64 { return v }},
	{ID: "fuel_pump_duty", Name: "Fuel pump duty", Units: "%", Addr: 0x3B, Size: 1, CapByte: 6, CapBit: 1, Conv: func(v float64) float64 { return v * 100 / 255 }},
	// https://github.com/RomRaider/RomRaider/blob/ae70bd8687d4634d837f1cac289da293bb77a726/definitions/log_defs.xml#L231-L234
	{ID: "radiator_fan_1", Name: "Radiator fan relay #1", Addr: 0x65, Size: 1, CapByte: 16, CapBit: 6, Bit: 6},
	{ID: "radiator_fan_2", Name: "Radiator fan relay #2", Addr: 0x65, Size: 1, CapByte: 16, CapBit: 5, Bit: 5},
	{ID: "load_pct", Name: "Engine load (calculated)", Units: "%", Addr: 0x07, Size: 1, CapByte: 1, CapBit: 8, Conv: func(v float64) float64 { return v * 100 / 255 }},
	{ID: "tps_v", Name: "Throttle sensor voltage", Units: "V", Addr: 0x1E, Size: 1, CapByte: 3, CapBit: 6, Conv: func(v float64) float64 { return v * 0.02 }},
	{ID: "gear", Name: "Gear position", Key: logdata.Gear, Units: "", Addr: 0x4A, Size: 1, CapByte: 9, CapBit: 6, Conv: func(v float64) float64 { return v + 1 }},
	{ID: "sw_idle", Name: "Idle switch", Key: logdata.IdleSwitch, Units: "", Addr: 0x62, Size: 1, CapByte: 13, CapBit: 7, Bit: 7},
	{ID: "sw_neutral", Name: "Neutral switch", Key: logdata.NeutralSw, Units: "", Addr: 0x62, Size: 1, CapByte: 13, CapBit: 8, Bit: 8},
	{ID: "sw_knock", Name: "Knock signal switch", Units: "", Addr: 0x63, Size: 1, CapByte: 14, CapBit: 3, Bit: 3},
	{ID: "sw_o2_rich", Name: "Front oxygen sensor rich", Units: "", Addr: 0x63, Size: 1, CapByte: 14, CapBit: 6, Bit: 6},
	// Sampled switch states, enabled by their individual ECU capability bits.
	// https://github.com/RomRaider/RomRaider/blob/ae70bd8687d4634d837f1cac289da293bb77a726/definitions/log_defs.xml#L180-L181
	// https://github.com/RomRaider/RomRaider/blob/ae70bd8687d4634d837f1cac289da293bb77a726/definitions/log_defs.xml#L214-L230
	{ID: "ignition_switch", Name: "Ignition switch", Addr: 0x62, Size: 1, CapByte: 13, CapBit: 4, Bit: 4},
	{ID: "blower_fan_switch", Name: "Blower fan switch", Addr: 0x64, Size: 1, CapByte: 15, CapBit: 5, Bit: 5},
	{ID: "camshaft_signal", Name: "Camshaft position signal", Addr: 0x64, Size: 1, CapByte: 15, CapBit: 7, Bit: 7},
	{ID: "crankshaft_signal", Name: "Crankshaft position signal", Addr: 0x64, Size: 1, CapByte: 15, CapBit: 8, Bit: 8},
	{ID: "intercooler_washer_relay", Name: "Intercooler auto washer relay", Addr: 0x65, Size: 1, CapByte: 16, CapBit: 3, Bit: 3},
	{ID: "fuel_pump_relay", Name: "Fuel pump relay", Addr: 0x65, Size: 1, CapByte: 16, CapBit: 4, Bit: 4},
	// Generic 16-bit-ECU RAM locations from the same open-source definition.
	// They are not confirmed for this ECU and are off unless selected.
	// No log channel: a value from an unconfirmed address must not reach the
	// analysis as if it were the multiplier.
	{ID: "iam", Name: "Ignition advance multiplier (unverified address)", Units: "", Addr: 0x20124, Size: 1, Conv: func(v float64) float64 { return v / 16 }, Unverified: true},
}

// ParamByID finds a parameter.
func ParamByID(id string) (Param, bool) {
	for _, p := range Params {
		if p.ID == id {
			return p, true
		}
	}
	return Param{}, false
}

// Available filters the standard parameters down to those the ECU reports
// as supported. Parameters without a capability flag are left out unless
// includeUnverified is set.
func Available(info *ECUInfo, includeUnverified bool) []Param {
	var out []Param
	for _, p := range Params {
		switch {
		case p.CapByte == 0:
			if includeUnverified {
				out = append(out, p)
			}
		case info == nil || info.Supports(p.CapByte, p.CapBit):
			out = append(out, p)
		}
	}
	return out
}

// Plan is a prepared set of parameters to poll together.
type Plan struct {
	Params []Param
	addrs  []uint32
	ends   []int // exclusive end of each request in addrs
	offs   []int
}

// NewPlan groups selected addresses into reads. A two-byte value always
// comes from one ECU reply. Values are returned in the caller's order.
//
// The requests of one plan all differ in length, and none is longer than
// planMax addresses. An answer names neither its request nor the addresses
// read, only how many bytes it carries, and the client tells a late answer
// from the one it waits for by that number (Client). With requests that
// differ, an answer of one request that is still on its way seldom forces
// the next one to be lengthened.
func NewPlan(ps []Param) (*Plan, error) {
	pl := &Plan{Params: slices.Clone(ps)}
	offsets := make(map[uint32]int)
	words := make(map[uint32]bool) // addresses that start a two-byte value
	for _, p := range ps {
		if p.Size != 1 && p.Size != 2 {
			return nil, fmt.Errorf("ssm: parameter %s has size %d", p.ID, p.Size)
		}
		if p.Addr > 0xFFFFFF-uint32(p.Size-1) {
			return nil, fmt.Errorf("ssm: parameter %s at %#x exceeds the address range", p.ID, p.Addr)
		}
		if p.Size == 2 {
			words[p.Addr] = true
		}
		for b := 0; b < p.Size; b++ {
			offsets[p.Addr+uint32(b)] = 0
		}
	}
	var addresses []uint32
	for addr := range offsets {
		addresses = append(addresses, addr)
	}
	slices.Sort(addresses)
	used := map[int]bool{} // request lengths taken
	for first := 0; first < len(addresses); {
		// The longest request of a length not yet taken that ends between
		// independent values. A chain of overlapping two-byte values can
		// be longer than a whole frame: then the longest of a free length,
		// and the next request reads its last byte again. Two addresses
		// at least, so that reading one again still moves on.
		most := min(planMax, len(addresses)-first)
		n := 0
		for k := most; k >= 1 && n == 0; k-- {
			if !used[k] && !words[addresses[first+k-1]] {
				n = k
			}
		}
		for k := most; k >= 2 && n == 0; k-- {
			if !used[k] {
				n = k
			}
		}
		if n == 0 {
			return nil, fmt.Errorf("ssm: %d addresses are more than one reading can hold", len(addresses))
		}
		used[n] = true
		end := first + n
		for _, addr := range addresses[first:end] {
			offsets[addr] = len(pl.addrs)
			pl.addrs = append(pl.addrs, addr)
		}
		pl.ends = append(pl.ends, len(pl.addrs))
		first = end
		if words[addresses[end-1]] {
			// The last byte starts the next word. Reread it with its
			// low byte so a changing word is never spliced across replies.
			first--
		}
	}
	for _, p := range ps {
		pl.offs = append(pl.offs, offsets[p.Addr])
	}
	return pl, nil
}

// Bytes is the number of ECU data bytes requested in one complete poll.
func (pl *Plan) Bytes() int { return len(pl.addrs) }

// Requests is the number of sequential requests in one poll before retries.
func (pl *Plan) Requests() int { return len(pl.ends) }

// lineRate is what the diagnostic line carries at 4800 baud, ten bits to a
// byte (a start bit, eight data bits and a stop bit): 480 bytes a second.
const lineRate = 4800 / 10

// LineBytes is the number of bytes one reading of the plan puts on the
// diagnostic line when every request of it is written. A request is 7 bytes
// and 3 for every address it names; its answer is 6 bytes and 1 for every
// address. Both travel on the one wire. Not counted: a request lengthened
// because an earlier answer may still be on its way (Client) costs 4 bytes
// more for every value added, and a request to identify comes on top.
func (pl *Plan) LineBytes() int {
	n, first := 0, 0
	for _, end := range pl.ends {
		k := end - first
		n += 7 + 3*k + 6 + k
		first = end
	}
	return n
}

// MostPerSecond is the most readings a second the diagnostic line allows for
// the plan, worked out from the bytes on it, not measured. polled is with
// every reading asked for (LineBytes). continuous is with the ECU repeating
// the answer to the one request of the plan by itself, so that only the
// answer travels; it is 0 where the plan takes more than one request. The
// time the ECU takes before it answers, and the time the adapter and the
// computer take, are not counted: a rate measured on the car is lower.
func (pl *Plan) MostPerSecond() (polled, continuous float64) {
	if n := pl.LineBytes(); n > 0 {
		polled = lineRate / float64(n)
	}
	if pl.Requests() == 1 && pl.Bytes() <= planMax {
		continuous = lineRate / float64(pl.Bytes()+6)
	}
	return polled, continuous
}

// MaxPoll is the longest Poll can take on a port that works: every request
// of the reading tried as often as allowed, and every try waiting out its
// time. A Poll that is out for longer is not waiting for the ECU; it is
// stuck in the port.
func (c *Client) MaxPoll(pl *Plan) time.Duration {
	requests := max(1, pl.Requests())
	// A try drains what an earlier one left over, writes, and reads until
	// its time is up; the last read can overrun that by one read timeout.
	// Before it writes, a try can ask the ECU to identify itself and wait
	// as long again for that answer (see settle), after another drain and,
	// after an answer that nothing accounted for, after waiting for the line
	// to fall quiet (lineQuiet, twice openQuiet at most).
	perTry := 2*c.Timeout + 400*time.Millisecond + 2*openQuiet
	return time.Duration(requests*(c.Retries+1)) * perTry
}

// Poll returns one value per selected parameter, in plan order, after all
// requests succeed. Different requests can observe different ECU instants.
func (c *Client) Poll(pl *Plan) ([]float64, error) {
	raw := make([]byte, 0, pl.Bytes())
	for _, end := range pl.ends {
		part, err := c.ReadBytes(pl.addrs[len(raw):end])
		if err != nil {
			return nil, err
		}
		raw = append(raw, part...)
	}
	return pl.decode(raw), nil
}

func (pl *Plan) decode(raw []byte) []float64 {
	out := make([]float64, len(pl.Params))
	for i, p := range pl.Params {
		o := pl.offs[i]
		var v float64
		if p.Size == 2 {
			v = float64(uint16(raw[o])<<8 | uint16(raw[o+1]))
		} else {
			v = float64(raw[o])
		}
		switch {
		case p.Bit > 0:
			if raw[o]&(1<<(p.Bit-1)) != 0 {
				v = 1
			} else {
				v = 0
			}
		case p.Conv != nil:
			v = p.Conv(v)
		}
		out[i] = v
	}
	return out
}
