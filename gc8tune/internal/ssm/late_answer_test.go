package ssm

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"
)

// heldLink is an ECU behind a link that can hold answers back, as a
// Bluetooth link does when it stalls, and hand them over later in the
// order they were made. The answer to a request arrives turn after the
// request was written, unless held names a later request: then it is kept
// until that request is written, and handed over at once.
type heldLink struct {
	mu      sync.Mutex
	mem     map[uint32]byte
	turn    time.Duration
	held    map[int]int // request number (from 1) → the request whose writing lets its answer go
	kept    map[int][]byte
	ready   []heldAnswer
	sizes   []int // addresses asked for by each request, in order; 0 for a request to identify
	timeout time.Duration
}

type heldAnswer struct {
	at    time.Time
	frame []byte
}

func (l *heldLink) SetReadTimeout(d time.Duration) error {
	l.mu.Lock()
	l.timeout = d
	l.mu.Unlock()
	return nil
}

func (l *heldLink) Close() error { return nil }

func (l *heldLink) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var ans []byte
	switch {
	case slices.Equal(p, frame(cmdInit)):
		ans = append([]byte{respInit, 0xA0, 0x10, 0x00, 0x16, 0x04, 0x68, 0x04, 0x05}, make([]byte, 32)...)
	case len(p) >= 7 && p[4] == cmdRead:
		ans = []byte{respRead}
		for i := 6; i+2 < len(p)-1; i += 3 {
			ans = append(ans, l.mem[uint32(p[i])<<16|uint32(p[i+1])<<8|uint32(p[i+2])])
		}
	default:
		return 0, fmt.Errorf("heldLink: neither identify nor a read request: % X", p)
	}
	f := []byte{header, toolAdr, ecuAddr, byte(len(ans))}
	f = append(f, ans...)
	f = append(f, checksum(f))
	if ans[0] == respInit {
		l.sizes = append(l.sizes, 0) // a request to identify
	} else {
		l.sizes = append(l.sizes, len(ans)-1)
	}
	n := len(l.sizes)
	now := time.Now()
	// Answers this request lets go come first: they were asked for earlier.
	var let []int
	for k, by := range l.held {
		if by == n && l.kept[k] != nil {
			let = append(let, k)
		}
	}
	sort.Ints(let)
	for _, k := range let {
		l.ready = append(l.ready, heldAnswer{now, l.kept[k]})
		delete(l.kept, k)
	}
	if _, hold := l.held[n]; hold {
		if l.kept == nil {
			l.kept = map[int][]byte{}
		}
		l.kept[n] = f
	} else {
		l.ready = append(l.ready, heldAnswer{now.Add(l.turn), f})
	}
	return len(p), nil
}

func (l *heldLink) Read(p []byte) (int, error) {
	l.mu.Lock()
	deadline := time.Now().Add(l.timeout)
	l.mu.Unlock()
	for {
		l.mu.Lock()
		if len(l.ready) > 0 && !time.Now().Before(l.ready[0].at) {
			n := copy(p, l.ready[0].frame)
			l.ready = l.ready[1:]
			l.mu.Unlock()
			return n, nil
		}
		l.mu.Unlock()
		if !time.Now().Before(deadline) {
			return 0, nil
		}
		time.Sleep(time.Millisecond)
	}
}

func (l *heldLink) asked() []int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]int(nil), l.sizes...)
}

// lateFixture is a reading of 64 single bytes, which takes more than one
// request, on a link whose every byte is its address's own number.
func lateFixture(t *testing.T, held map[int]int) (*heldLink, *Client, *Plan, []Param) {
	t.Helper()
	l := &heldLink{mem: map[uint32]byte{}, turn: 60 * time.Millisecond, held: held}
	var ps []Param
	for i := range 64 {
		addr := uint32(0x200000 + i)
		l.mem[addr] = byte(i + 1)
		ps = append(ps, Param{ID: fmt.Sprintf("b%d", i), Addr: addr, Size: 1})
	}
	pl, err := NewPlan(ps)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(l)
	c.Timeout = 200 * time.Millisecond
	c.Retries = 1
	return l, c, pl, ps
}

func checkLate(t *testing.T, what string, got []float64, ps []Param) {
	t.Helper()
	if len(got) != len(ps) {
		t.Fatalf("%s: %d values for %d parameters", what, len(got), len(ps))
	}
	wrong := 0
	for i := range ps {
		if got[i] != float64(i+1) {
			if wrong++; wrong <= 3 {
				t.Errorf("%s: %s = %v, want %d (the byte at its own address)", what, ps[i].ID, got[i], i+1)
			}
		}
	}
	if wrong > 3 {
		t.Errorf("%s: %d values in all are those of other addresses", what, wrong)
	}
}

