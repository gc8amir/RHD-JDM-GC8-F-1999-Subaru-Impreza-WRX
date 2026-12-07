package ssm

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// errRefused is what the driver of refusingLink reports for a read timeout
// it does not take, as SetCommTimeouts can on Windows.
var errRefused = errors.New("made-up driver fault: the read timeout was not accepted")

// refusingLink is the simulated ECU behind a serial driver that can refuse
// a read timeout. A refused setting leaves the one before it in place. The
// link counts what is written and read after the first refusal.
type refusingLink struct {
	*SimECU
	mu            sync.Mutex
	refuse        map[time.Duration]bool
	refused       bool // a setting has been refused since set was called
	writes, reads int  // since the first refusal, or since set
}

func (l *refusingLink) SetReadTimeout(d time.Duration) error {
	l.mu.Lock()
	refused := l.refuse[d]
	if refused && !l.refused {
		l.refused, l.writes, l.reads = true, 0, 0
	}
	l.mu.Unlock()
	if refused {
		return errRefused
	}
	return l.SimECU.SetReadTimeout(d)
}

func (l *refusingLink) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.writes++
	l.mu.Unlock()
	return l.SimECU.Write(p)
}

func (l *refusingLink) Read(p []byte) (int, error) {
	l.mu.Lock()
	l.reads++
	l.mu.Unlock()
	return l.SimECU.Read(p)
}

// set names the timeouts the driver refuses from now on, and starts the
// counts again.
func (l *refusingLink) set(refuse ...time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refuse = map[time.Duration]bool{}
	for _, d := range refuse {
		l.refuse[d] = true
	}
	l.refused, l.writes, l.reads = false, 0, 0
}

// after returns whether a setting was refused since set, and how many writes
// and reads went to the port after the first refusal (after set, where none
// was refused).
func (l *refusingLink) after() (refused bool, writes, reads int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refused, l.writes, l.reads
}

// A serial driver can refuse the read timeout that the client sets before it
// reads (on Windows, SetCommTimeouts can). The client must not go on as if
// the timeout had been set: a read would then wait as long as the setting
// before allows. A refused timeout is an error of the port, nothing is read
// or written after it, and the reading ends there, without a retry that
// would put another request on the line. Before, the error was dropped, and
// the reading went on with the old timeout (Codex, companion issue 14).
func TestARefusedReadTimeoutIsAPortErrorAndNothingGoesOutAfterIt(t *testing.T) {
	ecu := NewSimECU()
	ecu.Mem[0x0E], ecu.Mem[0x0F] = 0x1F, 0x40 // 2,000 rpm
	link := &refusingLink{SimECU: ecu}
	refused := func(t *testing.T, step string, err error) {
		t.Helper()
		var pe *PortError
		if !errors.As(err, &pe) || pe.Op != "read timeout" || !errors.Is(err, errRefused) {
			t.Fatalf("%s: the client returned %v; want the driver's error as a port error of the read timeout", step, err)
		}
	}

	// The first identification of a connection, with the timeout before its
	// request refused: no request goes out.
	link.set(15 * time.Millisecond)
	_, err := NewClient(link).Init()
	refused(t, "identify", err)
	if _, w, r := link.after(); w != 0 || r != 0 {
		t.Errorf("identify: %d write(s) and %d read(s) after the refusal; want none", w, r)
	}

	link.set()
	c := NewClient(link)
	if _, err := c.Init(); err != nil {
		t.Fatal(err)
	}
	addrs := []uint32{0x0E, 0x0F}

	// A reading, with the timeout before its request refused.
	link.set(15 * time.Millisecond)
	_, err = c.ReadBytes(addrs)
	refused(t, "before the request", err)
	if _, w, r := link.after(); w != 0 || r != 0 {
		t.Errorf("before the request: %d write(s) and %d read(s) after the refusal; want none", w, r)
	}

	// A reading, with the timeout for its answer refused: the request is
	// out, nothing is read, and no other request follows it.
	link.set(60 * time.Millisecond)
	_, err = c.ReadBytes(addrs)
	refused(t, "for the answer", err)
	if _, w, r := link.after(); w != 0 || r != 0 {
		t.Errorf("for the answer: %d write(s) and %d read(s) after the refusal; want none", w, r)
	}

	// The driver takes the timeouts again. The answer to the request whose
	// answer was not read arrives late and is not taken for the next one.
	link.set()
	ecu.Mem[0x0E], ecu.Mem[0x0F] = 0x2E, 0xE0 // 3,000 rpm
	got, err := c.ReadBytes(addrs)
	if err != nil || len(got) != 2 || got[0] != 0x2E || got[1] != 0xE0 {
		t.Errorf("the reading after the driver took the timeouts again: % X, %v; want 2E E0 (3,000 rpm)", got, err)
	}
}
