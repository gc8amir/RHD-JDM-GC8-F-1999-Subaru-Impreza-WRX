package server

import (
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"time"
)

// Holding the link.
//
// The tuner talks to the computer over Bluetooth, and a Bluetooth link can
// drop: the computer is carried out of reach, goes to sleep, or the tuner
// loses power for a moment. The vendor's guide says that its logger then
// tries to reconnect by itself, and that after the tuner has lost power
// Windows waits about 20 s before it lets a connection to it be made again.
//
// With Reconnect asked for at Connect, a link whose serial port fails, or
// whose request does not come back, is not ended. Its port is closed, and
// the link is started again on the same port after a wait, again and again
// until it comes back or the hold runs out. When the hold runs out the link
// is given up at that moment, whatever an attempt is doing then (opening a
// port can take the operating system long), and no attempt begins after
// it. It takes only an ECU that
// reports the same firmware id, and reads the same values in the same
// order, so that a recording that was running goes on with the same
// columns. The time without readings is a gap in the recording, and the
// log made from it says when and for how long the link was lost.
//
// An ECU that stops answering on a port that works (the ignition switched
// off) is a different matter and is waited for as before, on the same port.

// defaultRetryDelays are the waits before each attempt to bring a lost link
// back; the last one is repeated. The first is short, for a link that only
// hiccupped. 20 s is the wait Windows imposes after the tuner lost power.
var defaultRetryDelays = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second}

// defaultHoldFor is how long a lost link is tried before it is given up.
const defaultHoldFor = 5 * time.Minute

// linkInfo is what the link that is up was asked for and found.
type linkInfo struct {
	req    connectRequest
	romID  string   // the firmware id the ECU reported
	params []string // ids of the values read, in the order of the plan
}

// holding is a lost link being brought back.
type holding struct {
	romID  string   // only an ECU reporting this firmware id is taken
	params []string // the values to read, in this order
	why    string   // what happened to the link
	lost   time.Time
	until  time.Time // when trying stops
	// What follows is written by the loop that brings the link back and
	// read by whoever gives the link up, both with live.mu held.
	tries   int    // attempts that have failed
	last    string // what the last of them ran into
	dialing bool   // an attempt is out: its port is being opened, or the ECU asked to identify itself
}

// retryStatus says how bringing a lost link back is going. Times are in
// milliseconds since 1970 (the page and the program run on one machine).
type retryStatus struct {
	Tries  int    `json:"tries"`
	NextAt int64  `json:"nextAt,omitempty"` // when the next attempt starts; 0 while one is under way
	NoMore bool   `json:"noMore,omitempty"` // trying stops before another attempt would begin
	Since  int64  `json:"since"`            // when the link was lost
	Until  int64  `json:"until"`            // when trying stops
	Last   string `json:"last,omitempty"`   // what the last attempt ran into
}

// outage is a stretch of a recording without readings because the link was
// lost, in seconds from the start of the recording.
type outage struct {
	From, To float64 // seconds from the start of the recording
	Row      int     // the first reading after it
}

func unixMS(t time.Time) int64 { return t.UnixNano() / int64(time.Millisecond) }

func (sv *Server) retryDelay(tries int) time.Duration {
	d := sv.cfg.RetryDelays
	if len(d) == 0 {
		d = defaultRetryDelays
	}
	if tries >= len(d) {
		return d[len(d)-1]
	}
	return d[tries]
}

func (sv *Server) holdFor() time.Duration {
	if sv.cfg.HoldFor > 0 {
		return sv.cfg.HoldFor
	}
	return defaultHoldFor
}

// status is the status of a link being brought back.
func (h *holding) status(req connectRequest, restored int) liveStatus {
	return liveStatus{
		State: "reconnecting", Port: req.Port, Sim: req.Port == SimPort, Reconnect: true, Restored: restored, ROMID: h.romID,
		Error: "The link to the tuner was lost: " + h.why + ". Reconnecting by itself. A recording that was running goes on once the link is back, with a gap where there are no readings. Disconnect to stop trying.",
		Retry: &retryStatus{Tries: h.tries, Since: unixMS(h.lost), Until: unixMS(h.until), Last: h.last},
	}
}

// givingUp says why a lost link is given up. opened matters only while an
// attempt is still out: whether that attempt has its port open.
func (h *holding) givingUp(port string, opened bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The link to the tuner was lost (%s) and did not come back on %s within %s", h.why, port, h.until.Sub(h.lost).Round(time.Second))
	if h.tries > 0 {
		fmt.Fprintf(&b, ": %d attempt(s); the last one: %s", h.tries, strings.TrimSpace(h.last))
	} else {
		b.WriteString(".")
	}
	switch {
	case h.dialing && opened:
		b.WriteString(" When the time ran out, another attempt had opened the port and was waiting for the ECU to identify itself. It is not waited for: the port is closed.")
	case h.dialing:
		b.WriteString(" When the time ran out, another attempt was still opening the port, and the operating system had not come back from that. It is not waited for: if the port opens after all, it is closed again and nothing is sent to it.")
	}
	b.WriteString(" The link has ended. Connect again once the tuner is back.")
	return b.String()
}

