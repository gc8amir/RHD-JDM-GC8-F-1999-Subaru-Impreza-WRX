package server

import (
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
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
// the link is started again after a wait, again and again until it comes
// back or the hold runs out: on the same port, or, for a link on the
// outgoing port of a Bluetooth device, only through an outgoing port of
// that device (heldPortFor). It takes only an ECU that reports the same
// firmware id and SSM system id, and reads the same values in the same
// order, so that a recording that was running goes on with the same
// columns. The time without readings is a gap in the recording, and the
// log made from it says when and for how long the link was lost.
//
// When the hold runs out is fixed at the moment the link is lost, and it is
// the time the status shows from then on. It is not moved. It is the limit
// for everything that is done to bring the link back: closing the port that
// failed, every attempt to open it again, asking the ECU to identify itself,
// and taking the link back as the link that is up. When it has passed, the
// link is given up at that moment and a recording that was running is
// saved, whatever is going on then: the port that failed may still be being
// closed, and opening a port can take the operating system long. None of
// that is waited for. No attempt begins after it, nothing is written to the
// port of an attempt after it, and a link is taken back only before it;
// whether it is still before it is looked at with the state of the link
// locked, in the same step that makes the link the one that is up.
//
// Disconnect, or a new Connect, stops the trying at once, whenever it comes:
// no attempt begins after it, and nothing more is written to the port of an
// attempt, also in the middle of an identification.
//
// An ECU that stops answering on a port that works (the ignition switched
// off) cannot be told from a Bluetooth link that went quiet without the
// port reporting an error. Without Reconnect it is waited for on the same
// port. With Reconnect it is waited for only until a reading fails once
// no reading has come back from the ECU for quietFor: the link is then lost
// as above, and is given up when the hold runs out, also where only the
// ignition was off.

// defaultRetryDelays are the waits before each attempt to bring a lost link
// back; the last one is repeated. The first is short, for a link that only
// hiccupped. 20 s is the wait Windows imposes after the tuner lost power.
var defaultRetryDelays = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second}

// defaultHoldFor is how long a lost link is tried before it is given up.
const defaultHoldFor = 5 * time.Minute

// defaultQuietFor is how long no reading may come back from the ECU on a
// link with Reconnect before a reading that fails has the link taken as
// lost. A reading that gets no answer takes about 4 s, so this is about the
// third of them in a row.
const defaultQuietFor = 10 * time.Second

// linkInfo is what the link that is up was asked for and found.
type linkInfo struct {
	req         connectRequest
	details     *logdata.DriveDetails // fixed at identification for the life of this link
	profileNote string
	omitted     []omittedLiveParam
	leftOut     []string // values asked for that the ECU did not offer when the link started
	// ident is what Windows' records said of the port while the ECU first
	// answered on it (bindIdentity), fixed for the life of this link: a
	// lost link is brought back only through the device it names
	// (heldPortFor).
	ident portIdentity
}

// holding is a lost link being brought back. There is one for each time the
// link is lost, made at that moment (see loseLocked) and kept in live.hold
// until the link is back, given up or ended.
type holding struct {
	req connectRequest // what the link that was lost was asked for
	// link is the link that was lost. Only an ECU reporting its firmware
	// id and SSM system id is taken, and the values of its drive details
	// are read, in their order (details.Recorded).
	link  *linkInfo
	why   string // what happened to the link
	lost  time.Time
	until time.Time // when trying stops: fixed when the link is lost
	// timer gives the link up at until, whatever is going on then (see
	// expireHold). It runs from the moment the link is lost.
	timer *time.Timer
	// back is set when the link is taken back. Until then nothing is
	// written to the port of an attempt once until has passed, or once the
	// bringing back has ended (see heldPort).
	back atomic.Bool
	// done is set when the bringing back has ended, however it ended: the
	// link is back, given up, or ended (Disconnect, a new Connect, another
	// ECU). See endHoldLocked.
	done atomic.Bool
	// answered is set when the ECU has identified itself to an attempt.
	answered atomic.Bool
	// What follows is written by the loops that end the lost link and bring
	// it back, and read by whoever gives the link up, all with live.mu held.
	cleared bool   // the link that was lost is out of the way: its reader has stopped and its port is closed, or the wait for that is over
	tries   int    // attempts that have failed
	last    string // what the last of them ran into
	port    string // the port the last attempt was made on (heldPortFor)
	dialing bool   // an attempt is out: its port is being opened, or the ECU asked to identify itself
}

// over reports whether the time for bringing the link back has run out
// without the link having been taken back.
func (h *holding) over() bool {
	return !h.back.Load() && !time.Now().Before(h.until)
}