// An SSM2 answer names neither its request nor the addresses read. The
// link holds the answer to the first request back until the client has
// given up on it and written its next request. That is a request to
// identify: the second try of the read would have the size of the answer
// still on its way. The late answer arrives ahead of the identification
// and is passed over; the second try is written after it and its answer
// is taken. The reading is whole and right, and nothing is left over for
// the next one.
func TestALateAnswerIsNotTakenForTheNextRequest(t *testing.T) {
	l, c, pl, ps := lateFixture(t, map[int]int{1: 2})
	if pl.Requests() < 2 {
		t.Fatalf("the reading takes %d request(s); the test needs several", pl.Requests())
	}
	got, err := c.Poll(pl)
	if err != nil {
		t.Fatalf("a reading whose first answer came late: %v", err)
	}
	checkLate(t, "the reading", got, ps)
	if a := l.asked(); len(a) != pl.Requests()+2 || a[1] != 0 || a[0] != a[2] {
		t.Errorf("requests sent (addresses, 0 to identify): %v; want each request of the reading once, and the first one twice with a request to identify between", a)
	}
	// Nothing is left over for the reading after it.
	got, err = c.Poll(pl)
	if err != nil {
		t.Fatalf("the reading after it: %v", err)
	}
	checkLate(t, "the reading after it", got, ps)
}

// The link stalls: the first request and the request to identify written
// after it stay unanswered until the second reading asks, and their
// answers then arrive at once, ahead of the answer to that request. That
// request is a request to identify as well, as the read would have the
// size of the answer still on its way. The late answers are passed over,
// and the second reading is whole and right.
func TestAnswersThatSlipInArePassedOver(t *testing.T) {
	l, c, pl, ps := lateFixture(t, map[int]int{1: 3, 2: 3})
	if _, err := c.Poll(pl); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("a reading on a stalled link: %v, want no answer", err)
	}
	got, err := c.Poll(pl)
	if err != nil {
		t.Fatalf("the reading the old answers slipped into: %v (requests so far: %v)", err, l.asked())
	}
	checkLate(t, "the reading the old answers slipped into", got, ps)
	if a := l.asked(); len(a) < 4 || a[1] != 0 || a[2] != 0 || a[3] != a[0] {
		t.Errorf("the first four requests (addresses, 0 to identify): %v; want the read, two requests to identify, and the read again", a[:min(4, len(a))])
	}
	got, err = c.Poll(pl)
	if err != nil {
		t.Fatalf("the reading after it: %v (requests so far: %v)", err, l.asked())
	}
	checkLate(t, "the reading after it", got, ps)
	if a := l.asked(); len(a) != 3+2*pl.Requests() {
		t.Errorf("%d requests were written, want %d: three before the second reading, and two whole readings", len(a), 3+2*pl.Requests())
	}
}

// The requests of one reading all differ in length, whatever is read, and
// a two-byte value still comes from one answer.
func TestTheRequestsOfAReadingDifferInLength(t *testing.T) {
	for n := 1; n <= 300; n++ {
		for _, words := range []bool{false, true} {
			var ps []Param
			for i := range n {
				p := Param{ID: fmt.Sprintf("p%d", i), Addr: uint32(0x100 + i), Size: 1}
				// Words at every third address, and one run of words that
				// overlap, longer than a request.
				if words && (i%3 == 0 || (i >= 40 && i < 90)) && i < n-1 {
					p.Size = 2
				}
				ps = append(ps, p)
			}
			pl, err := NewPlan(ps)
			if err != nil {
				t.Fatalf("%d values, words %v: %v", n, words, err)
			}
			seen := map[int]bool{}
			start := 0
			for _, end := range pl.ends {
				size := end - start
				if size < 1 || size > planMax || seen[size] {
					t.Fatalf("%d values, words %v: request sizes %v: a size out of range or used twice", n, words, sizes(pl))
				}
				seen[size] = true
				start = end
			}
			for i, p := range ps {
				if p.Size != 2 {
					continue
				}
				o := pl.offs[i]
				at := sort.SearchInts(pl.ends, o+1) // the request holding offset o
				if o+1 >= pl.ends[at] || pl.addrs[o] != p.Addr || pl.addrs[o+1] != p.Addr+1 {
					t.Fatalf("%d values: the word %s at %#x is not read whole by one request (sizes %v)", n, p.ID, p.Addr, sizes(pl))
				}
			}
		}
	}
	var huge []Param
	for i := range 2000 {
		huge = append(huge, Param{ID: fmt.Sprintf("p%d", i), Addr: uint32(0x100 + i), Size: 1})
	}
	if _, err := NewPlan(huge); err == nil {
		t.Error("a reading of 2000 addresses was planned; there are not that many request lengths")
	}
}

func sizes(pl *Plan) []int {
	var out []int
	start := 0
	for _, end := range pl.ends {
		out = append(out, end-start)
		start = end
	}
	return out
}
