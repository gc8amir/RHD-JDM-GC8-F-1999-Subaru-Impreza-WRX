package ssm

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// strayPort is a simulated ECU behind a link that, when stray is set, hands
// over an answer nobody asked for ahead of the answer to the next read.
type strayPort struct {
	*SimECU
	stray  bool
	writes int
}

func (p *strayPort) Write(b []byte) (int, error) {
	p.writes++
	n, err := p.SimECU.Write(b)
	if p.stray && len(b) > 5 && b[4] == cmdRead {
		p.stray = false
		f := []byte{header, toolAdr, ecuAddr, 8, respRead, 9, 9, 9, 9, 9, 9, 9}
		f = append(f, checksum(f))
		p.mu.Lock()
		p.out = append(f, p.out...)
		p.mu.Unlock()
	}
	return n, err
}

// An answer arrives that nothing accounts for, and before the next read is
// written the ECU identifies itself, in the middle of the session. Where it
// identifies itself as another ECU (another ROM id), or with other
// capabilities (here without the two-digit trouble codes), its memory
// follows another layout: the reading fails with ErrOtherECU and so does
// everything after it, without a request being written. The reason names
// what changed, from what to what. Where it identifies itself as before,
// the reading is right.
func TestAnotherECUInTheMiddleOfTheSessionEndsIt(t *testing.T) {
	for _, change := range []string{"none", "rom id", "ssm id", "capabilities"} {
		t.Run(change, func(t *testing.T) {
			p := &strayPort{SimECU: NewSimECU()}
			p.Mem[0x0E], p.Mem[0x0F] = 0x20, 0x00
			p.SetCode(0, 1, false, true)
			c := NewClient(p)
			c.Timeout = 30 * time.Millisecond
			info, err := c.Init()
			if err != nil || !info.SubaruCodes() {
				t.Fatalf("identify: %+v, %v", info, err)
			}
			switch change {
			case "rom id":
				p.ROMID[0] ^= 1
			case "ssm id":
				p.SSMID[0] ^= 1
			case "capabilities":
				p.Caps[29] &^= 0x80
			}
			p.stray = true
			got, err := c.Poll(rpmPlan(t))
			if change == "none" {
				codes, cerr := c.ReadCodes(info)
				if err != nil || !slices.Equal(got, []float64{2048}) || cerr != nil || len(codes) != 1 || codes[0].Code != "24" {
					t.Fatalf("the same ECU after an answer nobody asked for: %v, %v; codes %+v, %v", got, err, codes, cerr)
				}
				return
			}
			if !errors.Is(err, ErrOtherECU) || got != nil {
				t.Fatalf("after the ECU identified itself with another %s: %v, %v; want ErrOtherECU and nothing", change, got, err)
			}
			msg := err.Error()
			if change == "rom id" && (!strings.Contains(msg, "1704680405") || !strings.Contains(msg, "1604680405")) {
				t.Errorf("the reason does not name both ROM ids: %s", msg)
			}
			if change == "ssm id" && (!strings.Contains(msg, "SSM id A11000") || !strings.Contains(msg, "SSM id A01000")) {
				t.Errorf("the reason does not name both SSM ids: %s", msg)
			}
			if change == "capabilities" && !strings.Contains(msg, "capabilities") {
				t.Errorf("the reason does not say the capabilities changed: %s", msg)
			}
			writes := p.writes
			if codes, err := c.ReadCodes(info); !errors.Is(err, ErrOtherECU) || codes != nil {
				t.Errorf("trouble codes after the change: %+v, %v", codes, err)
			}
			if got, err := c.Poll(rpmPlan(t)); !errors.Is(err, ErrOtherECU) || got != nil {
				t.Errorf("a reading after the change: %v, %v", got, err)
			}
			if _, err := c.Init(); !errors.Is(err, ErrOtherECU) {
				t.Errorf("identify after the change: %v", err)
			}
			if p.writes != writes {
				t.Errorf("%d requests written after the change was seen", p.writes-writes)
			}
		})
	}
}

// chattyPort is a simulated ECU behind an adapter that puts a byte of its
// own on the line every 50 milliseconds or so: never the beginning of an
// answer from the ECU.
type chattyPort struct {
	*SimECU
	last time.Time
}

func (p *chattyPort) Read(b []byte) (int, error) {
	n, err := p.SimECU.Read(b)
	if n == 0 && err == nil && time.Since(p.last) >= 50*time.Millisecond {
		p.last = time.Now()
		b[0] = '>'
		return 1, nil
	}
	return n, err
}

// The line never falls quiet, but nothing that arrives begins an answer
// from the ECU: no answer can be mistaken for a reading. The connection
// identifies the ECU and reads.
func TestBytesThatAreNotAnswersDoNotStopTheConnection(t *testing.T) {
	p := &chattyPort{SimECU: NewSimECU()}
	p.Mem[0x0E], p.Mem[0x0F] = 0x20, 0x00
	c := NewClient(p)
	info, err := c.Init()
	if err != nil || info.ROMID != "1604680405" {
		t.Fatalf("identify behind an adapter that sends bytes of its own: %+v, %v", info, err)
	}
	if got, err := c.Poll(rpmPlan(t)); err != nil || !slices.Equal(got, []float64{2048}) {
		t.Errorf("a reading: %v, %v", got, err)
	}
}

// A continuous read is still running when a connection opens: one an
// earlier connection could not stop. Its answers arrive with nothing
// asked, and a read of the same size would take them for its own. Init
// sends nothing and fails with ErrLineBusy. Once the read has ended, Init
// works.
func TestInitWaitsForAQuietLine(t *testing.T) {
	p := &writeCounter{SimECU: NewSimECU()}
	left, err := addressRequest([]uint32{0x0E, 0x0F}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SimECU.Write(left); err != nil {
		t.Fatal(err)
	}
	c := NewClient(p)
	for i := 0; i < 2; i++ {
		if info, err := c.Init(); !errors.Is(err, ErrLineBusy) || info != nil {
			t.Fatalf("identify %d on a line that carries a continuous read: %+v, %v; want ErrLineBusy", i+1, info, err)
		} else if !strings.Contains(err.Error(), "ignition off and on") {
			t.Errorf("the reason does not say what to do: %v", err)
		}
	}
	if p.writes != 0 {
		t.Fatalf("%d requests written on a busy line", p.writes)
	}
	p.SimECU.InterruptStream()
	if info, err := c.Init(); err != nil || info.ROMID != "1604680405" {
		t.Fatalf("identify on a quiet line: %+v, %v", info, err)
	}
}
