package ssm

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"
)

// fifoLink is an ECU behind a link that can keep answers back and hand
// them over later, always in the order their requests were written, as a
// link does that stalls. An answer is made when its request is written,
// from what the ECU reads at that moment. It answers the two requests the
// client knows: identify, and a read that is answered once.
type fifoLink struct {
	// read is the byte the ECU reads at addr while it answers its k-th
	// read request (counted from 1).
	read func(k int, addr uint32) byte
	// until names the write (counted from 1) that lets the answer to
	// write w go: w itself for at once, a later one to keep it back, -1
	// for an answer that is lost. Without it every answer goes at once.
	until func(w int) int
	kept  []keptAnswer
	ready [][]byte
	// before holds frames that arrive ahead of whatever the next write
	// lets go: answers this client never asked for.
	before  [][]byte
	asked   []string // what was written: "i" for identify, "r22" for a read of 22 addresses
	reads   int
	timeout time.Duration
}

type keptAnswer struct {
	until int
	frame []byte
}

func (l *fifoLink) SetReadTimeout(d time.Duration) error { l.timeout = d; return nil }
func (l *fifoLink) Close() error                         { return nil }

func (l *fifoLink) Write(p []byte) (int, error) {
	var ans []byte
	switch {
	case bytes.Equal(p, frame(cmdInit)):
		l.asked = append(l.asked, "i")
		ans = append([]byte{respInit, 0xA0, 0x10, 0x00, 0x16, 0x04, 0x68, 0x04, 0x05}, make([]byte, 32)...)
	case len(p) >= 10 && (len(p)-7)%3 == 0 && p[4] == cmdRead && p[5] == 0 && checksum(p[:len(p)-1]) == p[len(p)-1]:
		l.reads++
		l.asked = append(l.asked, fmt.Sprintf("r%d", (len(p)-7)/3))
		ans = []byte{respRead}
		for i := 6; i < len(p)-1; i += 3 {
			ans = append(ans, l.read(l.reads, uint32(p[i])<<16|uint32(p[i+1])<<8|uint32(p[i+2])))
		}
	default:
		return 0, fmt.Errorf("fifoLink: neither identify nor a read that is answered once: % X", p)
	}
	f := append([]byte{header, toolAdr, ecuAddr, byte(len(ans))}, ans...)
	f = append(f, checksum(f))
	w := len(l.asked)
	until := w
	if l.until != nil {
		until = l.until(w)
	}
	l.ready = append(l.ready, l.before...)
	l.before = nil
	if until >= 0 {
		l.kept = append(l.kept, keptAnswer{until, f})
	}
	// In the order of writing: an answer that is due waits behind an
	// earlier one that is not.
	for len(l.kept) > 0 && l.kept[0].until <= w {
		l.ready = append(l.ready, l.kept[0].frame)
		l.kept = l.kept[1:]
	}
	return len(p), nil
}

func (l *fifoLink) Read(p []byte) (int, error) {
	if len(l.ready) == 0 {
		time.Sleep(min(l.timeout, time.Millisecond))
		return 0, nil
	}
	n := copy(p, l.ready[0])
	if n == len(l.ready[0]) {
		l.ready = l.ready[1:]
	} else {
		l.ready[0] = l.ready[0][n:]
	}
	return n, nil
}

func block(base uint32, n int) []uint32 {
	out := make([]uint32, n)
	for i := range out {
		out[i] = base + uint32(i)
	}
	return out
}

// allAre reports whether b has n bytes that all equal v.
func allAre(b []byte, n int, v byte) bool {
	return len(b) == n && !slices.ContainsFunc(b, func(x byte) bool { return x != v })
}

// The ECU of these tests reads, at every address, the number of the read
// request it is answering. A reading that is all "4" is the answer to the
// fourth read request.
func numbered(k int, _ uint32) byte { return byte(k) }

