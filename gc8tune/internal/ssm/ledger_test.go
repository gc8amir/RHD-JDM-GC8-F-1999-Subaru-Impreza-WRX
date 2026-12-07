package ssm

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"
)

// onceEachPort is a simulated ECU that answers a read request naming an
// address more than once with one byte for each address it names, once:
// a shorter answer, of another size. Behind it is a link that keeps the
// answers to the first reads back until the next request is written
// (always in the order they were made). It records every request.
type onceEachPort struct {
	*SimECU
	keepFirst int // reads whose answers are kept back
	reads     int
	waiting   []byte
	wrote     [][]byte
}

func (p *onceEachPort) Write(b []byte) (int, error) {
	p.wrote = append(p.wrote, bytes.Clone(b))
	p.mu.Lock()
	p.out = append(p.out, p.waiting...)
	p.waiting = nil
	p.mu.Unlock()
	req := b
	if len(b) > 7 && b[4] == cmdRead {
		p.reads++
		var once []uint32
		for i := 6; i+2 < len(b)-1; i += 3 {
			if a := uint32(b[i])<<16 | uint32(b[i+1])<<8 | uint32(b[i+2]); !slices.Contains(once, a) {
				once = append(once, a)
			}
		}
		var err error
		if req, err = addressRequest(once, b[5] == 1); err != nil {
			return 0, err
		}
	}
	p.mu.Lock()
	before := len(p.out)
	p.mu.Unlock()
	if _, err := p.SimECU.Write(req); err != nil {
		return 0, err
	}
	if b[4] == cmdRead && p.reads <= p.keepFirst {
		p.mu.Lock()
		p.waiting = append(p.waiting, p.out[before:]...)
		p.out = p.out[:before]
		p.mu.Unlock()
	}
	return len(b), nil
}

// twiceIn reports whether a request names an address more than once.
func twiceIn(req []byte) bool {
	var seen []uint32
	for i := 6; i+2 < len(req)-1; i += 3 {
		a := uint32(req[i])<<16 | uint32(req[i+1])<<8 | uint32(req[i+2])
		if slices.Contains(seen, a) {
			return true
		}
		seen = append(seen, a)
	}
	return false
}

// An ECU that answers a request naming an address twice with one byte per
// address gives a shorter answer, which can pass for the answer to another
// request. No request names an address twice. With answers kept back by
// the link, every reading is the ECU's: 2,048 rpm and 0 V at the front
// oxygen sensor, the trouble code it holds; or the reading fails without
// values.
func TestNoRequestNamesAnAddressTwice(t *testing.T) {
	for _, keep := range []int{0, 1, 3} {
		p := &onceEachPort{SimECU: NewSimECU(), keepFirst: keep}
		p.Mem[0x0E], p.Mem[0x0F] = 0x20, 0x00
		p.Mem[0x16], p.Mem[0x17] = 0, 0
		for a := uint32(0x08); a < 0x60; a++ {
			if a != 0x0E && a != 0x0F && a != 0x16 && a != 0x17 {
				p.Mem[a] = 0x80
			}
		}
		p.SetCode(0, 1, false, true)
		c := NewClient(p)
		c.Timeout = 8 * time.Millisecond
		info, err := c.Init()
		if err != nil {
			t.Fatal(err)
		}
		var selected []Param
		for _, id := range []string{"rpm", "maf", "maf_v", "tps", "ect", "iat", "stft", "ltft", "map", "boost", "baro", "ign", "knock", "ign_learned", "o2", "o2_rear", "lambda", "inj_pw"} {
			def, ok := ParamByID(id)
			if !ok {
				t.Fatalf("no %s in the table", id)
			}
			selected = append(selected, def)
		}
		plan, err := NewPlan(selected)
		if err != nil {
			t.Fatal(err)
		}
		oxygen := slices.IndexFunc(selected, func(p Param) bool { return p.ID == "o2" })
		good := 0
		for i := 0; i < 6; i++ {
			codes, err := c.ReadCodes(info)
			if err == nil && (len(codes) != 1 || codes[0].Code != "24" || !codes[0].Stored) {
				t.Fatalf("keeping %d back, codes %d: %+v; want the stored code 24", keep, i, codes)
			}
			if err != nil && codes != nil {
				t.Fatalf("keeping %d back, codes %d failed (%v) and returned %+v", keep, i, err, codes)
			}
			got, err := c.Poll(plan)
			switch {
			case err != nil && got != nil:
				t.Fatalf("keeping %d back, reading %d failed (%v) and returned %v", keep, i, err, got)
			case err != nil:
			case got[0] != 2048 || got[oxygen] != 0:
				t.Fatalf("keeping %d back, reading %d: %v rpm and %v V; want 2048 rpm and 0 V", keep, i, got[0], got[oxygen])
			default:
				good++
			}
		}
		if good < 3 {
			t.Errorf("keeping %d back: %d good readings of 6", keep, good)
		}
		for _, w := range p.wrote {
			if twiceIn(w) {
				t.Fatalf("keeping %d back: a request named an address twice: % X", keep, w)
			}
		}
	}
	// A read that names an address twice is refused, and nothing is sent.
	p := &onceEachPort{SimECU: NewSimECU()}
	c := NewClient(p)
	if got, err := c.ReadBytes([]uint32{0x0E, 0x0F, 0x0E}); !errors.Is(err, errTwice) || got != nil || len(p.wrote) != 0 {
		t.Errorf("a read naming 0x0E twice: % X, %v, %d requests written; want it refused before anything is sent", got, err, len(p.wrote))
	}
}

