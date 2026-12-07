package logdata

import (
	"strings"
	"testing"
)

// The usual step of a file is what a row stands for where nothing else says
// it, what rows whose time cannot be read are spread at, and what the note
// on a coarse clock names as its step. Where the dates of a file are read,
// a step of twelve hours or more is a pause, not a step of the logging rate,
// and it does not count in the usual step; in a small file such steps can
// be most of them. Rows whose time cannot be read that lie between two rows
// twelve hours or more apart are not spread over that time either, whatever
// the usual step: the user guide says that two rows twelve hours or more
// apart by their dates always have a pause between them.
func TestRowsWithoutATimeDoNotTakeAwayAPauseOfADay(t *testing.T) {
	for _, stamps := range [][]string{
		{"2026-12-05 12:00:00.000", "2026-12-06 12:00:00.000", "--", "--", "2026-12-07 12:00:00.000"},
		{"2026-12-05 12:00:00.000", "2026-12-05 12:00:00.100", "2026-12-06 12:00:00.000", "2026-12-07 12:00:00.000", "--", "--", "2026-12-08 12:00:00.000"},
		// Rows five hours apart: spread at that step, the two rows without a
		// time would cut the day into three steps of eight hours.
		{"2026-12-05 02:00:00.000", "2026-12-05 07:00:00.000", "2026-12-05 12:00:00.000", "--", "--", "2026-12-06 12:00:00.000"},
	} {
		l := stampedLog(t, stamps...)
		// The last row with a time and the one before it with a time are
		// a day apart by their dates; the two rows between them hold none.
		last := l.Len() - 1
		paused := false
		for i := last - 2; i <= last; i++ {
			paused = paused || l.Gap[i]
		}
		if !paused {
			t.Errorf("%q: no pause between the last two rows with a time, a day apart by their dates: the rows are at %v s, with pauses before %v; the usual step is taken to be %.0f s; notes %q",
				stamps, l.Time, l.Gap, l.SampleInterval(), l.Warnings)
		}
		if !hasWarning(l, "the time could not be read on 2 of") || !hasWarning(l, "the others lie where the recording pauses") {
			t.Errorf("%q: notes %q", stamps, l.Warnings)
		}
	}
}

// The same usual step is named in the note on a clock coarser than the
// logging rate as the step of the column. In a small file whose clock
// counts whole seconds that is the second the clock moves by, not the pause
// of a day.
func TestTheNoteOnACoarseClockNamesItsStepNotAPause(t *testing.T) {
	l := stampedLog(t,
		"2026-12-05 12:00:00", "2026-12-05 12:00:00",
		"2026-12-05 12:00:01", "2026-12-05 12:00:01",
		"2026-12-06 12:00:00", "2026-12-06 12:00:00")
	note := ""
	for _, w := range l.Warnings {
		if strings.Contains(w, "coarser than the logging rate") {
			note = w
		}
	}
	if !strings.Contains(note, "moves in steps of about 1 s") {
		t.Errorf("the clock moves by a second, and pauses for a day; the note says %q", note)
	}
}