// shut reports whether the port of an attempt sends nothing more: the time
// for bringing the link back has run out, or the bringing back has ended
// otherwise (Disconnect stops the trying at once), without the link having
// been taken back.
func (h *holding) shut() bool {
	// done is looked at before back: a link that was taken back has back
	// set before done.
	ended := h.done.Load() || !time.Now().Before(h.until)
	return ended && !h.back.Load()
}

// errHoldOver is what a request gets that would go out to the port of an
// attempt once bringing the link back is over: its time has run out, or the
// trying was stopped.
var errHoldOver = errors.New("bringing the link back is over (its time ran out, or the trying was stopped); nothing more is sent")

// heldPort is the port of an attempt to bring a lost link back. It sends
// only while the time for that has not run out and the trying has not been
// stopped, or once the link has been taken back: a request that would go
// out after that on a link that was not taken back is refused, whatever
// the loop that sends it knows.
type heldPort struct {
	ssm.Port
	hold *holding
}

func (p heldPort) Write(b []byte) (int, error) {
	if p.hold.shut() {
		return 0, errHoldOver
	}
	return p.Port.Write(b)
}

// heldStreamPort is a heldPort whose line can be interrupted (see
// ssm.StreamPort).
type heldStreamPort struct {
	heldPort
	line ssm.StreamPort
}

func (p heldStreamPort) InterruptStream() error {
	if p.hold.shut() {
		return errHoldOver
	}
	return p.line.InterruptStream()
}

// limit returns p as the port of an attempt to bring the link back.
func (h *holding) limit(p ssm.Port) ssm.Port {
	held := heldPort{Port: p, hold: h}
	if line, ok := p.(ssm.StreamPort); ok {
		return heldStreamPort{heldPort: held, line: line}
	}
	return held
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
	Port     string  // the port the link came back on, when another than before
	LostOn   string  // the port the link was on when it was lost
}