// writeCounter counts the requests written to a simulated ECU.
type writeCounter struct {
	*SimECU
	writes int
}

func (p *writeCounter) Write(b []byte) (int, error) {
	p.writes++
	return p.SimECU.Write(b)
}

// Every request to identify that is written is in the ledger, however many
// go unanswered. When the ECU answers again, the first answer clears them,
// and the readings are right.
func TestEveryRequestToIdentifyIsEntered(t *testing.T) {
	for _, tries := range []int{8, 9, 40} {
		p := &writeCounter{SimECU: NewSimECU()}
		p.Mute = true
		c := NewClient(p)
		c.Retries, c.Timeout = 0, 3*time.Millisecond
		for i := 0; i < tries; i++ {
			if _, err := c.Init(); err == nil {
				t.Fatal("a silent ECU identified itself")
			}
		}
		entered := 0
		for _, e := range c.out {
			if e.kind == askedIdent {
				entered++
			}
		}
		if entered != p.writes || p.writes != tries {
			t.Errorf("%d tries: %d requests to identify written, %d in the ledger", tries, p.writes, entered)
		}
		p.Mute = false
		p.Mem[0x0E], p.Mem[0x0F] = 0x20, 0x00
		got, err := c.Poll(rpmPlan(t))
		if err != nil || !slices.Equal(got, []float64{2048}) {
			t.Errorf("%d tries: the reading once the ECU answers: %v, %v", tries, got, err)
		}
		if len(c.out) != 0 {
			t.Errorf("%d tries: %d requests still in the ledger after an answer to the last one", tries, len(c.out))
		}
	}
}

// An ECU that does not answer at all (the ignition is off) gets about three
// requests every four seconds from the live link, and each stays in the
// ledger. An hour of that is about 2,700 of them: the link goes on asking,
// and once the ECU answers, a reading clears them all.
func TestAnHourWithoutAnswersLeavesTheLinkAsking(t *testing.T) {
	p := &writeCounter{SimECU: NewSimECU()}
	p.Mem[0x0E], p.Mem[0x0F] = 0x20, 0x00
	c := NewClient(p)
	c.Timeout = 50 * time.Millisecond
	c.began = true
	c.out = make([]asked, 2700)
	for i := range c.out {
		c.out[i] = asked{kind: askedIdent}
	}
	if info, err := c.Init(); err != nil || info.ROMID != "1604680405" {
		t.Fatalf("identify after an hour without answers: %+v, %v", info, err)
	}
	got, err := c.Poll(rpmPlan(t))
	if err != nil || !slices.Equal(got, []float64{2048}) || p.writes != 2 || len(c.out) != 0 {
		t.Errorf("the reading after it: %v, %v; %d requests written, %d still in the ledger", got, err, p.writes, len(c.out))
	}
}

