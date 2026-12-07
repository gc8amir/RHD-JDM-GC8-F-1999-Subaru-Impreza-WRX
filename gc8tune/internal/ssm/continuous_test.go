package ssm

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"testing"
	"time"
)

type repeatPort struct {
	*SimECU
	start     func([]byte) (int, error)
	interrupt func() error
	parts     [][]byte
}

func (p *repeatPort) Write(b []byte) (int, error) {
	if p.start != nil && b[4] == cmdRead && b[5] == 1 {
		return p.start(b)
	}
	return p.SimECU.Write(b)
}

func (p *repeatPort) Read(b []byte) (int, error) {
	if len(p.parts) == 0 {
		return p.SimECU.Read(b)
	}
	n := copy(b, p.parts[0])
	p.parts[0] = p.parts[0][n:]
	if len(p.parts[0]) == 0 {
		p.parts = p.parts[1:]
	}
	return n, nil
}

func (p *repeatPort) InterruptStream() error {
	if p.interrupt != nil {
		return p.interrupt()
	}
	return p.SimECU.InterruptStream()
}

func ecuRepeat(payload ...byte) []byte {
	body := append([]byte{header, toolAdr, ecuAddr, byte(len(payload))}, payload...)
	return append(body, checksum(body))
}

func repeatFixture(t *testing.T, p Port) (*Client, *Plan) {
	t.Helper()
	c := NewClient(p)
	c.Retries = 0
	c.Timeout = 100 * time.Millisecond
	pl, err := NewPlan([]Param{{ID: "fixture", Addr: 0x110, Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	return c, pl
}

func TestContinuousEligibilityAndNoUnrequestedTransmit(t *testing.T) {
	// A USB/Bluetooth OS port with only the usual serial methods.
	ordinary := struct{ Port }{NewSimECU()}
	c, pl := repeatFixture(t, ordinary)
	qualified := NewClient(NewSimECU())
	var many []Param
	for i := range 33 {
		many = append(many, Param{Addr: uint32(i), Size: 1})
	}
	big, _ := NewPlan(many)
	empty, _ := NewPlan(nil)
	for _, tc := range []struct {
		client *Client
		plan   *Plan
	}{{c, pl}, {qualified, big}, {qualified, empty}, {qualified, nil}} {
		tc.client.Trace = func(dir string, b []byte) { t.Fatal("ineligible stream touched the wire", dir, b) }
		if tc.client.CanStream(tc.plan) || tc.client.StartStream(tc.plan) == nil {
			t.Fatal("ineligible stream accepted")
		}
		if err := tc.client.StopStream(); err != nil {
			t.Fatal("ordinary polling should remain available", err)
		}
	}
}

func TestContinuousFramingClockAndFixedPlan(t *testing.T) {
	p := &repeatPort{SimECU: NewSimECU()}
	c, pl := repeatFixture(t, p)
	p.start = func(req []byte) (int, error) {
		if !bytes.Equal(req, frame(cmdRead, 1, 0, 1, 0x10)) {
			t.Fatalf("unexpected stream request %X", req)
		}
		first := ecuRepeat(respRead, 41)
		second := ecuRepeat(respRead, 42)
		p.parts = [][]byte{
			append([]byte{7, 8, 0x80, 0x44, 0x11, 0xfe, 0x22}, req[:3]...),
			append(slices.Clone(req[3:]), first[:4]...),
			append(slices.Clone(first[4:]), second...),
		}
		return len(req), nil
	}
	if err := c.StartStream(pl); err != nil {
		t.Fatal(err)
	}
	pl.Params[0].Conv = func(float64) float64 { return 555 }
	if _, err := c.Poll(pl); err == nil {
		t.Fatal("one-shot poll entered continuous session")
	}
	if _, err := c.Init(); err == nil {
		t.Fatal("identify entered continuous session")
	}
	if err := c.StartStream(pl); err == nil {
		t.Fatal("replaced active stream layout")
	}
	before := time.Now()
	a, at, err := c.NextStream()
	if err != nil || !slices.Equal(a, []float64{41}) || at.Before(before) {
		t.Fatalf("first %v at %v: %v", a, at, err)
	}
	b, bt, err := c.NextStream()
	if err != nil || !slices.Equal(b, []float64{42}) || !bt.Equal(at) {
		t.Fatalf("coalesced frame %v at %v, first %v: %v", b, bt, at, err)
	}
	// Late old data in the OS queue must not leak into a new same-sized
	// plan; the stream payload has no addresses of its own.
	p.parts = [][]byte{ecuRepeat(respRead, 99)}
	if err := c.StopStream(); err != nil {
		t.Fatal(err)
	}
	p.start = nil
	other, _ := NewPlan([]Param{{Addr: 0x122, Size: 1}})
	p.Mem[0x122] = 63
	if err := c.StartStream(other); err != nil {
		t.Fatal(err)
	}
	v, _, err := c.NextStream()
	if err != nil || !slices.Equal(v, []float64{63}) {
		t.Fatalf("new layout %v: %v", v, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestContinuousInvalidReplyYieldsNoSample(t *testing.T) {
	bad := ecuRepeat(respRead, 20)
	bad[len(bad)-1]++
	foreign := ecuRepeat(respRead, 22)
	foreign[2] = 0x18
	foreign[len(foreign)-1] = checksum(foreign[:len(foreign)-1])
	for name, data := range map[string][]byte{
		"corrupt": bad, "wrong size": ecuRepeat(respRead, 9, 10),
		"wrong command": ecuRepeat(respInit, 10), "wrong ECU": foreign,
		"partial": {header, toolAdr, ecuAddr, 2, respRead}, "silent": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := &repeatPort{SimECU: NewSimECU()}
			c, pl := repeatFixture(t, p)
			p.start = func(b []byte) (int, error) {
				p.parts = [][]byte{data}
				return len(b), nil
			}
			if err := c.StartStream(pl); err != nil {
				t.Fatal(err)
			}
			v, at, err := c.NextStream()
			if err == nil || v != nil || !at.IsZero() {
				t.Fatalf("bad stream returned %v at %v: %v", v, at, err)
			}
			if _, err := c.Poll(pl); err == nil {
				t.Fatal("fell back without a verified physical stop")
			}
			if err := c.StopStream(); err != nil {
				t.Fatal(err)
			}
			p.Mem[0x110] = 67
			got, err := c.Poll(pl)
			if err != nil || !slices.Equal(got, []float64{67}) {
				t.Fatalf("ordinary fallback %v: %v", got, err)
			}
		})
	}
}

func TestContinuousRejectsEmbeddedDataFromFragmentedWrongLayout(t *testing.T) {
	p := &repeatPort{SimECU: NewSimECU()}
	c, pl := repeatFixture(t, p)
	nested := ecuRepeat(respRead, 222)
	other := ecuRepeat(append([]byte{respRead}, nested...)...)
	p.start = func(req []byte) (int, error) {
		p.parts = [][]byte{other[:5], other[5:]}
		return len(req), nil
	}
	if err := c.StartStream(pl); err != nil {
		t.Fatal(err)
	}
	got, _, err := c.NextStream()
	if err == nil || got != nil {
		t.Fatalf("decoded data embedded in another layout: %v", got)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSimulatedStreamProducesNewFramesForOneReadRequest(t *testing.T) {
	e := NewSimECU()
	e.Echo = true
	e.Refresh = func(mem map[uint32]byte) { mem[0x110]++ }
	c, pl := repeatFixture(t, e)
	if err := c.StartStream(pl); err != nil {
		t.Fatal(err)
	}
	prev := time.Time{}
	for i := 1; i <= 4; i++ {
		v, at, err := c.NextStream()
		if err != nil || !slices.Equal(v, []float64{float64(i)}) || !at.After(prev) {
			t.Fatalf("frame %d: %v at %v; err %v", i, v, at, err)
		}
		prev = at
	}
	if e.Requests != 1 || e.Refused != 0 {
		t.Fatalf("sent %d requests and %d refusals", e.Requests, e.Refused)
	}
	if err := c.StopStream(); err != nil {
		t.Fatal(err)
	}
	// The ordinary read has the size of the stopped one: the ECU
	// identifies itself before it is written.
	if v, err := c.Poll(pl); err != nil || !slices.Equal(v, []float64{5}) || e.Requests != 3 {
		t.Fatalf("one-shot resumption %v, %d requests: %v", v, e.Requests, err)
	}
}

func TestContinuousUncertainStartAndFailedStop(t *testing.T) {
	for _, reason := range []string{"short start", "interrupt error", "traffic continues", "read error", "blocked interrupt"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			p := &repeatPort{SimECU: NewSimECU()}
			c, pl := repeatFixture(t, p)
			if reason == "short start" {
				p.start = func(b []byte) (int, error) { return len(b) - 1, nil }
			}
			err := c.StartStream(pl)
			if (reason == "short start") != errors.Is(err, io.ErrShortWrite) || (reason != "short start" && err != nil) {
				t.Fatalf("unexpected start: %v", err)
			}
			if _, err := c.Init(); err == nil {
				t.Fatal("a failed or active stream must still own the wire")
			}
			release := make(chan struct{})
			defer close(release)
			switch reason {
			case "interrupt error":
				p.interrupt = func() error { return errors.New("driver refused interrupt") }
			case "traffic continues":
				p.interrupt = func() error { return nil } // ECU keeps sending
			case "read error":
				p.interrupt = p.SimECU.Close // BREAK reports success, subsequent read fails
			case "blocked interrupt":
				p.interrupt = func() error { <-release; return io.ErrClosedPipe }
			}
			err = c.StopStream()
			if reason == "short start" {
				if err != nil {
					t.Fatalf("could not stop after ambiguous send: %v", err)
				}
				if _, err := c.Init(); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("unverified stop accepted")
			}
			if v, err := c.Poll(pl); err == nil || v != nil {
				t.Fatal("poisoned link returned data")
			}
			if err := c.StopStream(); err == nil {
				t.Fatal("poisoned link was reused")
			}
		})
	}
}
