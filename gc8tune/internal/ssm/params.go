package ssm

import (
	"fmt"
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
	// Knock correction: negative is retard. The open-source definition says
	// positive values are advance added by the knock control, so a recording
	// only counts as knock retard when the value does not stay positive (the
	// log importer checks that: two readings above zero in a row, or more
	// than one in a thousand, rule the column out).
	{ID: "knock", Name: "Knock correction", Key: logdata.Knock, Units: "°", Addr: 0x22, Size: 1, CapByte: 3, CapBit: 2, Conv: func(v float64) float64 { return (v - 128) / 2 }, Core: true},
	{ID: "ign_learned", Name: "Learned ignition timing", Units: "°", Addr: 0x28, Size: 1, CapByte: 4, CapBit: 4, Conv: func(v float64) float64 { return (v - 128) / 2 }},
	{ID: "o2", Name: "Front oxygen sensor", Key: logdata.O2Front, Units: "V", Addr: 0x16, Size: 2, CapByte: 2, CapBit: 3, Conv: func(v float64) float64 { return v * 0.005 }, Core: true},
	{ID: "o2_rear", Name: "Rear oxygen sensor", Units: "V", Addr: 0x18, Size: 2, CapByte: 2, CapBit: 2, Conv: func(v float64) float64 { return v * 0.005 }},
	{ID: "lambda", Name: "Air/fuel sensor #1", Key: logdata.Lambda, Units: "λ", Addr: 0x46, Size: 1, CapByte: 8, CapBit: 6, Conv: func(v float64) float64 { return v / 128 }},
	{ID: "inj_pw", Name: "Injector pulse width", Key: logdata.InjPW, Units: "ms", Addr: 0x20, Size: 1, CapByte: 3, CapBit: 4, Conv: func(v float64) float64 { return v * 0.256 }, Core: true},
	{ID: "wg", Name: "Wastegate duty", Key: logdata.WGDuty, Units: "%", Addr: 0x30, Size: 1, CapByte: 5, CapBit: 4, Conv: func(v float64) float64 { return v * 100 / 255 }, Core: true},
	{ID: "batt", Name: "Battery voltage", Key: logdata.Battery, Units: "V", Addr: 0x1C, Size: 1, CapByte: 3, CapBit: 8, Conv: func(v float64) float64 { return v * 0.08 }},
	{ID: "speed", Name: "Vehicle speed", Key: logdata.Speed, Units: "km/h", Addr: 0x10, Size: 1, CapByte: 2, CapBit: 8, Conv: func(v float64) float64 { return v }},
	{ID: "idle_duty", Name: "Idle valve duty", Key: logdata.IdleDuty, Units: "%", Addr: 0x35, Size: 1, CapByte: 6, CapBit: 7, Conv: func(v float64) float64 { return v / 2 }},
	{ID: "load_pct", Name: "Engine load (calculated)", Units: "%", Addr: 0x07, Size: 1, CapByte: 1, CapBit: 8, Conv: func(v float64) float64 { return v * 100 / 255 }},
	{ID: "tps_v", Name: "Throttle sensor voltage", Units: "V", Addr: 0x1E, Size: 1, CapByte: 3, CapBit: 6, Conv: func(v float64) float64 { return v * 0.02 }},
	{ID: "gear", Name: "Gear position", Key: logdata.Gear, Units: "", Addr: 0x4A, Size: 1, CapByte: 9, CapBit: 6, Conv: func(v float64) float64 { return v + 1 }},
	{ID: "sw_idle", Name: "Idle switch", Key: logdata.IdleSwitch, Units: "", Addr: 0x62, Size: 1, CapByte: 13, CapBit: 7, Bit: 7},
	{ID: "sw_neutral", Name: "Neutral switch", Key: logdata.NeutralSw, Units: "", Addr: 0x62, Size: 1, CapByte: 13, CapBit: 8, Bit: 8},
	{ID: "sw_knock", Name: "Knock signal switch", Units: "", Addr: 0x63, Size: 1, CapByte: 14, CapBit: 3, Bit: 3},
	{ID: "sw_o2_rich", Name: "Front oxygen sensor rich", Units: "", Addr: 0x63, Size: 1, CapByte: 14, CapBit: 6, Bit: 6},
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
	offs   []int
}

// NewPlan lays out the addresses for a set of parameters. Addresses shared by
// several parameters (switches of one byte) are read once.
func NewPlan(ps []Param) (*Plan, error) {
	pl := &Plan{Params: ps}
	seen := map[uint32]int{}
	for _, p := range ps {
		if p.Size != 1 && p.Size != 2 {
			return nil, fmt.Errorf("ssm: parameter %s has size %d", p.ID, p.Size)
		}
		first := -1
		for b := 0; b < p.Size; b++ {
			a := p.Addr + uint32(b)
			i, ok := seen[a]
			if !ok {
				i = len(pl.addrs)
				seen[a] = i
				pl.addrs = append(pl.addrs, a)
			}
			if b == 0 {
				first = i
			} else if i != first+b {
				return nil, fmt.Errorf("ssm: parameter %s overlaps another parameter", p.ID)
			}
		}
		pl.offs = append(pl.offs, first)
	}
	return pl, nil
}

// Bytes is the number of bytes one poll reads.
func (pl *Plan) Bytes() int { return len(pl.addrs) }

// Poll reads every parameter of the plan once and returns the converted
// values in plan order.
// MaxPoll is the longest Poll can take on a port that works: every request
// of the reading tried as often as allowed, and every try waiting out its
// time. A Poll that is out for longer is not waiting for the ECU; it is
// stuck in the port.
func (c *Client) MaxPoll(pl *Plan) time.Duration {
	requests := (len(pl.addrs) + maxPerFrame - 1) / maxPerFrame
	if requests < 1 {
		requests = 1
	}
	// A try drains what an earlier one left over, writes, and reads until
	// its time is up; the last read can overrun that by one read timeout.
	perTry := c.Timeout + 250*time.Millisecond
	return time.Duration(requests*(c.Retries+1)) * perTry
}

func (c *Client) Poll(pl *Plan) ([]float64, error) {
	raw, err := c.ReadBytes(pl.addrs)
	if err != nil {
		return nil, err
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
