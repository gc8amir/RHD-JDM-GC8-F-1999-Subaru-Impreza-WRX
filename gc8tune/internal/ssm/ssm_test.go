package ssm

import (
	"bytes"
	"math"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

func TestFrame(t *testing.T) {
	got := frame(cmdInit)
	want := []byte{0x80, 0x10, 0xF0, 0x01, 0xBF, 0x40}
	if !bytes.Equal(got, want) {
		t.Fatalf("init frame = % X, want % X", got, want)
	}
	// One address read: 80 10 F0 05 A8 00 00 00 0E + checksum.
	got = frame(cmdRead, 0, 0, 0, 0x0E)
	sum := byte(0)
	for _, b := range got[:len(got)-1] {
		sum += b
	}
	if got[3] != 5 || got[len(got)-1] != sum {
		t.Fatalf("read frame = % X", got)
	}
}

func TestNextFrame(t *testing.T) {
	ok := frame(cmdInit)
	// Noise, then a frame with a bad checksum, then a good one split in two.
	bad := append([]byte(nil), ok...)
	bad[len(bad)-1] ^= 1
	stream := append([]byte{0x00, 0x13}, bad...)
	stream = append(stream, ok[:3]...)
	var frames int
	b := stream
	for {
		f, rest, st := nextFrame(b)
		b = rest
		if st == frameIncomplete {
			break
		}
		if st == frameOK {
			frames++
			_ = f
		}
	}
	if frames != 0 {
		t.Fatalf("found %d frames in a stream with none complete", frames)
	}
	b = append(b, ok[3:]...)
	f, rest, st := nextFrame(b)
	if st != frameOK || !bytes.Equal(f, ok) || len(rest) != 0 {
		t.Fatalf("split frame not recovered: state %d, % X", st, f)
	}
}

func client(e *SimECU) *Client {
	c := NewClient(e)
	c.Timeout = 300 * time.Millisecond
	return c
}

func TestInit(t *testing.T) {
	for _, echo := range []bool{false, true} {
		e := NewSimECU()
		e.Echo = echo
		c := client(e)
		info, err := c.Init()
		if err != nil {
			t.Fatalf("echo=%v: %v", echo, err)
		}
		if info.ROMID != "1604680405" {
			t.Errorf("rom id = %q", info.ROMID)
		}
		if len(info.Caps) != 32 {
			t.Errorf("caps = %d bytes", len(info.Caps))
		}
		if !info.Supports(1, 1) || info.Supports(32, 8) || info.Supports(0, 1) || info.Supports(99, 1) {
			t.Errorf("capability lookup wrong")
		}
		if !info.SubaruCodes() {
			t.Errorf("code format flag not seen")
		}
	}
}

func TestPollDecodes(t *testing.T) {
	e := NewSimECU()
	e.Echo = true
	want := map[string]float64{
		"rpm": 3250, "maf": 45.67, "maf_v": 2.5, "tps": 40, "ect": 88, "iat": 31,
		"stft": -3.125, "ltft": 6.25, "ign": 27.5, "knock": -2, "o2": 0.75, "inj_pw": 5.12,
		"wg": 40, "batt": 13.92, "speed": 96, "sw_idle": 0, "sw_neutral": 1, "map": 150, "boost": 50,
		"lambda": 0.875, "gear": 3, "idle_duty": 31.5, "baro": 100,
	}
	var ps []Param
	for _, p := range Available(&ECUInfo{Caps: e.Caps}, false) {
		if v, ok := want[p.ID]; ok {
			Encode(e.Mem, p, v)
			ps = append(ps, p)
		}
	}
	if len(ps) != len(want) {
		t.Fatalf("matched %d of %d parameters", len(ps), len(want))
	}
	pl, err := NewPlan(ps)
	if err != nil {
		t.Fatal(err)
	}
	c := client(e)
	got, err := c.Poll(pl)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range ps {
		// One raw count of slack: the ECU's resolution.
		tol := 1e-9
		if p.Conv != nil {
			tol = math.Abs(p.Conv(1)-p.Conv(0)) * 0.51
		}
		if math.Abs(got[i]-want[p.ID]) > tol {
			t.Errorf("%s = %v, want %v (±%v)", p.ID, got[i], want[p.ID], tol)
		}
	}
	// More addresses than fit one request are split up.
	if pl.Bytes() <= maxPerFrame/2 {
		t.Logf("plan reads %d bytes", pl.Bytes())
	}
	var many []uint32
	for a := uint32(0); a < 70; a++ {
		e.Mem[0x100+a] = byte(a)
		many = append(many, 0x100+a)
	}
	before := e.Requests
	b, err := c.ReadBytes(many)
	if err != nil {
		t.Fatal(err)
	}
	for i := range b {
		if b[i] != byte(i) {
			t.Fatalf("byte %d = %d", i, b[i])
		}
	}
	if n := e.Requests - before; n != 3 {
		t.Errorf("70 addresses took %d requests, want 3", n)
	}
	if e.Refused != 0 {
		t.Errorf("the client sent %d requests that were not reads", e.Refused)
	}
}

func TestSharedSwitchByte(t *testing.T) {
	a, _ := ParamByID("sw_idle")
	b, _ := ParamByID("sw_neutral")
	pl, err := NewPlan([]Param{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if pl.Bytes() != 1 {
		t.Errorf("two switches of one byte read %d bytes", pl.Bytes())
	}
	v := pl.decode([]byte{0x40})
	if v[0] != 1 || v[1] != 0 {
		t.Errorf("decode = %v", v)
	}
}

func TestRetryAndSilence(t *testing.T) {
	e := NewSimECU()
	e.Garble = 1 // first answer arrives damaged
	c := client(e)
	if _, err := c.Init(); err != nil {
		t.Fatalf("no retry after a damaged answer: %v", err)
	}
	e.Mute = true
	c.Timeout = 80 * time.Millisecond
	c.Retries = 1
	if _, err := c.Init(); err != ErrNoAnswer {
		t.Fatalf("silent ECU: err = %v", err)
	}
	// Echo only (interface powered, ignition off) is also "no answer".
	e.Echo = true
	if _, err := c.Init(); err != ErrNoAnswer {
		t.Fatalf("echo only: err = %v", err)
	}
}

func TestCodes(t *testing.T) {
	e := NewSimECU()
	e.Echo = true
	c := client(e)
	info, err := c.Init()
	if err != nil {
		t.Fatal(err)
	}
	codes, err := c.ReadCodes(info)
	if err != nil || len(codes) != 0 {
		t.Fatalf("clean ECU: %v %v", codes, err)
	}
	e.SetCode(0, 3, true, true)   // 22 knock sensor, present and memorised
	e.SetCode(1, 5, false, true)  // 31 throttle sensor, memorised only
	e.SetCode(10, 1, true, false) // a bit outside the table
	codes, err = c.ReadCodes(info)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 3 {
		t.Fatalf("codes = %+v", codes)
	}
	by := map[string]Code{}
	for _, k := range codes {
		by[k.Code] = k
	}
	if k := by["22"]; !k.Current || !k.Stored || k.Text == "" {
		t.Errorf("code 22 = %+v", k)
	}
	if k := by["31"]; k.Current || !k.Stored {
		t.Errorf("code 31 = %+v", k)
	}
	if k := by[""]; !k.Current || k.Where != "byte 11 bit 1" {
		t.Errorf("unlisted code = %+v", k)
	}
	if e.Refused != 0 {
		t.Errorf("reading codes sent %d non-read requests", e.Refused)
	}
	// An ECU with OBD-style codes is reported as such, not misread.
	info.Caps[29] &^= 0x80
	if _, err := c.ReadCodes(info); err != ErrCodeFormat {
		t.Errorf("err = %v", err)
	}
}

// The parameter table must stay internally consistent.
func TestParamTable(t *testing.T) {
	seen := map[string]bool{}
	keys := map[string]bool{}
	for _, k := range logdata.Known {
		keys[k.Key] = true
	}
	for _, p := range Params {
		if seen[p.ID] {
			t.Errorf("duplicate id %s", p.ID)
		}
		seen[p.ID] = true
		if p.Key != "" && !keys[p.Key] {
			t.Errorf("%s: unknown log channel %q", p.ID, p.Key)
		}
		if p.Size != 1 && p.Size != 2 {
			t.Errorf("%s: size %d", p.ID, p.Size)
		}
		if p.Bit == 0 && p.Conv == nil {
			t.Errorf("%s: no conversion", p.ID)
		}
		if p.CapByte == 0 && !p.Unverified {
			t.Errorf("%s: no capability flag and not marked unverified", p.ID)
		}
	}
	if _, err := NewPlan(Params); err != nil {
		t.Errorf("full plan: %v", err)
	}
}

func TestSimCar(t *testing.T) {
	f, err := tune.Parse(sim.Tune(sim.TuneOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	cal := model.Bind(f)
	e := NewSimCar(cal, 1)
	e.RealTime = false
	c := client(e)
	info, err := c.Init()
	if err != nil {
		t.Fatal(err)
	}
	var core []Param
	for _, p := range Available(info, false) {
		if p.Core {
			core = append(core, p)
		}
	}
	pl, err := NewPlan(core)
	if err != nil {
		t.Fatal(err)
	}
	idx := map[string]int{}
	for i, p := range core {
		idx[p.ID] = i
	}
	var rpmSeen, mafSeen bool
	for i := 0; i < 50; i++ {
		v, err := c.Poll(pl)
		if err != nil {
			t.Fatal(err)
		}
		if v[idx["rpm"]] > 500 && v[idx["rpm"]] < 8000 {
			rpmSeen = true
		}
		if v[idx["maf"]] > 1 && v[idx["maf_v"]] > 0.5 {
			mafSeen = true
		}
		if ect := v[idx["ect"]]; ect < 60 || ect > 110 {
			t.Fatalf("coolant %v", ect)
		}
	}
	if !rpmSeen || !mafSeen {
		t.Errorf("simulated car produced no plausible data (rpm %v, maf %v)", rpmSeen, mafSeen)
	}
	if e.Refused != 0 {
		t.Errorf("non-read requests: %d", e.Refused)
	}
}

// A damaged answer is asked for again at once, not after the time an
// answer is given has run out: on the owner's noisy line that wait made a
// reading take seconds.
func TestADamagedAnswerIsAskedForAgainAtOnce(t *testing.T) {
	e := NewSimECU()
	e.Echo = true
	e.Mem[0x0E], e.Mem[0x0F] = 0x1F, 0x40
	c := client(e)
	plan, err := NewPlan([]Param{Params[0]})
	if err != nil {
		t.Fatal(err)
	}
	e.Garble = 2 // two damaged answers in a row
	began := time.Now()
	v, err := c.Poll(plan)
	if err != nil || v[0] != 2000 {
		t.Fatalf("poll after two damaged answers: %v, %v", v, err)
	}
	if took := time.Since(began); took > c.Timeout/2 {
		t.Errorf("the reading took %s after two damaged answers; the wait for an answer (%s) was waited out", took, c.Timeout)
	}
	// Three in a row with two retries: said as damaged, not as silence.
	e.Garble = 3
	if _, err := c.Poll(plan); err != ErrDamaged {
		t.Errorf("three damaged answers: err = %v, want ErrDamaged", err)
	}
}

func TestDamagedAnswerIsOnlyAWholeFrameFromTheECU(t *testing.T) {
	good := []byte{0x80, 0xF0, 0x10, 0x02, 0xE8, 0x05}
	good = append(good, checksum(good))
	bad := append([]byte(nil), good...)
	bad[6] ^= 0x55
	echo := append([]byte(nil), bad...)
	echo[1], echo[2] = 0x10, 0xF0
	for _, tc := range []struct {
		name string
		b    []byte
		want bool
	}{
		{"good", good, false},
		{"damaged", bad, true},
		{"damaged, not all there yet", bad[:5], false},
		{"our own echo", echo, false},
		{"noise first", append([]byte{0x13}, bad...), false},
	} {
		if got := damagedAnswer(tc.b); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
