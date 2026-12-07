package server

import (
	"fmt"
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
// until it comes back or the hold runs out. It takes only an ECU that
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
	tries  int       // attempts made
	last   string    // what the last attempt ran into
}

// retryStatus says how bringing a lost link back is going. Times are in
// milliseconds since 1970 (the page and the program run on one machine).
type retryStatus struct {
	Tries  int    `json:"tries"`
	NextAt int64  `json:"nextAt,omitempty"` // when the next attempt starts; 0 while one is under way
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

// givingUp says why a lost link is given up.
func (h *holding) givingUp(port string) string {
	return fmt.Sprintf("The link to the tuner was lost (%s) and did not come back on %s within %s: %d attempt(s); the last one: %s The link has ended. Connect again once the tuner is back.",
		h.why, port, h.until.Sub(h.lost).Round(time.Second), h.tries, strings.TrimSpace(h.last))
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
	l.client, l.wire = nil, nil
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
// replaced meanwhile.
func (sv *Server) waitToRetry(stop chan struct{}, req connectRequest, h *holding) bool {
	l := sv.live
	now := time.Now()
	delay := sv.retryDelay(h.tries)
	if left := h.until.Sub(now); delay > left {
		delay = left
	}
	if delay < 0 {
		delay = 0
	}
	l.mu.Lock()
	if l.stop != stop {
		l.mu.Unlock()
		return false
	}
	l.st = h.status(req, l.restored)
	l.st.Retry.NextAt = unixMS(now.Add(delay))
	l.mu.Unlock()
	l.publish("status", l.status())
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-stop:
		return false
	case <-t.C:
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

// resumeAt is called with the first reading after the link was lost,
// before it is added: the stretch without readings is noted, and the
// reading is where the saved log has a gap (see recordingLog).
func (r *recording) resumeAt(now time.Time) {
	if r.lostAt.IsZero() {
		return
	}
	r.outages = append(r.outages, outage{From: r.lostAt.Sub(r.start).Seconds(), To: now.Sub(r.start).Seconds(), Row: len(r.t)})
	r.lostAt = time.Time{}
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
