package server

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// Codex's acceptance for the two changes together (companion repository,
// issue 1, 2026-12-07 13:29 UTC): engine speed and MAF voltage asked for
// from an ECU that offers only engine speed, 1,000 rpm recorded, one
// reading failed, then 3,000 rpm on the same connection. The file read
// back names both ECU ids, both values asked for and the one recorded,
// marks exactly one missed reading and no lost link, and nothing is worked
// out across the mark.
func TestADriveWithAMissedReadingKeepsItsDetailsAndOneMark(t *testing.T) {
	port := &missedScanPort{SimECU: ssm.NewSimECU(), failures: 1}
	port.Caps = []byte{1} // engine speed only
	a := newAppWith(t, func(c *Config) { c.OpenPort = func(string) (ssm.Port, error) { return port, nil } })
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"maf_v", "rpm"}, "recordOnConnect": true}, nil)
	waitForPolls(t, a, 9)
	lg := stopScanTestRecording(t, a, false, 4)

	d := lg.DriveDetails
	if d == nil {
		t.Fatal("the recording read back has no drive details")
	}
	rom, sys := fmt.Sprintf("%X", port.ROMID[:]), fmt.Sprintf("%X", port.SSMID[:])
	if !strings.EqualFold(d.ROMID, rom) || !strings.EqualFold(d.SSMID, sys) {
		t.Errorf("ids %s/%s, want %s/%s", d.ROMID, d.SSMID, rom, sys)
	}
	if d.Selection != "explicit" || !slices.Equal(d.Requested, []string{"maf_v", "rpm"}) || !slices.Equal(d.Recorded, []string{"rpm"}) {
		t.Errorf("selection %q, asked for %v, recorded %v; want explicit, [maf_v rpm], [rpm]", d.Selection, d.Requested, d.Recorded)
	}
	if len(lg.MissedScans) != 1 || !lg.MissedScans[4] {
		t.Errorf("missed readings marked at %v, want row 4 only", lg.MissedScans)
	}
	if len(lg.LinkLosses) != 0 {
		t.Errorf("lost links marked at %v, want none", lg.LinkLosses)
	}
	rpm := lg.Get(logdata.RPM)
	if len(rpm) < 5 || rpm[3] != 1000 || rpm[4] != 3000 {
		t.Fatalf("engine speed %v, want 1000 before the mark and 3000 after it", rpm)
	}
	if mid := lg.Shifted(logdata.RPM, (lg.Time[4]-lg.Time[3])/2)[3]; !math.IsNaN(mid) {
		t.Errorf("a value of %v was worked out across the missed reading", mid)
	}
}
