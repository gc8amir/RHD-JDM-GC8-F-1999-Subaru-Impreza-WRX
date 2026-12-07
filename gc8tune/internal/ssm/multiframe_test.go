package ssm

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
)

// These fixture addresses are private to the simulated ECU.
const fixtureBase = 0x123400

func fixtureByte(addr uint32, request int) byte {
	return byte(19*(addr-fixtureBase) + 47*uint32(request))
}

func TestPollLargeOverlappingSelection(t *testing.T) {
	const addresses = 74
	var ps []Param
	for i := addresses - 1; i >= 0; i-- {
		ps = append(ps, Param{ID: fmt.Sprintf("byte%d", i), Addr: fixtureBase + uint32(i), Size: 1})
	}
	for i := 0; i < addresses-1; i++ {
		ps = append(ps, Param{ID: fmt.Sprintf("word%d", i), Addr: fixtureBase + uint32(i), Size: 2})
	}
	ps = append(ps, Param{ID: "switch", Addr: fixtureBase + 7, Size: 1, Bit: 4})
	pl, err := NewPlan(ps)
	if err != nil {
		t.Fatal(err)
	}
	e := NewSimECU()
	e.Echo = true
	request := 0
	e.Refresh = func(mem map[uint32]byte) {
		request++
		for i := range addresses {
			addr := fixtureBase + uint32(i)
			mem[addr] = fixtureByte(addr, request)
		}
	}
	c := client(e)
	var batches [][]uint32
	c.Trace = func(dir string, f []byte) {
		if dir != "tx" {
			return
		}
		if f[4] != cmdRead || f[5] != 0 || (len(f)-7)%3 != 0 {
			t.Fatalf("unexpected request % X", f)
		}
		var batch []uint32
		for i := 6; i < len(f)-1; i += 3 {
			batch = append(batch, uint32(f[i])<<16|uint32(f[i+1])<<8|uint32(f[i+2]))
		}
		if n := len(batch); n == 0 || n > 32 {
			t.Fatalf("requested %d addresses", n)
		}
		batches = append(batches, batch)
	}
	got, err := c.Poll(pl)
	if err != nil || len(got) != len(ps) {
		t.Fatalf("poll returned %d/%d values, err %v", len(got), len(ps), err)
	}
	if len(batches) != 3 || pl.Requests() != len(batches) || pl.Bytes() != addresses+2 {
		t.Fatalf("observed %d batches, plan %d requests / %d data bytes", len(batches), pl.Requests(), pl.Bytes())
	}
	for i, p := range ps {
		// A correct result must match the fixture in a single observed
		// request that actually read every byte of this parameter.
		matched := false
		for j, batch := range batches {
			if !slices.Contains(batch, p.Addr) || (p.Size == 2 && !slices.Contains(batch, p.Addr+1)) {
				continue
			}
			b := fixtureByte(p.Addr, j+1)
			want := int(b)
			if p.Size == 2 {
				want = int(b)<<8 | int(fixtureByte(p.Addr+1, j+1))
			} else if p.Bit > 0 {
				want = int(b>>(p.Bit-1)) & 1
			}
			if got[i] == float64(want) {
				matched = true
			}
		}
		if !matched {
			t.Errorf("%s = %v, did not match any reply containing all its bytes", p.ID, got[i])
		}
	}
}

// clippedECU returns a valid but one-value-short reply on a chosen request,
// or reports a short serial write. With echoes off, out holds a single reply.
type clippedECU struct {
	*SimECU
	clipAt     int
	shortWrite bool
}

func (e *clippedECU) Write(p []byte) (int, error) {
	if e.shortWrite && e.Requests+1 == e.clipAt {
		return len(p) - 1, nil
	}
	n, err := e.SimECU.Write(p)
	if err == nil && e.Requests == e.clipAt {
		e.out = e.out[:len(e.out)-1]
		e.out[3]--
		e.out[len(e.out)-1] = checksum(e.out[:len(e.out)-1])
	}
	return n, err
}

func TestPollDiscardsAllValuesOnPartialRequest(t *testing.T) {
	var ps []Param
	for i := range 74 {
		ps = append(ps, Param{Addr: fixtureBase + uint32(i), Size: 1})
	}
	pl, err := NewPlan(ps)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		batch      int
		shortWrite bool
	}{{2, false}, {3, false}, {2, true}} {
		t.Run(fmt.Sprintf("batch%d-shortwrite%t", tc.batch, tc.shortWrite), func(t *testing.T) {
			e := &clippedECU{SimECU: NewSimECU(), clipAt: tc.batch, shortWrite: tc.shortWrite}
			c := NewClient(e)
			c.Retries = 0
			values, err := c.Poll(pl)
			if err == nil || values != nil {
				t.Fatalf("incomplete poll returned %v, err %v", values, err)
			}
			wantRequests := tc.batch
			if tc.shortWrite {
				wantRequests--
				if !errors.Is(err, io.ErrShortWrite) {
					t.Fatalf("short write: %v", err)
				}
			}
			if e.Requests != wantRequests {
				t.Fatalf("ECU received %d requests, want %d", e.Requests, wantRequests)
			}
			e.clipAt = 0
			for i, p := range ps {
				e.Mem[p.Addr] = byte(10 + i)
			}
			values, err = c.Poll(pl)
			if err != nil || len(values) != len(ps) {
				t.Fatalf("next poll returned %d/%d values, err %v", len(values), len(ps), err)
			}
			for i, v := range values {
				if v != float64(10+i) {
					t.Errorf("next poll value %d = %v", i, v)
				}
			}
		})
	}
}

func TestRequestCountIncludesWordBoundaries(t *testing.T) {
	var ps []Param
	for i := range 64 {
		ps = append(ps, Param{Addr: uint32(i), Size: 1})
	}
	ps = append(ps, Param{Addr: 31, Size: 2})
	pl, err := NewPlan(ps)
	if err != nil {
		t.Fatal(err)
	}
	empty, _ := NewPlan(nil)
	c := NewClient(NewSimECU())
	if empty.Requests() != 0 || pl.Requests() != 3 || pl.Bytes() != 64 || c.MaxPoll(pl) != 3*c.MaxPoll(empty) {
		t.Fatalf("empty %d requests, plan %d bytes / %d requests, budgets %v and %v",
			empty.Requests(), pl.Bytes(), pl.Requests(), c.MaxPoll(empty), c.MaxPoll(pl))
	}
	if _, err := NewPlan([]Param{{Addr: 0xFFFFFF, Size: 2}}); err == nil {
		t.Fatal("accepted a word extending beyond the address space")
	}
}
