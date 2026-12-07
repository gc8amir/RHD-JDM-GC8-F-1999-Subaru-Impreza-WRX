package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// streamPort is the tuner's port as a serial driver sees it: an ordinary
// port that also takes a BREAK. The BREAK stops the ECU's repeated answers
// unless the adapter is deaf to it (the driver accepts it and the ECU never
// sees it), and fails like every read and write once the port is gone.
// Everything written to the port is kept, whole.
type streamPort struct {
	ssm.Port // the failingPort below, as an ordinary port
	ecu      *failingPort
	deaf     *atomic.Bool
	breaks   atomic.Int64
	mu       sync.Mutex
	written  [][]byte
}

func (p *streamPort) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, append([]byte(nil), b...))
	p.mu.Unlock()
	return p.Port.Write(b)
}

func (p *streamPort) Break(time.Duration) error {
	p.breaks.Add(1)
	if p.ecu.gone.Load() {
		return errors.New("made-up fault: the device is not connected")
	}
	if p.deaf.Load() {
		return nil
	}
	return p.ecu.InterruptStream()
}

func (p *streamPort) frames() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][]byte(nil), p.written...)
}

// streamPorts opens streamPorts on the Bluetooth ports of the hold tests.
type streamPorts struct {
	bluetoothPorts
	deaf atomic.Bool
	mu   sync.Mutex
	all  []*streamPort
}

func (s *streamPorts) open(name string) (ssm.Port, error) {
	p, err := s.bluetoothPorts.open(name)
	if err != nil {
		return nil, err
	}
	sp := &streamPort{Port: p, ecu: p.(*failingPort), deaf: &s.deaf}
	s.mu.Lock()
	s.all = append(s.all, sp)
	s.mu.Unlock()
	return sp, nil
}

func (s *streamPorts) opened() []*streamPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*streamPort(nil), s.all...)
}

func newStreamApp(t *testing.T, ports *streamPorts, holdFor time.Duration) *app {
	t.Helper()
	return newAppWith(t, func(cfg *Config) {
		cfg.ContinuousPort = testCarPort
		cfg.OpenPort = ports.open
		// Longer than ending a continuous read takes (the line is watched
		// for as long as an answer is given), so that Disconnect lets it
		// finish.
		cfg.LinkWait = 4 * time.Second
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
		cfg.HoldFor = holdFor
	})
}