// An answer names neither its request nor the addresses it read. The
// answers to the three tries of one request are kept back until a request
// for other addresses, of the same length, is written; they then arrive
// ahead of that request's answer. Every try asked for a size of its own,
// so the late answers are told from the answer that is waited for: the
// reading is the one that was asked for last.
func TestALateAnswerOfTheSameSizeIsPassedOver(t *testing.T) {
	l := &fifoLink{read: numbered, until: func(w int) int {
		if w <= 3 {
			return 4
		}
		return w
	}}
	c := NewClient(l)
	c.Timeout = 5 * time.Millisecond
	got, err := c.ReadBytes(block(0x1000, 22))
	if !errors.Is(err, ErrNoAnswer) || got != nil {
		t.Fatalf("a read whose answers are kept back: %v, %v; want no answer and no bytes", got, err)
	}
	got, err = c.ReadBytes(block(0x2000, 22))
	if err != nil {
		t.Fatalf("the read after it: %v (written: %v)", err, l.asked)
	}
	if !allAre(got, 22, 4) {
		t.Errorf("the read after it returned %v; want 22 bytes of the fourth request's answer. Written: %v", got, l.asked)
	}
	if want := []string{"r22", "r23", "r24", "r25"}; !slices.Equal(l.asked, want) {
		t.Errorf("written: %v, want %v: every try asks for a size no answer still on its way has", l.asked, want)
	}
	// With nothing on its way any more, a request is as long as its addresses.
	got, err = c.ReadBytes(block(0x1000, 22))
	if err != nil || !allAre(got, 22, 5) || l.asked[len(l.asked)-1] != "r22" {
		t.Errorf("the read after that: %v, %v, written %v; want the fifth answer to a request of 22 addresses", got, err, l.asked)
	}
}

// A request can be lengthened by three addresses. When four answers of
// sizes next to each other may still arrive, no size is left for the next
// read. The ECU is then asked to identify itself first: its identification
// cannot be taken for the answer to a read, and it arrives after every
// answer that was asked for before it.
func TestWhenNoSizeIsLeftTheECUIdentifiesBeforeTheNextRead(t *testing.T) {
	l := &fifoLink{read: numbered, until: func(w int) int {
		if w <= 4 {
			return 5
		}
		return w
	}}
	c := NewClient(l)
	c.Timeout = 5 * time.Millisecond
	if _, err := c.ReadBytes(block(0x1000, 22)); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("a read whose answers are kept back: %v", err)
	}
	got, err := c.ReadBytes(block(0x2000, 22))
	if err != nil || !allAre(got, 22, 5) {
		t.Errorf("the read after it: %v, %v; want the answer to the fifth read request", got, err)
	}
	if want := []string{"r22", "r23", "r24", "r25", "i", "r22"}; !slices.Equal(l.asked, want) {
		t.Errorf("written: %v, want %v", l.asked, want)
	}
}

// The same, and the ECU does not identify itself either. Then nothing can
// tell a new answer from the old ones, and no read is written: the reading
// fails. Once the ECU answers again the next reading is right.
func TestWithoutAnIdentificationNoReadIsWrittenThatCouldBeMistaken(t *testing.T) {
	silent := true
	l := &fifoLink{read: numbered}
	l.until = func(w int) int {
		switch {
		case !silent:
			return w
		case l.asked[w-1] == "i":
			return -1
		}
		return 1 << 30
	}
	c := NewClient(l)
	c.Timeout = 5 * time.Millisecond
	for i := 0; i < 3; i++ {
		if got, err := c.ReadBytes(block(0x1000, 22)); !errors.Is(err, ErrNoAnswer) || got != nil {
			t.Fatalf("reading %d on a link that hands nothing over: %v, %v", i+1, got, err)
		}
	}
	if want := []string{"r22", "r23", "r24", "r25", "i", "i", "i", "i", "i"}; !slices.Equal(l.asked, want) {
		t.Fatalf("written: %v, want %v: four reads of four sizes, then only requests to identify", l.asked, want)
	}
	// The link hands over what it kept, and the ECU answers again.
	silent = false
	for i := range l.kept {
		l.kept[i].until = 0
	}
	got, err := c.ReadBytes(block(0x2000, 22))
	if err != nil || !allAre(got, 22, 5) {
		t.Errorf("the reading after the link came back: %v, %v; want the answer to the fifth read request (written: %v)", got, err, l.asked)
	}
	if n := len(l.asked); l.asked[n-2] != "i" || l.asked[n-1] != "r22" {
		t.Errorf("written: %v; want a request to identify, then the read", l.asked)
	}
}

