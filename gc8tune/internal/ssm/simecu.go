package ssm

import (
	"io"
	"math"
	"sync"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
)

// SimECU is a stand-in for the car on the other end of the serial link. It
// answers the identification and read requests the way an ECU does, from a
// memory image the caller (or a simulated engine) fills in. It exists so the
// live features can be tried and tested without a car.
type SimECU struct {
	mu sync.Mutex

	SSMID [3]byte
	ROMID [5]byte
	Caps  []byte
	Mem   map[uint32]byte

	Echo     bool // repeat every byte written, as a K-line interface does
	RealTime bool // deliver the answer at the pace of a 4800 baud line
	Mute     bool // answer nothing (ignition off)
	Garble   int  // corrupt the checksum of the next N answers

	// Refresh, when set, is called before each read request is answered.
	Refresh func(mem map[uint32]byte)

	// Refused counts requests that were neither identification nor read.
	// The client in this package never sends one; tests assert it stays 0.
	Refused int
	// Requests counts valid requests answered.
	Requests int

	in       []byte
	out      []byte
	outAt    time.Time // when the first byte of out becomes readable
	repeat   []byte    // fixed read request repeated until the simulated interrupt
	repeatAt time.Time
	timeout  time.Duration
	closed   bool
}

// NewSimECU returns an ECU that identifies as the AE481 and supports every
// parameter of the standard table.
func NewSimECU() *SimECU {
	e := &SimECU{
		SSMID: [3]byte{0xA0, 0x10, 0x00},
		ROMID: [5]byte{0x16, 0x04, 0x68, 0x04, 0x05},
		Caps:  make([]byte, 32),
		Mem:   map[uint32]byte{},
	}
	for _, p := range Params {
		if p.CapByte > 0 {
			e.Caps[p.CapByte-1] |= 1 << (p.CapBit - 1)
		}
	}
	e.Caps[29] |= 0x80 // two-digit Subaru trouble codes
	return e
}

// SetCode sets or clears a trouble code bit. byteNo counts from 0 within the
// block, bit from 1 to 8.
func (e *SimECU) SetCode(byteNo, bit int, current, stored bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	set := func(a uint32, on bool) {
		if on {
			e.Mem[a] |= 1 << (bit - 1)
		} else {
			e.Mem[a] &^= 1 << (bit - 1)
		}
	}
	set(dtcCurrent+uint32(byteNo), current)
	set(dtcStored+uint32(byteNo), stored)
}

// SetReadTimeout implements Port.
func (e *SimECU) SetReadTimeout(d time.Duration) error {
	e.mu.Lock()
	e.timeout = d
	e.mu.Unlock()
	return nil
}

// Close implements Port.
func (e *SimECU) Close() error {
	e.mu.Lock()
	e.closed = true
	e.repeat = nil
	e.mu.Unlock()
	return nil
}

// InterruptStream simulates the adapter physically stopping the ECU's
// repeats. Bytes already in transit remain available to the quiet check.
func (e *SimECU) InterruptStream() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return io.ErrClosedPipe
	}
	e.repeat = nil
	return nil
}

// Write implements Port: it takes request bytes and queues the answer.
func (e *SimECU) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, io.ErrClosedPipe
	}
	e.in = append(e.in, p...)
	if len(e.out) == 0 {
		e.outAt = time.Now()
	}
	if e.Echo {
		e.out = append(e.out, p...)
	}
	for {
		f, rest, state := nextFrame(e.in)
		if state == frameIncomplete {
			break
		}
		e.in = rest
		if state != frameOK || f[1] != ecuAddr || e.Mute {
			continue
		}
		req := f[4 : len(f)-1]
		ans := e.answer(req)
		if ans == nil {
			e.Refused++
			continue
		}
		e.Requests++
		e.queueAnswer(ans)
		if req[0] == cmdRead && req[1] == 1 {
			e.repeat = append([]byte(nil), req...)
			e.repeatAt = time.Now().Add(40 * time.Millisecond)
		}
	}
	return len(p), nil
}

func (e *SimECU) queueAnswer(ans []byte) {
	r := append([]byte{header, toolAdr, ecuAddr, byte(len(ans))}, ans...)
	sum := checksum(r)
	if e.Garble > 0 {
		e.Garble--
		sum ^= 0x55
	}
	e.out = append(e.out, append(r, sum)...)
}

func (e *SimECU) answer(req []byte) []byte {
	switch {
	case len(req) == 1 && req[0] == cmdInit:
		a := []byte{respInit}
		a = append(a, e.SSMID[:]...)
		a = append(a, e.ROMID[:]...)
		return append(a, e.Caps...)
	case len(req) >= 5 && req[0] == cmdRead && req[1] <= 1 && (len(req)-2)%3 == 0:
		if e.Refresh != nil {
			e.Refresh(e.Mem)
		}
		a := []byte{respRead}
		for i := 2; i < len(req); i += 3 {
			addr := uint32(req[i])<<16 | uint32(req[i+1])<<8 | uint32(req[i+2])
			a = append(a, e.Mem[addr])
		}
		return a
	}
	return nil
}

