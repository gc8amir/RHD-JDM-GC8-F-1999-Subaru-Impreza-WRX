package server

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A request for other values on the port of a link of which nothing was
// known when it came up, sending no device, is not refused while Windows
// still says nothing of that port or lists it as none of its Bluetooth
// serial ports (a USB cable, say): the link is ended, the drive that was
// running is saved, and the port is opened again with the other values.
func TestARequestForOtherValuesOnALinkOfUnknownDeviceReopensAPortWindowsListsNoBluetoothOn(t *testing.T) {
	for _, wired := range []bool{false, true} {
		name := "Windows says nothing of the port"
		if wired {
			name = "Windows lists the port as none of its Bluetooth serial ports"
		}
		t.Run(name, func(t *testing.T) {
			A := newAdapter(deviceA, 1000)
			b := newBench()
			b.known, b.at["COM7"] = false, A
			a := newBenchApp(t, b, 20*time.Second)
			recordOnA(t, a)
			if wired {
				b.set(func(b *bench) {
					delete(b.at, "COM7")
					b.wired["COM7"], b.known = A, true
				})
			}
			opens := b.opened()
			st := connectFor(t, a, map[string]any{"port": "COM7", "profile": allSupportedProfile})
			if b.opened() != opens+1 || len(st.Params) < 2 {
				t.Errorf("%d port(s) opened, %d value(s) read (%s)", b.opened()-opens, len(st.Params), st.ids())
			}
			var after holdStatus
			a.must("GET", "/api/live/status", nil, &after)
			if after.LastRecording == nil || after.LastRecording.Saved == "" {
				t.Errorf("the drive that was running was not saved: %+v", after.LastRecording)
			}
		})
	}
}

// Where Windows lists the port of such a link as the incoming port of its
// Bluetooth serial service, which device the link was on cannot be told
// either: a request for other values without a device is refused and the
// link goes on; a lost link is not brought back there, whether Windows
// lists the port so before an attempt (no port is opened) or only once the
// ECU has answered (nothing more is read).
func TestALinkOfUnknownDeviceOnAPortNowListedAsIncomingIsNotOpenedOrTakenBack(t *testing.T) {
	const incoming = "the incoming port of Windows' Bluetooth serial service"
	start := func(t *testing.T) (*app, *bench, *adapter) {
		A := newAdapter(deviceA, 1000)
		b := newBench()
		b.known, b.at["COM7"] = false, A
		a := newBenchApp(t, b, 20*time.Second)
		recordOnA(t, a)
		return a, b, A
	}
	t.Run("request for other values", func(t *testing.T) {
		a, b, _ := start(t)
		b.set(func(b *bench) { b.known, b.incoming["COM7"] = true, true })
		opens := b.opened()
		code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": "COM7", "profile": allSupportedProfile})
		if code != 422 || !strings.Contains(msg, incoming) {
			t.Fatalf("HTTP %d, %q", code, msg)
		}
		var st holdStatus
		a.must("GET", "/api/live/status", nil, &st)
		if st.State != "on" || !st.Recording || len(st.Params) != 1 || b.opened() != opens {
			t.Errorf("after the refusal: %+v, %d port(s) opened", st, b.opened()-opens)
		}
	})
	t.Run("request for other values, listed when the port is to be opened", func(t *testing.T) {
		A := newAdapter(deviceA, 1000)
		b := newBench()
		b.at["COM7"] = A
		var listed atomic.Bool
		var reads atomic.Int32
		a := newAppWith(t, func(cfg *Config) {
			cfg.OpenPort, cfg.ListPorts = b.open, b.names
			// Windows says nothing of the ports until the request has been
			// let through; from the read made when the port is to be opened
			// again on, it lists COM7 as its incoming port.
			cfg.btInventory = func() btInventory {
				if listed.Load() && reads.Add(1) >= 2 {
					b.set(func(b *bench) { b.incoming["COM7"] = true })
					return b.inventory()
				}
				return btInventory{}
			}
		})
		recordOnA(t, a)
		inits, _ := A.requests()
		listed.Store(true)
		a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "profile": allSupportedProfile}, nil)
		st := waitHold(t, a, 5*time.Second, "the request to end", func(s holdStatus) bool {
			return s.State == "off" && s.Error != "" || s.State == "on" && s.Polls > 0
		})
		if now, _ := A.requests(); st.State != "off" || !strings.Contains(st.Error, incoming) || now != inits {
			t.Errorf("state %q, error %q, %d identification(s) after the request", st.State, st.Error, now-inits)
		}
	})
	t.Run("lost link, listed before the attempt", func(t *testing.T) {
		a, b, A := start(t)
		b.set(func(b *bench) { b.known, b.incoming["COM7"] = true, true })
		opens := b.opened()
		A.last().gone.Store(true)
		st := waitHold(t, a, 8*time.Second, "the lost link to end and its drive to be saved", func(s holdStatus) bool {
			return s.State == "off" && s.LastRecording != nil && s.LastRecording.Saved != "" || s.Restored > 0
		})
		if st.State != "off" || !strings.Contains(st.Error, incoming) || b.opened() != opens {
			t.Errorf("state %q, error %q, %d port(s) opened", st.State, st.Error, b.opened()-opens)
		}
		if st.LastRecording == nil || st.LastRecording.Saved == "" {
			t.Errorf("the drive was not saved: %+v", st.LastRecording)
		}
	})
	t.Run("lost link, listed once the ECU answered", func(t *testing.T) {
		a, b, A := start(t)
		b.set(func(b *bench) {
			b.afterOpen = func(b *bench, _ string) { b.known, b.incoming["COM7"] = true, true }
		})
		A.last().gone.Store(true)
		st := waitHold(t, a, 8*time.Second, "the lost link to end and its drive to be saved", func(s holdStatus) bool {
			return s.State == "off" && s.LastRecording != nil && s.LastRecording.Saved != "" || s.Restored > 0
		})
		if st.State != "off" || st.Restored != 0 || !strings.Contains(st.Error, incoming) {
			t.Errorf("state %q, %d time(s) back, error %q", st.State, st.Restored, st.Error)
		}
		if st.LastRecording == nil || st.LastRecording.Saved == "" {
			t.Errorf("the drive was not saved: %+v", st.LastRecording)
		}
	})
}

// What a link that is no longer the one being opened finds out about its
// port is not kept for the link being opened now; nothing that is not
// known is kept, and nothing once the link is up.
func TestOnlyTheLinkBeingOpenedKeepsWhatWasFoundOfItsPort(t *testing.T) {
	var l live
	now, replaced := make(chan struct{}), make(chan struct{})
	A := portIdentity{known: true, side: btOutgoing, device: deviceA}
	B := portIdentity{known: true, side: btOutgoing, device: deviceB}
	l.stop, l.st, l.openingAs = now, liveStatus{State: "connecting", Port: "COM7"}, A
	l.noteOpeningIdentity(replaced, B)
	l.noteOpeningIdentity(now, portIdentity{})
	if l.openingAs != A {
		t.Fatalf("kept %v, want %v", l.openingAs, A)
	}
	l.noteOpeningIdentity(now, B)
	if l.openingAs != B {
		t.Fatalf("kept %v, want %v", l.openingAs, B)
	}
	l.st.State = "on"
	l.noteOpeningIdentity(now, A)
	if l.openingAs != B {
		t.Errorf("once the link is up: kept %v, want %v", l.openingAs, B)
	}
}
