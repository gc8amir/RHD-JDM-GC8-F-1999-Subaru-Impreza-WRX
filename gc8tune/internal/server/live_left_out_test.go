package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// Line 23bf of WORKLOG.md (Codex's check of issue 7, 19:24 UTC). A link
// asked for engine speed and MAF sensor voltage from an ECU that offered
// engine speed only, and the card named the voltage as left out because
// the ECU "did not advertise" it. The link was lost and came back to the
// same ECU, which now offered the voltage. The link went on reading engine
// speed only, into the same drive, as it should; but both windows still
// said that the ECU did not advertise the voltage, while they listed it as
// offered. What was left out is now said of the moment the link started,
// and where the ECU that answered last offers it, the card says so and
// that Connect reads it. The same goes for the note on remembered values
// that were left out, and on the standard set read because none of them
// was offered.

// What the simulated ECU offers: engine speed only, or every value.
var (
	engineSpeedOnly = []byte{1}
	everyValue      = ssm.NewSimECU().Caps
)

// standardNames lists the names of the values of the standard set, but
// for those with the ids given, in the order of ssm.Params.
func standardNames(but ...string) string {
	var out []string
	for _, p := range ssm.Params {
		if p.Core && !slices.Contains(but, p.ID) {
			out = append(out, p.Name)
		}
	}
	return strings.Join(out, ", ")
}

// standardLeftOut is the note on the values of the standard set that an
// ECU offering only the values with the ids given does not offer.
func standardLeftOut(offered ...string) string {
	n := 0
	for _, p := range ssm.Params {
		if p.Core && !slices.Contains(offered, p.ID) {
			n++
		}
	}
	return fmt.Sprintf("%d of the standard values were not offered when this link started and are left out: %s.", n, standardNames(offered...))
}

// bringBack loses the link and lets it come back to an ECU that offers
// caps, and returns the status once it is back for the n-th time.
func bringBack(t *testing.T, a *app, ports *bluetoothPorts, caps []byte, n int) liveStatus {
	t.Helper()
	ports.caps.Store(caps)
	ports.loseLink()
	waitHold(t, a, 5*time.Second, "reconnecting", func(s holdStatus) bool { return s.State == "reconnecting" })
	ports.down.Store(false)
	waitHold(t, a, 5*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" && s.Restored == n })
	var st liveStatus
	a.must("GET", "/api/live/status", nil, &st)
	return st
}

func TestAValueAskedForAndLeftOutIsSaidToBeOfferedOnceTheLinkComesBackToAnECUThatOffersIt(t *testing.T) {
	const (
		then = "The ECU did not advertise this channel when this link started."
		now  = then + " It offers it now: connect again to read it."
	)
	ports := &bluetoothPorts{}
	ports.caps.Store(engineSpeedOnly)
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true, "params": []string{"rpm", "maf_v"}}, nil)
	waitForPolls(t, a, 2)
	var st liveStatus
	a.must("GET", "/api/live/status", nil, &st)
	check := func(when string, st liveStatus, offered bool, reason string) {
		t.Helper()
		if offers(st, "maf_v") != offered {
			t.Fatalf("set-up, %s: the ECU offers the voltage: %t, want %t", when, !offered, offered)
		}
		want := omittedLiveParam{ID: "maf_v", Name: "MAF sensor voltage", Reason: reason}
		if readIDs(st) != "rpm" || len(st.Omitted) != 1 || st.Omitted[0] != want {
			t.Errorf("%s: reads %q, omitted %+v; want engine speed only, and the voltage left out with %q", when, readIDs(st), st.Omitted, reason)
		}
	}
	check("at Connect", st, false, then)
	check("back to an ECU that offers the voltage", bringBack(t, a, ports, everyValue, 1), true, now)
	check("back to one that does not", bringBack(t, a, ports, engineSpeedOnly, 2), false, then)
}

func TestRememberedValuesLeftOutAreSaidToBeOfferedOnceTheLinkComesBackToAnECUThatOffersThem(t *testing.T) {
	iam, ok := ssm.ParamByID("iam")
	if !ok || iam.CapByte != 0 {
		t.Fatal("the test needs the advance multiplier as a value without a capability flag")
	}
	const (
		chosen  = "Reading the values chosen for this ECU last time. \"Back to the standard set\" forgets that choice. "
		why     = " (unconfirmed values are switched off, or the ECU does not report them)."
		voltage = " The ECU offers MAF sensor voltage now: connect again to read it."
	)
	for _, c := range []struct {
		name       string
		remembered []string
		start      []byte // what the ECU offers when the link starts
		note       string
		back       string // added to the note while an ECU that offers every value is read
	}{
		{"one of two", []string{"rpm", "maf_v"}, engineSpeedOnly, chosen + "1 of them was not offered when this link started and is left out: MAF sensor voltage" + why, voltage},
		// The standard set read instead names the values of it that the
		// ECU does not offer (line 19h), and they are said to be offered
		// once the link comes back to an ECU that offers them, the MAF
		// sensor voltage once.
		{"none", []string{"maf_v"}, engineSpeedOnly, "None of the values chosen for this ECU last time was offered when this link started (MAF sensor voltage), so the standard set is read. " + standardLeftOut("rpm"),
			" The ECU offers MAF sensor voltage, " + standardNames("rpm", "maf_v") + " now: connect again to read them."},
		// Offered by the ECU, but unconfirmed values are switched off: it
		// is not offered now either.
		{"unconfirmed", []string{"rpm", "iam"}, everyValue, chosen + "1 of them was not offered when this link started and is left out: " + iam.Name + why, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			ports := &bluetoothPorts{}
			ports.caps.Store(everyValue)
			a := newHoldApp(t, ports, 20*time.Second)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			connectFor(t, a, map[string]any{"port": "COM7", "params": c.remembered, "unverified": true})
			a.must("POST", "/api/live/disconnect", nil, nil)

			ports.caps.Store(c.start)
			a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
			waitForPolls(t, a, 2)
			var st liveStatus
			a.must("GET", "/api/live/status", nil, &st)
			for _, step := range []struct {
				when string
				st   liveStatus
				note string
			}{
				{"at Connect", st, c.note},
				{"back to an ECU that offers every value", bringBack(t, a, ports, everyValue, 1), c.note + c.back},
				{"back to one that offers what it offered at Connect", bringBack(t, a, ports, c.start, 2), c.note},
			} {
				if readIDs(step.st) != "rpm" || step.st.ProfileNote != step.note {
					t.Errorf("%s: reads %q, note %q; want engine speed only and the note %q", step.when, readIDs(step.st), step.st.ProfileNote, step.note)
				}
			}
		})
	}
}