// With maxOut requests unanswered, nothing more is written: not a request
// to identify, not a read.
func TestNothingIsWrittenOnceTheLedgerIsFull(t *testing.T) {
	p := &writeCounter{SimECU: NewSimECU()}
	c := NewClient(p)
	c.Timeout = 3 * time.Millisecond
	c.began = true
	c.out = make([]asked, maxOut)
	for i := range c.out {
		c.out[i] = asked{kind: askedIdent}
	}
	if _, err := c.Init(); !errors.Is(err, ErrUnanswered) {
		t.Errorf("identify with a full ledger: %v", err)
	}
	c.out[0] = asked{kind: askedOnce, size: 2}
	if got, err := c.ReadBytes([]uint32{0x0E, 0x0F}); !errors.Is(err, ErrUnanswered) || got != nil {
		t.Errorf("a read with a full ledger: % X, %v", got, err)
	}
	if p.writes != 0 {
		t.Errorf("%d requests written with a full ledger", p.writes)
	}
}

// A damaged answer does not show which request it answered: its size byte
// may be the damaged one. It frees no size. Before the read is written
// again, the ECU identifies itself.
func TestADamagedAnswerFreesNoSize(t *testing.T) {
	c := NewClient(NewSimECU())
	c.out = []asked{{kind: askedOnce, size: 22}, {kind: askedOnce, size: 6}}
	if err := c.gotDamaged(respRead, 6); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
	if c.free(6, 0) != 0 || len(c.out) != 2 {
		t.Errorf("after a damaged answer of 6 bytes: ledger %v, size 6 free: %v", c.out, c.free(6, 0) == 6)
	}

	p := &splitPort{SimECU: NewSimECU()}
	p.Garble = 1
	p.Mem[0x0E], p.Mem[0x0F] = 0x20, 0x00
	c = NewClient(p)
	c.Timeout = 200 * time.Millisecond
	got, err := c.Poll(rpmPlan(t))
	if err != nil || !slices.Equal(got, []float64{2048}) {
		t.Fatalf("a reading whose first answer is damaged: %v, %v", got, err)
	}
	if w := p.wrote; len(w) != 3 || addressesIn(w[0]) != 2 || !bytes.Equal(w[1], frame(cmdInit)) || !bytes.Equal(w[2], w[0]) {
		t.Errorf("requests written: % X; want the read, a request to identify, and the read again", w)
	}
}

// Answers keep arriving that no request of this client asked for: another
// continuous read runs on the line. Nothing that arrives can be told from
// the answer to a read of the same size, so no read is written: the
// reading fails with ErrLineBusy, at once and again, and returns nothing.
func TestAnswersNobodyAskedForKeepEveryReadOff(t *testing.T) {
	p := &writeCounter{SimECU: NewSimECU()}
	p.Mem[0x0E], p.Mem[0x0F] = 0x10, 0x00 // what the other read reads: engine speed
	p.Mem[0x13], p.Mem[0x14] = 0x00, 200  // air flow, 2 g/s
	c := NewClient(p)
	c.Timeout = 100 * time.Millisecond
	if _, err := c.Init(); err != nil {
		t.Fatal(err)
	}
	other, err := addressRequest([]uint32{0x0E, 0x0F}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SimECU.Write(other); err != nil {
		t.Fatal(err)
	}
	maf, _ := ParamByID("maf")
	pl, err := NewPlan([]Param{maf})
	if err != nil || pl.Bytes() != 2 {
		t.Fatal(err)
	}
	before := p.writes
	for i := 0; i < 3; i++ {
		got, err := c.Poll(pl)
		if !errors.Is(err, ErrLineBusy) || got != nil {
			t.Fatalf("reading %d with another continuous read on the line: %v, %v; want ErrLineBusy and nothing", i+1, got, err)
		}
	}
	if p.writes != before {
		t.Errorf("%d requests written while the line was busy", p.writes-before)
	}
	// The other read ends: the line falls quiet, and reading works again.
	p.SimECU.InterruptStream()
	got, err := c.Poll(pl)
	if err != nil || !slices.Equal(got, []float64{2}) {
		t.Errorf("the reading once the line is quiet: %v, %v; want 2 g/s", got, err)
	}
}