// An answer arrives that this client never asked for: an answer to a read
// of seven addresses. What else is on its way is then unknown, and an
// answer of the right size that followed could be anyone's. The read ends
// at once without a value, and the ECU is asked to identify itself before
// the next read is written.
func TestAnAnswerNobodyAskedForEndsTheRead(t *testing.T) {
	l := &fifoLink{read: numbered}
	foreign := []byte{header, toolAdr, ecuAddr, 8, respRead, 9, 9, 9, 9, 9, 9, 9}
	l.before = [][]byte{append(foreign, checksum(foreign))}
	c := NewClient(l)
	c.Timeout = 50 * time.Millisecond
	c.Retries = 0
	began := time.Now()
	got, err := c.ReadBytes(block(0x1000, 22))
	if !errors.Is(err, errOutOfStep) || got != nil {
		t.Fatalf("a read that an answer nobody asked for arrived in: %v, %v; want it refused", got, err)
	}
	if took := time.Since(began); took > c.Timeout {
		t.Errorf("the read was given up after %v; the answer that cannot be accounted for ends it at once", took)
	}
	got, err = c.ReadBytes(block(0x1000, 22))
	if err != nil || !allAre(got, 22, 2) {
		t.Errorf("the read after it: %v, %v; want the answer to the second read request", got, err)
	}
	if want := []string{"r22", "i", "r22"}; !slices.Equal(l.asked, want) {
		t.Errorf("written: %v, want %v", l.asked, want)
	}
}

// Whatever a stalling link does with the answers, as long as it hands them
// over in the order their requests were written: a reading the client
// returns is the answer to the read it wrote last, never an older one, and
// no answer arrives that the client cannot account for.
func TestNoReadingIsAnOlderOne(t *testing.T) {
	for seed := int64(1); seed <= 3; seed++ {
		rng := rand.New(rand.NewSource(seed))
		calm := false
		l := &fifoLink{
			// Every read request reads its own number: the high byte at
			// even addresses, the low byte at odd ones.
			read: func(k int, a uint32) byte {
				if a&1 == 0 {
					return byte(k >> 8)
				}
				return byte(k)
			},
			until: func(w int) int {
				x := rng.Intn(100)
				switch {
				case calm:
					return w
				case x < 6:
					return -1
				case x < 40:
					return w + 1 + rng.Intn(7)
				}
				return w
			},
		}
		c := NewClient(l)
		c.Timeout = 2 * time.Millisecond
		current := func(addrs []uint32, got []byte) bool {
			if len(got) != len(addrs) {
				return false
			}
			for i, a := range addrs {
				if got[i] != l.read(l.reads, a) {
					return false
				}
			}
			return true
		}
		good, failed := 0, 0
		for i := 0; i < 160; i++ {
			addrs := block(uint32(0x2000+2*rng.Intn(64)), 2+rng.Intn(planMax-1))
			got, err := c.ReadBytes(addrs)
			switch {
			case errors.Is(err, errOutOfStep):
				t.Fatalf("seed %d, reading %d: %v: every answer on this link was asked for by this client. Written: %v", seed, i, err, l.asked)
			case err != nil:
				if failed++; got != nil {
					t.Fatalf("seed %d, reading %d failed (%v) and returned %v", seed, i, err, got)
				}
			case !current(addrs, got):
				t.Fatalf("seed %d, reading %d of %d addresses returned % X, which is not the answer to read request %d, the one written last. Written: %v", seed, i, len(addrs), got, l.reads, l.asked)
			default:
				good++
			}
		}
		idents := 0
		for _, a := range l.asked {
			if a == "i" {
				idents++
			}
		}
		if good < 40 || failed < 10 || idents == 0 {
			t.Errorf("seed %d: %d readings, %d failures, %d requests to identify; the test does not reach what it is for", seed, good, failed, idents)
		}
		t.Logf("seed %d: %d readings, %d failures, %d requests written, %d of them to identify", seed, good, failed, len(l.asked), idents)
		// The link stops stalling and hands over what it kept: readings come again.
		calm = true
		for i := range l.kept {
			l.kept[i].until = 0
		}
		addrs := block(0x2000, 6)
		got, err := c.ReadBytes(addrs)
		if err != nil || !current(addrs, got) {
			t.Errorf("seed %d: the first reading on the calm link: % X, %v (written since: %v)", seed, got, err, l.asked[max(0, len(l.asked)-8):])
		}
	}
}

