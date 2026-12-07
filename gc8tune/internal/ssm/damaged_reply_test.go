package ssm

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"
)

// replyPort can substitute bytes at the ECU end of the simulated link. Count
// empty answer reads separately from the short drain before each request.
type replyPort struct {
	*SimECU
	change                      func(req, reply []byte, attempt int) []byte
	firstRead, emptyAnswerReads int
}

func (p *replyPort) Write(req []byte) (int, error) {
	n, err := p.SimECU.Write(req)
	if err == nil && p.change != nil {
		p.mu.Lock()
		p.out = p.change(req, p.out, p.Requests)
		p.mu.Unlock()
	}
	return n, err
}

func (p *replyPort) Read(b []byte) (int, error) {
	answer := p.readTimeout() == 60*time.Millisecond
	if answer && p.firstRead > 0 {
		b = b[:min(len(b), p.firstRead)]
		p.firstRead = 0
	}
	n, err := p.SimECU.Read(b)
	if answer && n == 0 {
		p.emptyAnswerReads++
	}
	return n, err
}

func badSum(b []byte) []byte {
	out := bytes.Clone(b)
	out[len(out)-1] ^= 0x55
	return out
}

func TestDamagedRecoveryWithoutAnswerTimeout(t *testing.T) {
	for _, tc := range []struct {
		name            string
		corrupt, writes int
	}{{"clean", 0, 1}, {"damaged_then_clean", 1, 3}} { // after a damaged answer: identify, then the read again
		t.Run(tc.name, func(t *testing.T) {
			p := &replyPort{SimECU: NewSimECU()}
			p.Garble = tc.corrupt
			p.Mem[0] = 91
			c := NewClient(p)
			c.Retries, c.Timeout = 1, 240*time.Millisecond
			start := time.Now()
			data, err := c.ReadBytes([]uint32{0})
			t.Logf("timeout %v; writes %d, empty answer reads %d, elapsed %v", c.Timeout, p.Requests, p.emptyAnswerReads, time.Since(start))
			if err != nil || !bytes.Equal(data, []byte{91}) || p.Requests != tc.writes || p.emptyAnswerReads != 0 {
				t.Fatalf("read %v, err %v, requests %d, empty reads %d", data, err, p.Requests, p.emptyAnswerReads)
			}
		})
	}
}

func TestDamagedReplyFraming(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stream    func(req, good []byte) []byte
		firstRead int
		want      error
	}{
		{"complete expected reply", func(_, g []byte) []byte { return badSum(g) }, 0, ErrDamaged},
		{"truncated", func(_, g []byte) []byte { return g[:len(g)-1] }, 0, ErrNoAnswer},
		{"noise", func(_, g []byte) []byte { return []byte{1, 2, 3, header, 0, 0, 0, 0} }, 0, ErrNoAnswer},
		{"damaged echo", func(req, _ []byte) []byte { return badSum(req) }, 0, ErrNoAnswer},
		{"damaged reply for another unit", func(_, g []byte) []byte { g[1] = ecuAddr; return g }, 0, ErrNoAnswer},
		{"damaged wrong command", func(_, g []byte) []byte { g[4] = respInit; return g }, 0, ErrNoAnswer},
		{"damaged wrong length", func(_, g []byte) []byte { g[3]++; return append(g, 0) }, 0, ErrNoAnswer},
		{"truncated followed by good", func(_, g []byte) []byte { return append(bytes.Clone(g[:len(g)-1]), g...) }, 0, nil},
		{"damaged then good in one read", func(_, g []byte) []byte { return append(badSum(g), g...) }, 0, nil},
		{"good reply spans two reads after damage", func(_, g []byte) []byte { return append(badSum(g), g...) }, 9, nil},
		{"wrong command then good", func(_, g []byte) []byte {
			other := bytes.Clone(g)
			other[4] = respInit
			other[len(other)-1] = checksum(other[:len(other)-1])
			return append(other, g...)
		}, 0, nil},
		{"junk length before good", func(_, g []byte) []byte { return append([]byte{header, 0, 1, 250, 1}, g...) }, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &replyPort{SimECU: NewSimECU(), firstRead: tc.firstRead}
			p.Mem[0] = 91
			p.change = func(req, g []byte, _ int) []byte { return tc.stream(req, g) }
			c := NewClient(p)
			c.Retries, c.Timeout = 0, 65*time.Millisecond
			got, err := c.ReadBytes([]uint32{0})
			if !errors.Is(err, tc.want) || (err == nil && !bytes.Equal(got, []byte{91})) || (err != nil && got != nil) || p.Requests != 1 {
				t.Fatalf("read %v, err %v, requests %d; expected %v", got, err, p.Requests, tc.want)
			}
			if errors.Is(tc.want, ErrNoAnswer) && p.emptyAnswerReads == 0 {
				t.Fatal("unrelated or incomplete traffic ended the request early")
			}
		})
	}
}