// expireHold gives a lost link up once its hold has run out, whatever the
// attempt to bring it back is doing at that moment: waiting for its turn,
// opening the port, or waiting for the ECU to identify itself. A recording
// that was running is saved now, not when that attempt comes back. The
// attempt finds itself replaced when it does: a port it has opened is
// closed, and nothing is sent to it. stop names the link; if it has been
// ended, replaced or brought back since, nothing is done.
func (sv *Server) expireHold(stop chan struct{}, req connectRequest, h *holding) {
	l := sv.live
	l.mu.Lock()
	if l.stop != stop || l.st.State != "reconnecting" {
		l.mu.Unlock()
		return
	}
	closePort := l.closePort
	l.stop, l.ended, l.closePort = nil, nil, nil
	l.st = liveStatus{State: "off", Port: req.Port, Profile: req.Profile, Error: h.givingUp(req.Port, closePort != nil)}
	l.client, l.cur = nil, nil
	recording := l.rec != nil
	close(stop)
	l.mu.Unlock()
	// The port of an attempt that is asking the ECU is closed on the side,
	// so that neither the status nor the recording waits for it.
	if closePort != nil {
		go closePort()
	}
	l.publish("status", l.status())
	if !recording {
		return
	}
	func() {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("internal error while saving the recording: %v\n%s", v, debug.Stack())
			}
		}()
		sv.stopRecording()
	}()
	l.publish("status", l.status())
}

// markLost tells the windows at once that the link is lost and being
// brought back, before the port has been closed, and marks the moment in a
// recording that is running.
func (sv *Server) markLost(stop chan struct{}, why string) {
	l := sv.live
	l.mu.Lock()
	if l.stop != stop || l.cur == nil {
		l.mu.Unlock()
		return
	}
	now := time.Now()
	if l.rec != nil && l.rec.lostAt.IsZero() {
		l.rec.lostAt = now
	}
	h := holding{romID: l.cur.romID, why: why, lost: now, until: now.Add(sv.holdFor())}
	l.st = h.status(l.cur.req, l.restored)
	l.mu.Unlock()
	l.publish("status", l.status())
}

// holdLink brings back the link stop names, unless it has been ended or
// replaced since.
func (sv *Server) holdLink(stop chan struct{}, why string) {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	sv.holdLinkLocked(stop, why)
}

// holdLinkLocked is holdLink for a caller that holds linkMu. The loop of
// the lost link is ended as Disconnect ends it, but the recording is kept
// running, and a new link is started that brings it back.
func (sv *Server) holdLinkLocked(stop chan struct{}, why string) {
	l := sv.live
	l.mu.Lock()
	if l.stop != stop || l.cur == nil {
		l.mu.Unlock()
		return
	}
	cur := *l.cur
	oldStop, ended, closePort := l.stop, l.ended, l.closePort
	l.stop, l.ended, l.closePort = nil, nil, nil
	l.client, l.wire, l.acquisition = nil, nil, nil
	now := time.Now()
	if l.rec != nil && l.rec.lostAt.IsZero() {
		l.rec.lostAt = now
	}
	l.mu.Unlock()
	close(oldStop)
	// A loop stuck inside a request is not waited for beyond this; its port
	// is closed on the side, so that it can be opened again.
	select {
	case <-ended:
	case <-time.After(sv.cfg.LinkWait):
		if closePort != nil {
			go closePort()
		}
	}
	hold := &holding{romID: cur.romID, params: cur.params, why: why, lost: now, until: now.Add(sv.holdFor())}
	sv.startLinkLocked(cur.req, hold)
}

// waitToRetry waits before the next attempt to bring a lost link back, and
// says so in the status. It reports false when the link was ended or
// replaced meanwhile, and when the hold runs out before the attempt would
// begin: no attempt begins then, and the link is given up.
func (sv *Server) waitToRetry(stop chan struct{}, req connectRequest, h *holding) bool {
	l := sv.live
	now := time.Now()
	delay := sv.retryDelay(h.tries)
	left := h.until.Sub(now)
	noMore := delay >= left
	if noMore {
		delay = max(left, 0)
	}
	l.mu.Lock()
	if l.stop != stop {
		l.mu.Unlock()
		return false
	}
	l.st = h.status(req, l.restored)
	if noMore {
		l.st.Retry.NoMore = true
	} else {
		l.st.Retry.NextAt = unixMS(now.Add(delay))
	}
	l.mu.Unlock()
	l.publish("status", l.status())
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-stop:
		return false
	case <-t.C:
	}
	if noMore {
		sv.expireHold(stop, req, h)
		return false
	}
	l.mu.Lock()
	if l.stop != stop {
		l.mu.Unlock()
		return false
	}
	// The status handed out before holds the same Retry; it is replaced,
	// not changed, so that a copy being written out is left alone.
	if l.st.Retry != nil {
		r := *l.st.Retry
		r.NextAt = 0
		l.st.Retry = &r
	}
	l.mu.Unlock()
	l.publish("status", l.status())
	return true
}

// resumeAt is called with every reading before it is added. With the first
// one after the link was lost it notes the stretch without readings and
// reports true: that reading is where the saved log has a gap (see addScan
// and recordingLog).
func (r *recording) resumeAt(now time.Time) bool {
	if r.lostAt.IsZero() {
		return false
	}
	r.outages = append(r.outages, outage{From: r.lostAt.Sub(r.start).Seconds(), To: now.Sub(r.start).Seconds(), Row: r.samples()})
	r.lostAt = time.Time{}
	return true
}

// outageNote says when the link was lost during a recording, or "" when it
// never was.
func outageNote(r *recording) string {
	var parts []string
	for _, o := range r.outages {
		parts = append(parts, fmt.Sprintf("from %.1f s for %.1f s", o.From, o.To-o.From))
	}
	note := ""
	if len(parts) > 0 {
		note = fmt.Sprintf("The link to the tuner was lost %d time(s) during this recording and came back by itself: %s. There are no readings for those stretches.", len(parts), strings.Join(parts, "; "))
	}
	if !r.lostAt.IsZero() {
		if note != "" {
			note += " "
		}
		note += fmt.Sprintf("The recording ended while the link was lost (from %.1f s on): its last readings are from before that.", r.lostAt.Sub(r.start).Seconds())
	}
	return note
}