// ports is what the saved recording says of the ports of o.
func (o outage) ports() logdata.PortChange {
	return logdata.PortChange{LostOn: o.LostOn, BackOn: o.Port}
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

// quietFor is how long no reading may come back from the ECU on a link
// with Reconnect, counted from the last one that did or from when the link
// came up, before a reading that fails has the link taken as lost, as one
// whose port failed is: its port is closed and the link brought back.
func (sv *Server) quietFor() time.Duration {
	if sv.cfg.QuietFor > 0 {
		return sv.cfg.QuietFor
	}
	return defaultQuietFor
}

// status is the status of a link being brought back.
func (h *holding) status(req connectRequest, restored int) liveStatus {
	return liveStatus{
		State: "reconnecting", Port: req.Port, Sim: req.Port == SimPort, Reconnect: true, Restored: restored, ROMID: h.link.details.ROMID, SSMID: h.link.details.SSMID,
		Error: "The link to the tuner was lost: " + h.why + ". Reconnecting by itself. A recording that was running goes on once the link is back, with a gap where there are no readings. Disconnect to stop trying.",
		Retry: &retryStatus{Tries: h.tries, Since: unixMS(h.lost), Until: unixMS(h.until), Last: h.last},
	}
}

// givingUp says why a lost link is given up. opened matters only while an
// attempt is still out: whether that attempt has its port open.
func (h *holding) givingUp(port string, opened bool) string {
	var b strings.Builder
	if h.port != "" && !strings.EqualFold(h.port, port) {
		fmt.Fprintf(&b, "The link to the tuner was lost (%s) on %s and did not come back on %s, the outgoing port Windows listed for the same Bluetooth device, within %s", h.why, port, h.port, h.until.Sub(h.lost).Round(time.Second))
	} else {
		fmt.Fprintf(&b, "The link to the tuner was lost (%s) and did not come back on %s within %s", h.why, port, h.until.Sub(h.lost).Round(time.Second))
	}
	if h.tries > 0 {
		fmt.Fprintf(&b, ": %d attempt(s); the last one: %s", h.tries, strings.TrimSpace(h.last))
	} else {
		b.WriteString(".")
	}
	switch {
	case !h.cleared:
		b.WriteString(" When the time ran out, the port the link was lost on had not been closed yet, so no attempt to open it again had begun. Closing it is not waited for.")
	case h.dialing && h.answered.Load():
		b.WriteString(" Another attempt had opened the port and the ECU answered it, but not in time: the link was not back before the time ran out, and it is not taken back after that. The port is closed, and nothing more is sent to it.")
	case h.dialing && opened:
		b.WriteString(" When the time ran out, another attempt had opened the port and was waiting for the ECU to identify itself. It is not waited for: the port is closed.")
	case h.dialing:
		b.WriteString(" When the time ran out, another attempt was still opening the port, and the operating system had not come back from that. It is not waited for: if the port opens after all, it is closed again and nothing is sent to it.")
	}
	b.WriteString(" The link has ended. Connect again once the tuner is back.")
	return b.String()
}

// endHoldLocked ends the bringing back of a lost link, if one is being
// brought back, for a caller that holds l.mu: the link is back, given up or
// ended. The time that was shown for it then means nothing any more. Unless
// the link was taken back, nothing more is sent to the port of an attempt
// from then on (see heldPort): an identification that is under way when
// the trying is stopped asks the ECU no more.
func (l *live) endHoldLocked() {
	if h := l.hold; h != nil {
		h.timer.Stop()
		h.done.Store(true)
		l.hold = nil
	}
}

// expireHold gives a lost link up once its hold has run out, whatever is
// being done to bring it back at that moment: closing the port that failed,
// waiting for the reader of the lost link, waiting for the turn of the next
// attempt, opening the port, or waiting for the ECU to identify itself. A
// recording that was running is saved now, not when any of that comes
// back. A loop that was doing it finds itself replaced when it does: no
// attempt begins, a port that has been opened is closed, and nothing is
// sent to it. h names the lost link; if it has been ended, replaced or
// brought back since, nothing is done.
func (sv *Server) expireHold(h *holding) {
	l := sv.live
	l.mu.Lock()
	if l.hold != h {
		l.mu.Unlock()
		return
	}
	// The link here is the one that was lost, while its port is still being
	// closed, or the one that makes the attempts, or none in between.
	stop, closePort := l.stop, l.closePort
	l.stop, l.ended, l.closePort = nil, nil, nil
	l.endHoldLocked()
	why := h.givingUp(h.req.Port, closePort != nil)
	l.st = liveStatus{State: "off", Port: h.req.Port, Profile: h.req.Profile, Error: why}
	l.client, l.wire, l.cur, l.acquisition = nil, nil, nil, nil
	// The recording to save is the one running with the link given up. This
	// goroutine does not hold linkMu: by the time it saves, the owner may
	// have stopped that recording and connected again with a recording of
	// the new link, which is not this one's to stop.
	rec := l.rec
	if stop != nil {
		close(stop)
	}
	l.mu.Unlock()
	// The port is closed on the side, so that neither the status nor the
	// recording waits for it: the port of an attempt that is asking the
	// ECU, or the port that failed, if closing it has not come back.
	if closePort != nil {
		go closePort()
	}
	l.publish("status", l.status())
	if rec == nil {
		return
	}
	if sv.givenUpSaving != nil {
		sv.givenUpSaving()
	}
	func() {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("internal error while saving the recording: %v\n%s", v, debug.Stack())
			}
		}()
		sv.stopRecordingOf(rec, logdata.DriveEnd{Reason: logdata.EndGivenUp, Detail: why})
	}()
	l.publish("status", l.status())
}

// loseLocked notes that the link that is up was lost and is to be brought
// back, for a caller that holds l.mu and has found l.cur set. It fixes the
// time at which trying stops, starts the clock that gives the link up at
// that time, shows both in the status and marks the moment in a recording
// that is running. A link that is already noted as lost keeps what was
// noted then: the reason, the moment and the time at which trying stops.
func (sv *Server) loseLocked(why string) *holding {
	l := sv.live
	now := time.Now()
	// The mark is set anew where a reading came in after the link was noted
	// as lost: one that was on its way out of a port found stuck.
	if l.rec != nil && l.rec.lostAt.IsZero() {
		l.rec.lostAt = now
		l.rec.lostOn = l.cur.req.Port
	}
	if l.hold != nil {
		return l.hold
	}
	h := &holding{req: l.cur.req, link: l.cur, why: why, lost: now, until: now.Add(sv.holdFor())}
	h.timer = time.AfterFunc(h.until.Sub(now), func() { sv.expireHold(h) })
	l.hold = h
	l.st = h.status(h.req, l.restored)
	return h
}