func TestDamagedIdentificationDoesNotUsePayloadAsReply(t *testing.T) {
	p := &replyPort{SimECU: NewSimECU()}
	p.change = func(_, good []byte, _ int) []byte {
		// A capability list can contain any bytes, including a valid-looking
		// short identification frame. Its identity has no independent framing.
		embedded := []byte{header, toolAdr, ecuAddr, 9, respInit, 1, 2, 3, 4, 5, 6, 7, 8}
		embedded = append(embedded, checksum(embedded))
		copy(good[13:], embedded)
		good[len(good)-1] = checksum(good[:len(good)-1]) ^ 0x55
		return good
	}
	c := NewClient(p)
	c.Retries = 0
	if info, err := c.Init(); info != nil || !errors.Is(err, ErrDamaged) || p.emptyAnswerReads != 0 {
		t.Fatalf("accepted embedded identity or delayed damaged reply: info %v, err %v, empty reads %d", info, err, p.emptyAnswerReads)
	}
}

func TestDamagedSecondBatch(t *testing.T) {
	for _, permanent := range []bool{false, true} {
		p := &replyPort{SimECU: NewSimECU()}
		var selected []Param
		var want []float64
		for i := range 34 {
			k := uint32(i)
			p.Mem[k] = byte(i + 1)
			selected = append(selected, Param{Addr: k, Size: 1})
			want = append(want, float64(i+1))
		}
		var batches [][]byte // the read requests written
		p.change = func(req, g []byte, _ int) []byte {
			if req[4] != cmdRead {
				return g
			}
			batches = append(batches, bytes.Clone(req))
			if attempt := len(batches); attempt == 2 || (attempt > 2 && permanent) {
				return badSum(g)
			}
			return g
		}
		c := NewClient(p)
		c.Retries = 1
		plan, err := NewPlan(selected)
		if err != nil {
			t.Fatal(err)
		}
		values, err := c.Poll(plan)
		// The second batch is written again. The answer to the damaged
		// request may still arrive, so the request asks for the same
		// addresses and one more, one the ECU answered in the first batch:
		// its answer has another size (prepare).
		if len(batches) != 3 || bytes.Equal(batches[0], batches[1]) {
			t.Fatalf("retried the wrong batch: %d requests", len(batches))
		}
		second, again := addressesOf(batches[1]), addressesOf(batches[2])
		if len(again) != len(second)+1 || !slices.Equal(again[:len(second)], second) || !slices.Contains(addressesOf(batches[0]), again[len(second)]) {
			t.Fatalf("the second batch % X was written again as % X", batches[1], batches[2])
		}
		if permanent {
			if !errors.Is(err, ErrDamaged) || values != nil {
				t.Fatalf("partial scan returned %v: %v", values, err)
			}
		} else if err != nil || !slices.Equal(values, want) {
			t.Fatalf("retried scan returned %v: %v", values, err)
		}
	}
}
