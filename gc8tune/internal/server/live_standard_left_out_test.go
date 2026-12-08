package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// The standard set read from an ECU that does not offer all of it left out
// the values the ECU did not offer without naming them (line 19h of
// WORKLOG.md): the card listed what was read and said nothing more. It now
// names them when the link starts, keeps naming them while a link that was
// lost is back, and says so once the ECU offers them, and that Connect
// reads them. With every value offered, nothing is said.
func TestTheStandardSetNamesTheValuesTheECUDoesNotOffer(t *testing.T) {
	ports := &bluetoothPorts{}
	ports.caps.Store(engineSpeedOnly)
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true, "standard": true}, nil)
	waitForPolls(t, a, 2)
	var st liveStatus
	a.must("GET", "/api/live/status", nil, &st)
	note := standardLeftOut("rpm")
	if readIDs(st) != "rpm" || st.ProfileNote != note {
		t.Errorf("at Connect: reads %q, note %q; want engine speed only and the note %q", readIDs(st), st.ProfileNote, note)
	}
	back := bringBack(t, a, ports, everyValue, 1)
	offered := note + " The ECU offers " + standardNames("rpm") + " now: connect again to read them."
	if readIDs(back) != "rpm" || back.ProfileNote != offered {
		t.Errorf("back to an ECU that offers every value: reads %q, note %q; want engine speed only and the note %q", readIDs(back), back.ProfileNote, offered)
	}
	again := bringBack(t, a, ports, engineSpeedOnly, 2)
	if readIDs(again) != "rpm" || again.ProfileNote != note {
		t.Errorf("back to one that offers engine speed only: reads %q, note %q; want %q", readIDs(again), again.ProfileNote, note)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)

	ports.caps.Store(everyValue)
	ports.down.Store(false)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "standard": true}, nil)
	waitForPolls(t, a, 2)
	// A fresh status: an empty note is left out of the answer, so reading
	// it into st would keep the note read above.
	var all liveStatus
	a.must("GET", "/api/live/status", nil, &all)
	if readIDs(all) != coreIDs() || all.ProfileNote != "" {
		t.Errorf("an ECU that offers every value: reads %q, note %q; want the standard set and no note", readIDs(all), all.ProfileNote)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// One value of the standard set that the ECU does not offer is named on
// its own, in the singular. All ECU-advertised standard channels names
// nothing: it asks for what the ECU offers.
func TestOneStandardValueNotOfferedIsNamedOnItsOwn(t *testing.T) {
	var avail []ssm.Param
	for _, p := range ssm.Params {
		if p.ID != "wg" {
			avail = append(avail, p)
		}
	}
	choice := chooseValues(connectRequest{Standard: true}, avail, nil)
	want := "1 of the standard values was not offered when this link started and is left out: Wastegate duty."
	if choice.mode != "standard" || choice.note != want {
		t.Errorf("standard set: mode %q, note %q; want standard and %q", choice.mode, choice.note, want)
	}
	if !slices.Equal(choice.leftOut, []string{"wg"}) || strings.Join(choice.requested, ",") != coreIDs() {
		t.Errorf("standard set: left out %q, asked for %q; want wg, and the whole standard set", choice.leftOut, choice.requested)
	}
	all := chooseValues(connectRequest{Profile: allSupportedProfile}, avail, nil)
	if all.note != "" || len(all.leftOut) != 0 || slices.Contains(all.requested, "wg") {
		t.Errorf("all advertised: note %q, left out %q, asked for %q; want no note, nothing left out and only what is offered", all.note, all.leftOut, all.requested)
	}
}