// retainingPort is a simulated ECU behind a link that keeps one answer of
// a continuous read back when that read is interrupted, and hands it over
// after the next read request has been written, ahead of its answer.
type retainingPort struct {
	*SimECU
	kept  []byte
	state int      // 0 nothing kept yet, 1 kept, 2 being handed over, 3 handed over
	wrote [][]byte // every request written
}

func (p *retainingPort) InterruptStream() error {
	if p.state == 0 {
		p.SimECU.SetReadTimeout(300 * time.Millisecond)
		buf := make([]byte, 256)
		n, err := p.SimECU.Read(buf)
		if err != nil || n < 7 || checksum(buf[:n-1]) != buf[n-1] {
			return fmt.Errorf("fixture: no whole further answer to keep back: % X, %v", buf[:n], err)
		}
		p.kept, p.state = bytes.Clone(buf[:n]), 1
	}
	return p.SimECU.InterruptStream()
}

func (p *retainingPort) Write(b []byte) (int, error) {
	p.wrote = append(p.wrote, bytes.Clone(b))
	n, err := p.SimECU.Write(b)
	if err == nil && p.state == 1 && len(b) > 5 && b[4] == cmdRead {
		p.state = 2
	}
	return n, err
}

func (p *retainingPort) Read(b []byte) (int, error) {
	if p.state == 2 {
		n := copy(b, p.kept)
		if p.kept = p.kept[n:]; len(p.kept) == 0 {
			p.state = 3
		}
		return n, nil
	}
	return p.SimECU.Read(b)
}

// addressesIn is how many addresses a read request asks for.
func addressesIn(req []byte) int { return (len(req) - 7) / 3 }

// A continuous read of 22 bytes is stopped and the line is quiet. One of
// its answers is still on its way and arrives after the trouble codes have
// been asked for: 22 bytes of zero, which read as "no codes". The request
// for the codes asks for a size the stopped read did not have, so that
// answer is passed over and the stored code is reported.
func TestAnAnswerOfAStoppedContinuousReadIsNotReadAsTroubleCodes(t *testing.T) {
	p := &retainingPort{SimECU: NewSimECU()}
	defer p.Close()
	c := NewClient(p)
	c.Timeout = 200 * time.Millisecond
	info, err := c.Init()
	if err != nil {
		t.Fatal(err)
	}
	var ps []Param
	for i := range 2 * dtcBytes {
		ps = append(ps, Param{ID: fmt.Sprintf("b%d", i), Addr: uint32(0x300 + i), Size: 1})
	}
	pl, err := NewPlan(ps)
	if err != nil || pl.Bytes() != 2*dtcBytes || !c.CanStream(pl) {
		t.Fatalf("the selection: %v, %d bytes", err, pl.Bytes())
	}
	p.SetCode(0, 1, false, true)
	if err := c.StartStream(pl); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.NextStream(); err != nil {
		t.Fatal(err)
	}
	if err := c.StopStream(); err != nil {
		t.Fatal(err)
	}
	if p.state != 1 || !allAre(p.kept[5:len(p.kept)-1], 2*dtcBytes, 0) {
		t.Fatalf("fixture: kept % X in state %d; want one answer of 22 zero bytes", p.kept, p.state)
	}
	codes, err := c.ReadCodes(info)
	if err != nil {
		t.Fatalf("reading the codes: %v", err)
	}
	if p.state != 3 {
		t.Fatalf("fixture: the answer that was kept back never arrived (state %d)", p.state)
	}
	if len(codes) != 1 || !codes[0].Stored || codes[0].Current {
		t.Errorf("codes read: %+v; want the one stored code of the simulated ECU. The late answer of the stopped read holds 22 zero bytes", codes)
	}
	if n := addressesIn(p.wrote[len(p.wrote)-1]); n != 2*dtcBytes+1 {
		t.Errorf("the request for the codes asked for %d addresses; want %d, one more than the stopped read's answers have", n, 2*dtcBytes+1)
	}
}