// Read implements Port.
func (e *SimECU) Read(p []byte) (int, error) {
	deadline := time.Now().Add(e.readTimeout())
	for {
		e.mu.Lock()
		if e.closed {
			e.mu.Unlock()
			return 0, io.ErrClosedPipe
		}
		if len(e.out) == 0 && e.repeat != nil && !e.Mute && !time.Now().Before(e.repeatAt) {
			e.outAt = time.Now()
			e.queueAnswer(e.answer(e.repeat))
			e.repeatAt = e.outAt.Add(40 * time.Millisecond)
		}
		n := len(e.out)
		if e.RealTime {
			// 4800 baud, 10 bits per byte: 480 bytes a second.
			ready := int(time.Since(e.outAt).Seconds() * 480)
			if ready < n {
				n = ready
			}
		}
		if n > len(p) {
			n = len(p)
		}
		if n > 0 {
			copy(p, e.out[:n])
			e.out = e.out[n:]
			e.outAt = e.outAt.Add(time.Duration(float64(n) / 480 * float64(time.Second)))
			e.mu.Unlock()
			return n, nil
		}
		e.mu.Unlock()
		if !time.Now().Before(deadline) {
			return 0, nil
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (e *SimECU) readTimeout() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.timeout <= 0 {
		return 50 * time.Millisecond
	}
	return e.timeout
}

// Encode stores a value in engineering units into the memory image, using
// the inverse of the parameter's conversion.
func Encode(mem map[uint32]byte, p Param, v float64) {
	if p.Bit > 0 {
		if v >= 0.5 {
			mem[p.Addr] |= 1 << (p.Bit - 1)
		} else {
			mem[p.Addr] &^= 1 << (p.Bit - 1)
		}
		return
	}
	raw := v
	if p.Conv != nil {
		// Every conversion in the table is a straight line.
		b := p.Conv(0)
		a := p.Conv(1) - b
		raw = (v - b) / a
	}
	max := 255.0
	if p.Size == 2 {
		max = 65535
	}
	raw = math.Round(math.Max(0, math.Min(max, raw)))
	if math.IsNaN(raw) {
		raw = 0
	}
	if p.Size == 2 {
		mem[p.Addr] = byte(uint16(raw) >> 8)
		mem[p.Addr+1] = byte(uint16(raw))
	} else {
		mem[p.Addr] = byte(raw)
	}
}

// simOnly names the value of the simulated engine that fills a parameter
// which has no log key. What such a parameter reports on the real ECU is
// not verified, so a recording does not use it as evidence and it carries
// no key; the simulated car still has to show something a car could show.
// Left empty, both would read -64 degrees for good.
var simOnly = map[string]string{
	"knock":       logdata.Knock,
	"ign_learned": logdata.FineKnock,
}

// NewSimCar returns a simulated ECU driven by the engine simulator running
// the given tune through a repeating mixed drive in real time. It is what
// the "simulated car" entry in the port list connects to.
func NewSimCar(cal *model.Cal, seed int64) *SimECU {
	e := NewSimECU()
	e.Echo = true
	e.RealTime = true
	eng := sim.NewEngine(cal, sim.DefaultTruth(), seed)
	script := sim.MixedDrive(1)
	var total float64
	for _, s := range script {
		total += s.Dur
	}
	last := time.Now()
	pos := 0.0
	e.Refresh = func(mem map[uint32]byte) {
		now := time.Now()
		dt := now.Sub(last).Seconds()
		last = now
		if dt > 2 {
			dt = 2
		}
		var smp sim.Sample
		const inner = 0.02
		steps := int(dt/inner) + 1
		for i := 0; i < steps; i++ {
			pos = math.Mod(pos+inner, total)
			sg, f := segmentAt(script, pos)
			rpm := sg.RPM0 + (sg.RPM1-sg.RPM0)*f
			tps := sg.TPS0 + (sg.TPS1-sg.TPS0)*f
			smp = eng.Step(inner, rpm, tps, sg.Gear)
		}
		for _, p := range Params {
			key := p.Key
			if key == "" {
				key = simOnly[p.ID]
			}
			if key == "" {
				continue
			}
			if v, ok := smp[key]; ok {
				Encode(mem, p, v)
			}
		}
	}
	return e
}

func segmentAt(script []sim.Segment, pos float64) (sim.Segment, float64) {
	for _, s := range script {
		if pos < s.Dur {
			return s, pos / s.Dur
		}
		pos -= s.Dur
	}
	return script[len(script)-1], 1
}
