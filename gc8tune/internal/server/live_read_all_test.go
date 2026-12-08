package server

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Line 23br of WORKLOG.md (Codex's receipt of 22:39 UTC on issue 7). A link
// asked to read every standard value the ECU offers started while the ECU
// offered engine speed only, and recorded. The link was lost and came back
// to the same ECU, which now offered the MAF sensor voltage as well. The
// link rightly went on with engine speed only, into the same recording;
// but both windows said that every value was read, and the button that
// reads them all was switched off. Now the status names the value the ECU
// offers and the link does not read, the card says so and how to read it,
// and connecting again reads it; the recording keeps its column.
func TestALinkReadingEveryOfferedValueNamesWhatTheECUOffersSinceItCameBack(t *testing.T) {
	speedAndVoltage := []byte{0x01, 0x00, 0x40} // engine speed (byte 1, bit 1) and MAF sensor voltage (byte 3, bit 7)
	const note = "The ECU offers MAF sensor voltage now, which this link does not read: it was not offered when this link started, and a link that comes back reads what it read before, so that a recording keeps its columns. \"Read all ECU-advertised standard channels\" connects again and reads it; a running recording is ended and saved first."
	ports := &bluetoothPorts{}
	ports.caps.Store(engineSpeedOnly)
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true, "profile": allSupportedProfile}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	check := func(when string, st liveStatus, notRead []string, profileNote string) {
		t.Helper()
		if st.Profile != allSupportedProfile || readIDs(st) != "rpm" || !slices.Equal(st.NotRead, notRead) || st.ProfileNote != profileNote || !st.Recording {
			t.Errorf("%s: profile %q, reads %q, not read %q, note %q, recording %t; want engine speed only, not read %q, note %q, recording",
				when, st.Profile, readIDs(st), st.NotRead, st.ProfileNote, st.Recording, notRead, profileNote)
		}
	}
	var st liveStatus
	a.must("GET", "/api/live/status", nil, &st)
	check("at Connect", st, nil, "")
	check("back to an ECU that offers the voltage", bringBack(t, a, ports, speedAndVoltage, 1), []string{"maf_v"}, note)
	waitForPolls(t, a, 2)
	check("back to one that does not", bringBack(t, a, ports, engineSpeedOnly, 2), nil, "")
	waitForPolls(t, a, 2)
	check("back to one that does again", bringBack(t, a, ports, speedAndVoltage, 3), []string{"maf_v"}, note)
	waitForPolls(t, a, 2)

	// Connecting again reads the voltage too, and saves the recording, which
	// has the engine speed only.
	st = liveStatus{}
	connectFor(t, a, map[string]any{"port": "COM7", "reconnect": true, "profile": allSupportedProfile})
	a.must("GET", "/api/live/status", nil, &st)
	if readIDs(st) != "rpm,maf_v" || len(st.NotRead) != 0 || st.ProfileNote != "" || st.Recording {
		t.Errorf("connected again: reads %q, not read %q, note %q, recording %t", readIDs(st), st.NotRead, st.ProfileNote, st.Recording)
	}
	var after holdStatus
	a.must("GET", "/api/live/status", nil, &after)
	if after.LastRecording == nil || after.LastRecording.Saved == "" {
		t.Fatalf("the recording was not saved: %+v", after.LastRecording)
	}
	_, rows := downloadedDrive(t, a, after.LastRecording.Saved)
	if len(rows) < 2 {
		t.Fatalf("the recording has %d rows", len(rows))
	}
	if strings.Contains(strings.Join(rows[0], ","), "MAF") {
		t.Errorf("the recording's columns: %q; want engine speed only", rows[0])
	}

	// Values chosen by name are what was asked for: a value the ECU offers
	// besides them is not named as not read.
	st = liveStatus{}
	connectFor(t, a, map[string]any{"port": "COM7", "reconnect": true, "params": []string{"rpm"}})
	a.must("GET", "/api/live/status", nil, &st)
	if readIDs(st) != "rpm" || len(st.NotRead) != 0 || strings.Contains(st.ProfileNote, "does not read") {
		t.Errorf("engine speed chosen by name: reads %q, not read %q, note %q", readIDs(st), st.NotRead, st.ProfileNote)
	}
}