// The trial that comes before a continuous read asks for one address more
// than the selection has, the continuous read for the selection as it is.
// An answer of the trial that arrives after the read has started is told
// from the read's answers by its size and is passed over.
func TestALateAnswerOfTheTrialIsNotTakenForTheContinuousRead(t *testing.T) {
	p := &retainingPort{SimECU: NewSimECU()}
	defer p.Close()
	p.Mem[0x110] = 17
	c := NewClient(p)
	c.Timeout = 200 * time.Millisecond
	pl, err := NewPlan([]Param{{ID: "v", Addr: 0x110, Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.StartTrialStream(pl); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if v, _, err := c.NextStream(); err != nil || !slices.Equal(v, []float64{17}) {
			t.Fatalf("answer %d of the trial: %v, %v", i+1, v, err)
		}
	}
	p.Mem[0x110] = 19 // what the answer that is kept back reads
	if err := c.StopStream(); err != nil {
		t.Fatal(err)
	}
	p.Mem[0x110] = 93
	if err := c.StartStream(pl); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if v, _, err := c.NextStream(); err != nil || !slices.Equal(v, []float64{93}) {
			t.Fatalf("answer %d of the continuous read: %v, %v; want 93, what the ECU reads now (the late answer of the trial reads 19)", i+1, v, err)
		}
	}
	if p.state != 3 {
		t.Fatalf("fixture: the answer that was kept back never arrived (state %d)", p.state)
	}
	if trial, read := addressesIn(p.wrote[0]), addressesIn(p.wrote[1]); len(p.wrote) != 2 || trial != 2 || read != 1 {
		t.Errorf("%d requests; the trial asked for %d addresses and the continuous read for %d; want 2 and 1 for a selection of one byte", len(p.wrote), trial, read)
	}
	if err := c.StopStream(); err != nil {
		t.Fatal(err)
	}
}

// Two continuous reads of one byte each, of different addresses, one after
// the other. An answer of the first arrives after the second has started.
// The second read asked for one address more, so the late answer is not
// read as its value.
func TestALateAnswerOfOneContinuousReadIsNotTakenForTheNext(t *testing.T) {
	p := &retainingPort{SimECU: NewSimECU()}
	defer p.Close()
	p.Mem[0x110], p.Mem[0x122] = 19, 93
	c := NewClient(p)
	c.Timeout = 200 * time.Millisecond
	a, _ := NewPlan([]Param{{ID: "a", Addr: 0x110, Size: 1}})
	b, _ := NewPlan([]Param{{ID: "b", Addr: 0x122, Size: 1}})
	if err := c.StartStream(a); err != nil {
		t.Fatal(err)
	}
	if v, _, err := c.NextStream(); err != nil || !slices.Equal(v, []float64{19}) {
		t.Fatalf("the first read: %v, %v", v, err)
	}
	if err := c.StopStream(); err != nil {
		t.Fatal(err)
	}
	if err := c.StartStream(b); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if v, _, err := c.NextStream(); err != nil || !slices.Equal(v, []float64{93}) {
			t.Fatalf("answer %d of the second read: %v, %v; want 93 (the late answer of the first read holds 19)", i+1, v, err)
		}
	}
	if p.state != 3 || addressesIn(p.wrote[1]) != 2 {
		t.Errorf("fixture state %d; the second read asked for %d addresses, want 2", p.state, addressesIn(p.wrote[1]))
	}
	if err := c.StopStream(); err != nil {
		t.Fatal(err)
	}
}
