package ssm

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

type drainReceivePort struct {
	*SimECU
	timeout        time.Duration
	at             time.Duration
	bytesWithError int
	cause          error
	writes         int
}

func (p *drainReceivePort) SetReadTimeout(d time.Duration) error {
	p.timeout = d
	return p.SimECU.SetReadTimeout(d)
}

func (p *drainReceivePort) Write(b []byte) (int, error) {
	p.writes++
	return p.SimECU.Write(b)
}

func (p *drainReceivePort) Read(b []byte) (int, error) {
	if p.at == 0 || p.at != p.timeout {
		return p.SimECU.Read(b)
	}
	p.at = 0
	if p.bytesWithError == 0 {
		return 0, p.cause
	}
	n, _ := p.SimECU.Read(b[:p.bytesWithError])
	return n, p.cause
}

func TestDriverReadFailureDuringDrainKeepsEarlierReplyAndSendsNothing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		bytes int
	}{
		{"no bytes", 0}, {"fragment", 3}, {"complete reply", 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &drainReceivePort{SimECU: NewSimECU(), cause: errors.New("driver receive failure")}
			c := NewClient(p)
			defer c.Close()
			if _, err := c.Init(); err != nil {
				t.Fatal(err)
			}
			addrs := []uint32{0x0e, 0x0f}
			p.Mem[0x0e], p.Mem[0x0f] = 0x1f, 0x40
			// A request was sent but its real previous reply is still unread.
			req, err := addressRequest(addrs, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.write(req, asked{kind: askedOnce, size: len(addrs)}); err != nil {
				t.Fatal(err)
			}
			before := p.writes
			p.at, p.bytesWithError = 15*time.Millisecond, tc.bytes
			got, err := c.ReadBytes(addrs)
			var pe *PortError
			if !errors.As(err, &pe) || pe.Op != "read" || !errors.Is(err, p.cause) || len(got) != 0 || p.writes != before {
				t.Fatalf("new request after a failed drain: data %x, error %v, new writes %d", got, err, p.writes-before)
			}
			if tc.bytes == 8 {
				if c.open() || len(c.rx) != 0 {
					t.Fatal("the complete earlier reply was not attributed")
				}
			} else if !c.open() || len(c.rx) != tc.bytes {
				t.Fatalf("earlier request/fragment lost: open %t, buffered %d", c.open(), len(c.rx))
			}
			p.Mem[0x0e], p.Mem[0x0f] = 0x2e, 0xe0
			got, err = c.ReadBytes(addrs)
			if err != nil || !bytes.Equal(got, []byte{0x2e, 0xe0}) || p.writes != before+1 {
				t.Fatalf("fresh read after recovery: data %x, error %v, writes %d", got, err, p.writes-before)
			}
		})
	}
}

func TestPayloadReturnedWithDriverReplyErrorIsNotANewReading(t *testing.T) {
	p := &drainReceivePort{SimECU: NewSimECU(), cause: errors.New("driver reply failure")}
	c := NewClient(p)
	c.Retries = 0 // observe the failed exchange before making another request
	defer c.Close()
	if _, err := c.Init(); err != nil {
		t.Fatal(err)
	}
	p.Mem[0x0e] = 0x23
	p.at, p.bytesWithError = 60*time.Millisecond, 7
	got, err := c.ReadBytes([]uint32{0x0e})
	if !errors.Is(err, p.cause) || len(got) != 0 || len(c.rx) != 7 {
		t.Fatalf("reply returned with error: data %x error %v buffered %d", got, err, len(c.rx))
	}
	p.Mem[0x0e] = 0x45
	got, err = c.ReadBytes([]uint32{0x0e})
	if err != nil || !bytes.Equal(got, []byte{0x45}) {
		t.Fatalf("old payload attributed to new reading: %x %v", got, err)
	}
}

func TestDrainThatIdentifiesAnotherECUStopsBeforeTheNextRequest(t *testing.T) {
	for _, tc := range []struct {
		name       string
		firstBytes int
	}{
		{"complete", 0}, {"complete with driver error", 46}, {"fragment with driver error", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &drainReceivePort{SimECU: NewSimECU(), cause: errors.New("driver receive failure")}
			c := NewClient(p)
			defer c.Close()
			if _, err := c.Init(); err != nil {
				t.Fatal(err)
			}
			p.SSMID[0]++
			if err := c.write(frame(cmdInit), asked{kind: askedIdent}); err != nil {
				t.Fatal(err)
			}
			before := p.writes
			if tc.firstBytes > 0 {
				p.at, p.bytesWithError = 15*time.Millisecond, tc.firstBytes
				got, err := c.ReadBytes([]uint32{0x0e})
				if len(got) != 0 || !errors.Is(err, p.cause) || p.writes != before {
					t.Fatalf("bad first receive: %x, %v, writes %d", got, err, p.writes-before)
				}
				if tc.firstBytes == 46 && !errors.Is(err, ErrOtherECU) {
					t.Fatalf("completed identity not reported alongside driver error: %v", err)
				}
			}
			got, err := c.ReadBytes([]uint32{0x0e})
			if len(got) != 0 || !errors.Is(err, ErrOtherECU) || p.writes != before {
				t.Fatalf("read on another ECU: data %x, error %v, new writes %d", got, err, p.writes-before)
			}
		})
	}
}

func TestDriverReadFailureBeforeIdentificationSendsNoRequest(t *testing.T) {
	p := &drainReceivePort{SimECU: NewSimECU(), at: 15 * time.Millisecond, cause: errors.New("driver receive failure")}
	c := NewClient(p)
	defer c.Close()
	info, err := c.Init()
	var pe *PortError
	if info != nil || !errors.Is(err, p.cause) || !errors.As(err, &pe) || pe.Op != "read" || p.writes != 0 {
		t.Fatalf("failed receive before identification: info %v, err %v, writes %d", info, err, p.writes)
	}
	if _, err := c.Init(); err != nil || p.writes != 1 {
		t.Fatalf("subsequent identification: err %v, writes %d", err, p.writes)
	}
}