// The Bluetooth link drops while the ECU is answering continuously. The
// read fails on the port, and so does the attempt to end the stream. With
// "Reconnect by itself" that is a lost link like any other: it is brought
// back, qualifies the continuous read anew, and goes on with the recording,
// which has a gap where there were no readings. Without the fix the link
// was retired and the recording ended, although the driver had asked for
// the link to be brought back.
func TestAStreamWhosePortDiesIsBroughtBackWithReconnect(t *testing.T) {
	ports := &streamPorts{}
	a := newStreamApp(t, ports, 30*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "continuous": true, "reconnect": true, "recordOnConnect": true}, nil)
	st := waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "continuous" && s.Polls >= 4 })
	if !st.Recording || !st.Reconnect {
		t.Fatalf("before the link was lost: %+v", st)
	}
	ports.loseLink()

	lost := waitAcquisition(t, a, func(s liveStatus) bool { return s.State == "reconnecting" || s.State == "off" })
	if lost.State != "reconnecting" || !lost.Recording || !strings.Contains(lost.Error, "during continuous reading") || !strings.Contains(lost.Error, "the device is not connected") {
		t.Fatalf("after the port died in the middle of a stream: state %q, recording %v, %q; want the link being brought back with the recording running", lost.State, lost.Recording, lost.Error)
	}
	time.Sleep(300 * time.Millisecond) // a stretch without readings
	ports.down.Store(false)

	back := waitAcquisition(t, a, func(s liveStatus) bool { return s.State == "on" && s.AcquisitionMode == "continuous" && s.Polls >= 2 })
	if back.Restored != 1 || !back.Recording {
		t.Fatalf("once the link is back: %+v", back)
	}
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	if stopped.Saved == "" {
		t.Fatal("the recording was not saved")
	}
	data, err := os.ReadFile(stopped.Saved)
	if err != nil {
		t.Fatal(err)
	}
	// The file marks the row after the outage, and only that one. (Read
	// back, the log has more gaps than that: the pauses in which a
	// continuous read is qualified are stretches without readings too, and
	// the reader finds those by their length.)
	marked, rows := 0, 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\r\n") {
		if line == "" || (line[0] < '0' || line[0] > '9') {
			continue
		}
		rows++
		if strings.HasSuffix(line, ",1") {
			marked++
		}
	}
	if !strings.Contains(string(data), logdata.GapColumn) || marked != 1 || rows < 6 {
		t.Errorf("the saved recording marks %d of %d rows as following a lost link (column %q present: %v), want the one row after the outage", marked, rows, logdata.GapColumn, strings.Contains(string(data), logdata.GapColumn))
	}
	lg, err := logdata.ParseCSV(filepath.Base(stopped.Saved), data, logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	gaps := 0
	for i := 1; i < lg.Len(); i++ {
		if lg.Gap[i] {
			gaps++
		}
	}
	if gaps < 1 || lg.Len() != rows {
		t.Errorf("read back, the recording has %d rows and %d gap(s); the file has %d rows and one marked gap", lg.Len(), gaps, rows)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// A stream that cannot be ended on a port that still delivers is another
// matter: the adapter takes the BREAK and the ECU keeps answering. Bringing
// that link back would start the same stream again every few seconds. The
// link ends, also with "Reconnect by itself", the status says what to do,
// and the port is not opened again.
func TestAStreamThatCannotBeStoppedEndsTheLinkAlsoWithReconnect(t *testing.T) {
	ports := &streamPorts{}
	ports.deaf.Store(true)
	a := newStreamApp(t, ports, 30*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "continuous": true, "reconnect": true, "recordOnConnect": true}, nil)
	st := waitAcquisition(t, a, func(s liveStatus) bool { return s.State == "off" || s.State == "reconnecting" })
	if st.State != "off" || !strings.Contains(st.Error, "retired") || !strings.Contains(st.Error, "ignition off and on") {
		t.Fatalf("after a stream that would not stop: state %q, %q", st.State, st.Error)
	}
	time.Sleep(600 * time.Millisecond) // longer than both retry delays
	var later liveStatus
	a.must("GET", "/api/live/status", nil, &later)
	if later.State != "off" || ports.opens.Load() != 1 {
		t.Errorf("the link was tried again after a stream that would not stop: state %q, the port was opened %d times", later.State, ports.opens.Load())
	}
	if n := ports.opened()[0].breaks.Load(); n != 1 {
		t.Errorf("the stream was interrupted %d times, want once", n)
	}
}

// Whatever the link does (identifying, polling, a continuous read that is
// qualified, ended for the trouble codes and never taken up again, a
// recording, Disconnect), every frame written to the port is one of two
// requests: identify, or read these addresses, answered once or
// continuously. The only other thing put on the line is the BREAK that
// ends a continuous read.
func TestOnlyIdentifyAndReadAreWrittenWithContinuousReads(t *testing.T) {
	ports := &streamPorts{}
	a := newStreamApp(t, ports, 30*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "continuous": true, "recordOnConnect": true}, nil)
	waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "continuous" && s.Polls >= 4 })
	a.must("GET", "/api/live/codes", nil, nil)
	waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "polling" && s.Polls >= 8 })
	a.must("POST", "/api/live/disconnect", nil, nil)

	p := ports.opened()[0]
	frames := p.frames()
	if len(frames) < 4 {
		t.Fatalf("only %d frames were written", len(frames))
	}
	kinds := map[string]int{}
	for i, f := range frames {
		n := len(f)
		var sum byte
		for _, b := range f[:max(0, n-1)] {
			sum += b
		}
		if n < 6 || f[0] != 0x80 || f[1] != 0x10 || f[2] != 0xF0 || int(f[3]) != n-5 || f[n-1] != sum {
			t.Fatalf("write %d is not one whole request to the engine ECU: % X", i, f)
		}
		switch {
		case f[4] == 0xBF && n == 6:
			kinds["identify"]++
		case f[4] == 0xA8 && n >= 10 && (n-7)%3 == 0 && f[5] == 0:
			kinds["read once"]++
		case f[4] == 0xA8 && n >= 10 && (n-7)%3 == 0 && f[5] == 1:
			kinds["read continuously"]++
		default:
			t.Fatalf("write %d is neither identify nor a read of addresses: % X", i, f)
		}
	}
	if kinds["identify"] < 1 || kinds["read once"] < 1 || kinds["read continuously"] != 2 {
		t.Errorf("requests written: %v; want identify, reads answered once, and two continuous reads (the qualification and the stream)", kinds)
	}
	if n := p.breaks.Load(); n != 2 {
		t.Errorf("the line was interrupted %d times, want twice: after the qualification and before the trouble codes", n)
	}
}

// slowCloseStreamPort is a streamPort whose Close the test holds back.
type slowCloseStreamPort struct {
	*streamPort
	*closeGate
}

func (p *slowCloseStreamPort) Close() error {
	p.hold()
	return p.streamPort.Close()
}

