package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The page writes a time into a log and a duration rounded as a whole: just
// under two minutes is 2:00 and "2 min 0 s", not 1:60 and "1 min 60 s". The
// held changes, the knock events and the evidence of a cell show times this
// way. (Needs node; skipped without it.)
func TestThePageWritesTimesRoundedAsAWhole(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	script := `
import { fmtTime, fmtDuration } from './web/js/util.js';
const cases = [
  ['fmtTime', fmtTime, 119.6, '2:00'], ['fmtTime', fmtTime, 119.4, '1:59'], ['fmtTime', fmtTime, 59.7, '1:00'],
  ['fmtTime', fmtTime, 65.2, '1:05'], ['fmtTime', fmtTime, 600, '10:00'], ['fmtTime', fmtTime, 3599.6, '60:00'],
  ['fmtTime', fmtTime, 37.4, '37 s'], ['fmtTime', fmtTime, 4.2, '4.2 s'], ['fmtTime', fmtTime, 0, '0.0 s'], ['fmtTime', fmtTime, NaN, '–'],
  ['fmtDuration', fmtDuration, 119.6, '2 min 0 s'], ['fmtDuration', fmtDuration, 150, '2 min 30 s'], ['fmtDuration', fmtDuration, 3599.7, '60 min 0 s'],
  ['fmtDuration', fmtDuration, 45.4, '45 s'], ['fmtDuration', fmtDuration, 89.4, '89 s'], ['fmtDuration', fmtDuration, Infinity, '–'],
];
let bad = 0;
for (const [name, f, s, want] of cases) {
  const got = f(s);
  if (got !== want) { bad++; console.log('WRONG', name + '(' + s + ') =', JSON.stringify(got), 'want', JSON.stringify(want)); }
}
process.exit(bad ? 1 : 0);
`
	f := filepath.Join(".", "zz_time_check.mjs")
	if err := os.WriteFile(f, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f)
	if out, err := exec.Command(node, f).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