// markLost tells the windows at once that the link is lost and being
// brought back, before the port has been closed, and marks the moment in a
// recording that is running. The time until which the link is tried runs
// from here (see loseLocked).
func (sv *Server) markLost(stop chan struct{}, why string) {
	l := sv.live
	l.mu.Lock()
	if l.stop != stop || l.cur == nil {
		l.mu.Unlock()
		return
	}
	sv.loseLocked(why)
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
// running, and a new link is started that brings it back. The time for
// that has been running since the link was noted as lost. If it runs out
// while the loop of the lost link is waited for here, the link is given up
// then (see expireHold), and no new link is started.
func (sv *Server) holdLinkLocked(stop chan struct{}, why string) {
	l := sv.live
	l.mu.Lock()
	if l.stop != stop || l.cur == nil {
		l.mu.Unlock()
		return
	}
	hold := sv.loseLocked(why)
	oldStop, ended, closePort := l.stop, l.ended, l.closePort
	l.stop, l.ended, l.closePort = nil, nil, nil
	l.client, l.wire, l.acquisition = nil, nil, nil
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
	l.mu.Lock()
	hold.cleared = true
	l.mu.Unlock()
	sv.startLinkLocked(hold.req, hold)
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
		sv.expireHold(h)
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
	r.outages = append(r.outages, outage{From: r.lostAt.Sub(r.start).Seconds(), To: now.Sub(r.start).Seconds(), Row: r.samples(), Port: r.backOn, LostOn: r.lostOn})
	r.lostAt, r.lostOn, r.backOn = time.Time{}, "", ""
	return true
}

// outageNote says when the link was lost during a recording, or "" when it
// never was.
func outageNote(r *recording) string {
	var parts []string
	for _, o := range r.outages {
		part := fmt.Sprintf("from %.1f s for %.1f s", o.From, o.To-o.From)
		if o.Port != "" {
			part += fmt.Sprintf(" (back on %s, which Windows listed as the outgoing port of the same Bluetooth device)", o.Port)
		}
		parts = append(parts, part)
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

// heldPortFor says which port an attempt to bring back a lost link opens,
// from what Windows' records say now (inv). The link was on port, and
// ident is what the records said of it while the ECU answered there.
//
// A link on the outgoing port of a Bluetooth device is brought back only
// through an outgoing port of that device: the one it was on, while
// Windows lists it as such, or else the one outgoing port Windows lists
// for that device, where every record could be read. Otherwise no port is
// opened, and why says why: another device or the incoming port has the
// old number, the device has more than one outgoing port or none, or the
// records cannot be read or not all of them. Any other link is tried on
// the same port, unless Windows now lists that port as something else
// than it did, or, where the records said nothing of it when the link
// came up, as one of Windows' Bluetooth serial ports: which device such a
// link was on cannot be told (Codex's review of 22:33 UTC on issue 26).
func heldPortFor(ident portIdentity, port string, inv btInventory) (next, why string) {
	now := inv.identify(port)
	was := fmt.Sprintf("It was on %s, %s", port, ident)
	if ident.side != btOutgoing {
		if !ident.known && now.side != "" {
			return "", fmt.Sprintf("%s; Windows now lists that port as %s, and which device the link was on is not known, so it cannot be checked against that", was, now)
		}
		if ident.known && now.known && now != ident {
			return "", fmt.Sprintf("%s; Windows now lists that port as %s", was, now)
		}
		return port, ""
	}
	if !inv.known {
		return "", fmt.Sprintf("%s, and Windows could not be asked which device each port belongs to now, so whether %s still is cannot be checked", was, port)
	}
	if now == ident {
		return port, ""
	}
	var same []string
	for name, p := range inv.ports {
		if p.Outgoing && p.Address == ident.device {
			same = append(same, name)
		}
	}
	sort.Strings(same)
	switch {
	case len(same) == 1 && inv.complete:
		return same[0], ""
	case len(same) > 1:
		return "", fmt.Sprintf("%s; Windows now lists more than one outgoing port of that device (%s), so which one the tuner answers on is not known", was, strings.Join(same, ", "))
	case len(same) == 1:
		return "", fmt.Sprintf("%s; Windows lists %s as an outgoing port of that device, but the records of some ports could not be read, so whether it is the only one is not known", was, same[0])
	case now.known && now.side != "":
		return "", fmt.Sprintf("%s; Windows now lists %s as %s, and no outgoing port of %s", was, port, now, ident.device)
	case !inv.complete:
		return "", fmt.Sprintf("%s; the records of some ports could not be read, and none of the others is an outgoing port of that device", was)
	}
	return "", fmt.Sprintf("%s; Windows lists no outgoing port of that device now", was)
}

// notBroughtBack says why a lost link is ended instead of being brought
// back: no port can be opened that is surely the one of the device the
// link was on (why, from heldPortFor).
func (h *holding) notBroughtBack(why string) string {
	return fmt.Sprintf("The link to the tuner was lost (%s). %s. No port was opened to bring it back, and the link has ended rather than read another device into the same recording. Choose \"Look again\" or \"Find the tuner\", then connect.", h.why, why)
}

// listedAs is what the page said of a port it listed as the outgoing port
// of device (connectRequest.Device): nothing, when device is empty.
func listedAs(device string) portIdentity {
	if device == "" {
		return portIdentity{}
	}
	return portIdentity{known: true, side: btOutgoing, device: device}
}