// The time shown when the link is lost is the limit also when the link was
// reading continuously. Here the port dies in the middle of a stream and
// the driver does not come back from closing it. When the time shown has
// passed, the link is given up and the recording is saved; when the driver
// lets go at last, nothing is brought back.
func TestAStreamWhosePortDiesIsGivenUpAtTheTimeShownWhileItsPortIsStillBeingClosed(t *testing.T) {
	ecu := &failingPort{SimECU: ssm.NewSimECU()}
	ecu.Echo = true
	first := &slowCloseStreamPort{streamPort: &streamPort{Port: ecu, ecu: ecu, deaf: new(atomic.Bool)}, closeGate: newCloseGate()}
	defer first.letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.ContinuousPort = testCarPort
		cfg.HoldFor = 400 * time.Millisecond
		cfg.LinkWait = 4 * time.Second
		cfg.StuckAfter = 15 * time.Second
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return first, nil
			}
			return ssm.NewSimECU(), nil
		}
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "continuous": true, "reconnect": true, "recordOnConnect": true}, nil)
	waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "continuous" && s.Polls >= 4 && s.Recording })
	ecu.gone.Store(true)
	first.awaitClosing(t)
	lost, limit := shownLimit(t, a)
	if !strings.Contains(lost.Error, "during continuous reading") {
		t.Fatalf("set-up: the link was not lost in the middle of a stream: %q", lost.Error)
	}
	time.Sleep(time.Until(limit.Add(350 * time.Millisecond)))
	var late holdStatus
	a.must("GET", "/api/live/status", nil, &late)
	if late.State != "off" || late.Recording || late.LastRecording == nil || late.LastRecording.Saved == "" {
		t.Errorf("%s after the time shown, with the port that failed still being closed: state %q, recording %v, last recording %+v; want the link given up and the recording saved",
			time.Since(limit).Round(time.Millisecond), late.State, late.Recording, late.LastRecording)
	}
	for _, part := range []string{"during continuous reading", "did not come back on " + testCarPort + " within", "had not been closed yet", "Connect again"} {
		if !strings.Contains(late.Error, part) {
			t.Errorf("the status does not say %q: %q", part, late.Error)
		}
	}

	first.letGo()
	if !within(2*time.Second, func() bool { return ecu.closed.Load() == 1 }) {
		t.Fatal("the port that failed never came back from being closed")
	}
	time.Sleep(300 * time.Millisecond) // longer than an attempt takes to begin and to bring the link back
	var after holdStatus
	a.must("GET", "/api/live/status", nil, &after)
	if after.State != "off" || after.Restored != 0 || after.Recording {
		t.Errorf("after the driver let go of the port: state %q, restored %d, recording %v; want the link to stay given up", after.State, after.Restored, after.Recording)
	}
	if n := opens.Load(); n != 1 {
		t.Errorf("the port was opened %d more time(s) after the link was given up", n-1)
	}
}

// A stream that was lost and stays away is given up at the time the status
// showed when it was lost, like a link that was polled.
func TestAStreamThatStaysAwayIsGivenUpAtTheTimeShown(t *testing.T) {
	ports := &streamPorts{}
	a := newStreamApp(t, ports, 900*time.Millisecond)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "continuous": true, "reconnect": true, "recordOnConnect": true}, nil)
	waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "continuous" && s.Polls >= 4 && s.Recording })
	ports.loseLink()
	lost, limit := shownLimit(t, a)
	tried := waitHold(t, a, 5*time.Second, "an attempt to open the port again", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 1
	})
	if tried.Retry.Until != lost.Retry.Until || tried.Retry.Since != lost.Retry.Since {
		t.Errorf("when the stream was lost the status showed it lost at %d and trying to stop at %d; with attempts under way it shows %d and %d",
			lost.Retry.Since, lost.Retry.Until, tried.Retry.Since, tried.Retry.Until)
	}
	if time.Now().Before(limit) {
		var before holdStatus
		a.must("GET", "/api/live/status", nil, &before)
		if time.Now().Before(limit) && before.State != "reconnecting" {
			t.Errorf("before the time shown the link was no longer being brought back: state %q, %q", before.State, before.Error)
		}
	}
	time.Sleep(time.Until(limit.Add(350 * time.Millisecond)))
	var late holdStatus
	a.must("GET", "/api/live/status", nil, &late)
	if late.State != "off" || late.Recording || late.LastRecording == nil || late.LastRecording.Saved == "" || !strings.Contains(late.Error, "did not come back on "+testCarPort) {
		t.Errorf("%s after the time shown: state %q, recording %v, last recording %+v, %q; want the link given up and the recording saved",
			time.Since(limit).Round(time.Millisecond), late.State, late.Recording, late.LastRecording, late.Error)
	}
	opens := ports.opens.Load()
	time.Sleep(300 * time.Millisecond) // longer than both retry delays
	if n := ports.opens.Load(); n != opens {
		t.Errorf("the port was opened %d more time(s) after the link was given up", n-opens)
	}
}
