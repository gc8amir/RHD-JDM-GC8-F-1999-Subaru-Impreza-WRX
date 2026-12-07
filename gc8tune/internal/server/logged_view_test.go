package server

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// The "Logged" view of a map lays one channel of the logs over the cells of
// the map: what did the knock correction, the fuel correction, the boost, or
// a column the program does not know, read where the engine ran? Every row
// counts on the cell nearest to it, and a cell shows the mean (weighted by
// how long each row stands), the lowest and the highest reading of its rows.

type loggedAnswer struct {
	Seconds [][]float64 `json:"seconds"`
	Total   float64     `json:"total"`
	Note    string      `json:"note"`
	Offer   []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Units   string `json:"units"`
		Logs    int    `json:"logs"`
		Derived string `json:"derived"`
	} `json:"offer"`
	Logged *struct {
		ID      string       `json:"id"`
		Name    string       `json:"name"`
		Units   string       `json:"units"`
		Mean    [][]*float64 `json:"mean"`
		Min     [][]*float64 `json:"min"`
		Max     [][]*float64 `json:"max"`
		Seconds [][]float64  `json:"seconds"`
		Rows    [][]int      `json:"rows"`
		Total   float64      `json:"total"`
		Without float64      `json:"without"`
		Lacking []string     `json:"lacking"`
		Other   []string     `json:"other"`
	} `json:"logged"`
}

// sparkAxes returns the breakpoints of the base ignition map of the open
// tune: load across, engine speed down.
func sparkAxes(t *testing.T, a *app) (load, rpm []float64) {
	t.Helper()
	var mv struct {
		X struct {
			Values []float64 `json:"values"`
		} `json:"x"`
		Y struct {
			Values []float64 `json:"values"`
		} `json:"y"`
	}
	a.must("GET", "/api/map?id=base_spark_mt", nil, &mv)
	if len(mv.X.Values) < 8 || len(mv.Y.Values) < 10 {
		t.Fatalf("the base ignition map has %d by %d breakpoints", len(mv.Y.Values), len(mv.X.Values))
	}
	return mv.X.Values, mv.Y.Values
}

// num writes a number so that it is read back as the same number.
func num(v float64) string {
	if math.IsNaN(v) {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// handDrive is a log of nine rows on the base ignition map, written by hand:
//
//	row  time  where                                  knock  oil
//	1    0.0   on cell A (row 5, column 4)            -1     40
//	2    0.1   on A; the row stands for 0.3 s         -3     42
//	3    0.4   on A                                    0     44
//	4    0.5   between A and B, three quarters to B   -2     50
//	5    0.6   the same                               -4     52
//	6    0.7   on cell C (row 7, column 2)            -      60
//	7    0.8   on C                                   -      -
//	8    0.9   engine speed was not read              -9     99
//	9    1.0   on C                                   0.5    62
//
// B is the cell right of A. The knock correction and a column the program
// does not know ("Oil pressure") are the channels to lay over the map.
func handDrive(load, rpm []float64, oilUnits string) string {
	nan := math.NaN()
	between := load[4] + 0.75*(load[5]-load[4])
	rows := [][5]float64{
		{0.0, rpm[5], load[4], -1, 40},
		{0.1, rpm[5], load[4], -3, 42},
		{0.4, rpm[5], load[4], 0, 44},
		{0.5, rpm[5], between, -2, 50},
		{0.6, rpm[5], between, -4, 52},
		{0.7, rpm[7], load[2], nan, 60},
		{0.8, rpm[7], load[2], nan, nan},
		{0.9, nan, load[2], -9, 99},
		{1.0, rpm[7], load[2], 0.5, 62},
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Time (s),Engine speed (rpm),Engine load (g/rev),Feedback knock correction (°),Oil pressure (%s)\r\n", oilUnits)
	for _, r := range rows {
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s\r\n", num(r[0]), num(r[1]), num(r[2]), num(r[3]), num(r[4]))
	}
	return b.String()
}

// cellWant is what a cell must show: the mean, lowest and highest reading,
// the time and the number of its rows.
type cellWant struct {
	mean, min, max, seconds float64
	rows                    int
}

// checkLogged compares the answer with what each named cell must show; every
// other cell must be empty.
func checkLogged(t *testing.T, at string, tv loggedAnswer, want map[[2]int]cellWant) {
	t.Helper()
	lv := tv.Logged
	if lv == nil {
		t.Fatalf("%s: no logged view in the answer (note %q)", at, tv.Note)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }
	for r := range lv.Mean {
		for c := range lv.Mean[r] {
			w, ok := want[[2]int{r, c}]
			mean, lo, hi := lv.Mean[r][c], lv.Min[r][c], lv.Max[r][c]
			if !ok {
				if mean != nil || lo != nil || hi != nil || lv.Rows[r][c] != 0 || lv.Seconds[r][c] != 0 {
					t.Errorf("%s: cell (%d, %d) holds no row of the log and shows mean %s, lowest %s, highest %s, %d row(s), %v s", at, r, c, shown(mean), shown(lo), shown(hi), lv.Rows[r][c], lv.Seconds[r][c])
				}
				continue
			}
			if mean == nil || lo == nil || hi == nil {
				t.Errorf("%s: cell (%d, %d) shows mean %s, lowest %s, highest %s; wanted %v, %v, %v", at, r, c, shown(mean), shown(lo), shown(hi), w.mean, w.min, w.max)
				continue
			}
			if !near(*mean, w.mean) || !near(*lo, w.min) || !near(*hi, w.max) || !near(lv.Seconds[r][c], w.seconds) || lv.Rows[r][c] != w.rows {
				t.Errorf("%s: cell (%d, %d) shows mean %v, lowest %v, highest %v over %d row(s) and %v s; wanted mean %v, lowest %v, highest %v over %d row(s) and %v s",
					at, r, c, *mean, *lo, *hi, lv.Rows[r][c], lv.Seconds[r][c], w.mean, w.min, w.max, w.rows, w.seconds)
			}
		}
	}
}

func shown(v *float64) string {
	if v == nil {
		return "none"
	}
	return num(*v)
}

func traceOf(t *testing.T, a *app, mapID, channel string, logs ...int) loggedAnswer {
	t.Helper()
	q := url.Values{"map": {mapID}}
	if channel != "" {
		q.Set("channel", channel)
	}
	if len(logs) > 0 {
		ids := make([]string, len(logs))
		for i, id := range logs {
			ids[i] = strconv.Itoa(id)
		}
		q.Set("logs", strings.Join(ids, ","))
	}
	var tv loggedAnswer
	a.must("GET", "/api/trace?"+q.Encode(), nil, &tv)
	return tv
}

func TestALoggedChannelIsLaidOverTheCellsOfAMap(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	load, rpm := sparkAxes(t, a)
	a.mustUploadAs("/api/logs", "drive.csv", []byte(handDrive(load, rpm, "psi")))

	A, B, C := [2]int{5, 4}, [2]int{5, 5}, [2]int{7, 2}

	// The knock correction. On A the row of -3° stands three times as long
	// as the rows of -1° and 0°: the mean is -2°, not the -1.33° of counting
	// rows. The rows between A and B lie nearest to B and count there only.
	// The rows on C without a reading count for nothing, and so does the
	// reading of -9° on the row that cannot be placed.
	tv := traceOf(t, a, "base_spark_mt", "k:knock")
	checkLogged(t, "knock correction", tv, map[[2]int]cellWant{
		A: {mean: -2, min: -3, max: 0, seconds: 0.5, rows: 3},
		B: {mean: -3, min: -4, max: -2, seconds: 0.2, rows: 2},
		C: {mean: 0.5, min: 0.5, max: 0.5, seconds: 0.1, rows: 1},
	})
	lv := tv.Logged
	if lv.ID != "k:knock" || lv.Name != "Knock correction" || lv.Units != "°" {
		t.Errorf("the view is headed %q, %q, %q", lv.ID, lv.Name, lv.Units)
	}
	if math.Abs(lv.Total-0.8) > 1e-9 || math.Abs(lv.Without-0.2) > 1e-9 {
		t.Errorf("%.3f s with a reading and %.3f s without one; wanted 0.8 s and 0.2 s", lv.Total, lv.Without)
	}
	if len(lv.Lacking) != 0 || len(lv.Other) != 0 {
		t.Errorf("logs named as left out: %v, %v", lv.Lacking, lv.Other)
	}
	// The shading "where the logs ran" is what it is without a channel: the
	// eight rows that can be placed, a second in all, divided among the
	// cells around each row.
	plain := traceOf(t, a, "base_spark_mt", "")
	if plain.Logged != nil {
		t.Errorf("a logged view was sent although no channel was asked for")
	}
	if math.Abs(tv.Total-1.0) > 1e-9 || math.Abs(plain.Total-tv.Total) > 1e-12 {
		t.Errorf("time placed on the map: %v s with a channel, %v s without; wanted 1 s both times", tv.Total, plain.Total)
	}
	for r := range plain.Seconds {
		for c := range plain.Seconds[r] {
			if plain.Seconds[r][c] != tv.Seconds[r][c] {
				t.Errorf("cell (%d, %d): %v s of driving without a channel, %v s with one", r, c, plain.Seconds[r][c], tv.Seconds[r][c])
			}
		}
	}
	if got := tv.Seconds[5][4]; math.Abs(got-0.55) > 1e-9 {
		t.Errorf("driving on A: %v s, wanted 0.55 s (0.5 s on it and a quarter of 0.2 s beside it)", got)
	}

	// A column the program does not know is offered by its name and laid
	// over the map like any other.
	oil := traceOf(t, a, "base_spark_mt", "n:Oil pressure")
	checkLogged(t, "oil pressure", oil, map[[2]int]cellWant{
		A: {mean: (40*0.1 + 42*0.3 + 44*0.1) / 0.5, min: 40, max: 44, seconds: 0.5, rows: 3},
		B: {mean: 51, min: 50, max: 52, seconds: 0.2, rows: 2},
		C: {mean: 61, min: 60, max: 62, seconds: 0.2, rows: 2},
	})
	if oil.Logged.Name != "Oil pressure" || oil.Logged.Units != "psi" {
		t.Errorf("the view is headed %q, %q", oil.Logged.Name, oil.Logged.Units)
	}
	if math.Abs(oil.Logged.Total-0.9) > 1e-9 || math.Abs(oil.Logged.Without-0.1) > 1e-9 {
		t.Errorf("%.3f s with a reading and %.3f s without one; wanted 0.9 s and 0.1 s", oil.Logged.Total, oil.Logged.Without)
	}

	// What is offered: the channels the program knows in their usual order,
	// then the columns it does not know. The airflow is not a column of the
	// file: the program worked it out from load and engine speed, and the
	// offer says so.
	var ids []string
	for _, o := range tv.Offer {
		ids = append(ids, fmt.Sprintf("%s|%s|%s|%d|%v", o.ID, o.Name, o.Units, o.Logs, o.Derived != ""))
	}
	want := []string{"k:rpm|Engine speed|rpm|1|false", "k:load|Engine load|g/rev|1|false", "k:maf|Mass airflow|g/s|1|true", "k:knock|Knock correction|°|1|false", "n:Oil pressure|Oil pressure|psi|1|false"}
	if strings.Join(ids, "; ") != strings.Join(want, "; ") {
		t.Errorf("channels on offer:\n  %s\nwanted\n  %s", strings.Join(ids, "; "), strings.Join(want, "; "))
	}
}

// With several logs ticked, a log that does not hold the channel is left out
// and named, and so is a log whose column of that name is in another unit:
// pounds and bar must not be averaged.
func TestALogWithoutTheChannelOrInAnotherUnitIsLeftOutAndNamed(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	load, rpm := sparkAxes(t, a)
	a.mustUploadAs("/api/logs", "drive.csv", []byte(handDrive(load, rpm, "psi")))
	// A second drive on cell A: no knock column, and oil pressure in bar.
	var b strings.Builder
	b.WriteString("Time (s),Engine speed (rpm),Engine load (g/rev),Oil pressure (bar)\r\n")
	for i := 0; i < 5; i++ {
		fmt.Fprintf(&b, "%s,%s,%s,3\r\n", num(float64(i)*0.1), num(rpm[5]), num(load[4]))
	}
	a.mustUploadAs("/api/logs", "second.csv", []byte(b.String()))
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 2 {
		t.Fatalf("%d logs open", len(st.Logs))
	}
	first, second := st.Logs[0].ID, st.Logs[1].ID
	if st.Logs[0].Name != "drive.csv" {
		first, second = second, first
	}
	A, B, C := [2]int{5, 4}, [2]int{5, 5}, [2]int{7, 2}
	knockWant := map[[2]int]cellWant{
		A: {mean: -2, min: -3, max: 0, seconds: 0.5, rows: 3},
		B: {mean: -3, min: -4, max: -2, seconds: 0.2, rows: 2},
		C: {mean: 0.5, min: 0.5, max: 0.5, seconds: 0.1, rows: 1},
	}
	oilWant := map[[2]int]cellWant{
		A: {mean: (40*0.1 + 42*0.3 + 44*0.1) / 0.5, min: 40, max: 44, seconds: 0.5, rows: 3},
		B: {mean: 51, min: 50, max: 52, seconds: 0.2, rows: 2},
		C: {mean: 61, min: 60, max: 62, seconds: 0.2, rows: 2},
	}
	for _, order := range [][]int{nil, {first, second}, {second, first}, {second, first, second, first}} {
		at := fmt.Sprintf("logs asked for: %v", order)
		// The order in which the logs are asked for does not matter, and
		// neither does a log that is named twice: the program takes each
		// log once, in the order in which the logs were opened.
		tv := traceOf(t, a, "base_spark_mt", "k:knock", order...)
		checkLogged(t, at+", knock correction", tv, knockWant)
		if strings.Join(tv.Logged.Lacking, ", ") != "second.csv" || len(tv.Logged.Other) != 0 {
			t.Errorf("%s: logs without the knock correction: %v (other unit: %v); wanted second.csv", at, tv.Logged.Lacking, tv.Logged.Other)
		}
		// The driving of the second log still counts for where the logs
		// ran: 0.5 s more on A.
		if math.Abs(tv.Total-1.5) > 1e-9 {
			t.Errorf("%s: %v s placed on the map, wanted 1.5 s", at, tv.Total)
		}
		oil := traceOf(t, a, "base_spark_mt", "n:Oil pressure", order...)
		checkLogged(t, at+", oil pressure", oil, oilWant)
		if strings.Join(oil.Logged.Other, ", ") != "second.csv (bar)" || len(oil.Logged.Lacking) != 0 || oil.Logged.Units != "psi" {
			t.Errorf("%s: logs with the oil pressure in another unit: %v (lacking: %v), shown in %q; wanted second.csv (bar), in psi", at, oil.Logged.Other, oil.Logged.Lacking, oil.Logged.Units)
		}
		for _, o := range tv.Offer {
			if o.ID == "n:Oil pressure" && o.Logs != 2 || o.ID == "k:knock" && o.Logs != 1 || o.ID == "k:rpm" && o.Logs != 2 {
				t.Errorf("%s: %s is offered as held by %d log(s)", at, o.ID, o.Logs)
			}
		}
	}

	// The second log alone: it is its own unit that counts, and the knock
	// correction, which it does not hold, shows nothing and says so.
	oil := traceOf(t, a, "base_spark_mt", "n:Oil pressure", second)
	checkLogged(t, "the second log alone, oil pressure", oil, map[[2]int]cellWant{A: {mean: 3, min: 3, max: 3, seconds: 0.5, rows: 5}})
	if oil.Logged.Units != "bar" || len(oil.Logged.Other) != 0 {
		t.Errorf("the second log alone: shown in %q, left out %v", oil.Logged.Units, oil.Logged.Other)
	}
	none := traceOf(t, a, "base_spark_mt", "k:knock", second)
	checkLogged(t, "the second log alone, knock correction", none, nil)
	if none.Logged.Name != "Knock correction" || none.Logged.Units != "°" || strings.Join(none.Logged.Lacking, ", ") != "second.csv" || none.Logged.Total != 0 {
		t.Errorf("the second log alone: %q in %q, lacking %v, %v s", none.Logged.Name, none.Logged.Units, none.Logged.Lacking, none.Logged.Total)
	}
}

// What is asked for must be a channel: anything else is refused with a
// message. A map that driving cannot be placed on has no logged view and
// offers none.
func TestTheLoggedViewRefusesWhatIsNotAChannel(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	load, rpm := sparkAxes(t, a)
	a.mustUploadAs("/api/logs", "drive.csv", []byte(handDrive(load, rpm, "psi")))
	for _, bad := range []string{"knock", "k:", "k:nothing", "n:", "x:knock"} {
		code, msg := a.errorOf("GET", "/api/trace?map=base_spark_mt&channel="+url.QueryEscape(bad), nil)
		if code != 422 || !strings.Contains(msg, bad) {
			t.Errorf("channel %q: answer %d %q, wanted a refusal that names it", bad, code, msg)
		}
	}
	// A column no log holds is not an error: the logs may have changed
	// since the page offered it.
	gone := traceOf(t, a, "base_spark_mt", "n:Fuel pressure")
	checkLogged(t, "a column no log holds", gone, nil)
	if strings.Join(gone.Logged.Lacking, ", ") != "drive.csv" {
		t.Errorf("a column no log holds: lacking %v", gone.Logged.Lacking)
	}
	tv := traceOf(t, a, "rev_limit", "k:knock")
	if tv.Note == "" || tv.Logged != nil || len(tv.Offer) != 0 {
		t.Errorf("the rev limit: note %q, logged view %v, %d channel(s) on offer", tv.Note, tv.Logged != nil, len(tv.Offer))
	}
}

// On the demonstration drives, whatever the map and the channel: the rows
// and the time of the cells add up to the rows and the time that count, the
// mean of a cell lies between its lowest and its highest reading, and a cell
// without rows shows nothing.
func TestTheLoggedViewAddsUp(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	for _, mapID := range []string{"base_spark_mt", "maf_scale"} {
		first := traceOf(t, a, mapID, "")
		if len(first.Offer) < 10 {
			t.Fatalf("%s: only %d channel(s) on offer", mapID, len(first.Offer))
		}
		for _, o := range first.Offer {
			tv := traceOf(t, a, mapID, o.ID)
			lv := tv.Logged
			if lv == nil {
				t.Errorf("%s, %s: no logged view", mapID, o.ID)
				continue
			}
			at := fmt.Sprintf("%s, %s (%s)", mapID, o.ID, lv.Name)
			if lv.Name != o.Name || lv.Units != o.Units {
				t.Errorf("%s: offered as %q in %q, shown as %q in %q", at, o.Name, o.Units, lv.Name, lv.Units)
			}
			seconds, rows := 0.0, 0
			for r := range lv.Mean {
				for c := range lv.Mean[r] {
					seconds += lv.Seconds[r][c]
					rows += lv.Rows[r][c]
					mean, lo, hi := lv.Mean[r][c], lv.Min[r][c], lv.Max[r][c]
					if lv.Rows[r][c] == 0 {
						if mean != nil || lo != nil || hi != nil || lv.Seconds[r][c] != 0 {
							t.Errorf("%s: cell (%d, %d) has no row and shows %s, %s, %s", at, r, c, shown(mean), shown(lo), shown(hi))
						}
						continue
					}
					if mean == nil || lo == nil || hi == nil || *lo > *mean || *mean > *hi {
						t.Errorf("%s: cell (%d, %d) shows mean %s, lowest %s, highest %s", at, r, c, shown(mean), shown(lo), shown(hi))
					}
				}
			}
			if math.Abs(seconds-lv.Total) > 1e-6*math.Max(1, lv.Total) {
				t.Errorf("%s: the cells hold %v s, the total says %v s", at, seconds, lv.Total)
			}
			if rows == 0 || lv.Total <= 0 {
				t.Errorf("%s: %d row(s), %v s", at, rows, lv.Total)
			}
			if lv.Total+lv.Without > tv.Total*(1+1e-9) {
				t.Errorf("%s: %v s with a reading and %v s without, of %v s placed on the map", at, lv.Total, lv.Without, tv.Total)
			}
		}
	}
}

// A request names the logs it is about by their numbers. A log that is named
// twice used to count twice: an analysis took the same drive for two drives,
// so that half the driving was enough evidence for a suggestion, and the
// shading of a map showed twice the time. The page names no log twice, but
// the program does not rely on that: each log counts once, and the order of
// the list does not matter.
func TestALogNamedTwiceInARequestCountsOnce(t *testing.T) {
	a := newApp(t)
	var st testState
	a.must("POST", "/api/demo", nil, &st)
	if len(st.Logs) < 2 {
		t.Fatalf("the demonstration opens %d log(s)", len(st.Logs))
	}
	one, two := st.Logs[0].ID, st.Logs[1].ID
	for _, module := range []string{"maf", "knock", "fuel", "boost"} {
		run := func(logs ...int) (proposal string, from int) {
			var ans struct {
				View struct {
					Proposal json.RawMessage   `json:"proposal"`
					From     []json.RawMessage `json:"from"`
				} `json:"view"`
			}
			a.must("POST", "/api/autotune/run", map[string]any{"module": module, "logs": logs}, &ans)
			return string(ans.View.Proposal), len(ans.View.From)
		}
		once, n := run(one)
		twice, m := run(one, one)
		if once != twice || n != 1 || m != 1 {
			t.Errorf("%s: a log named twice gives another result than the log named once (worked out from %d and %d log(s))\n  once:  %.300s\n  twice: %.300s", module, n, m, once, twice)
		}
		both, n := run(one, two)
		turned, m := run(two, one, two)
		if both != turned || n != 2 || m != 2 {
			t.Errorf("%s: two logs named in another order, one of them twice, give another result (worked out from %d and %d log(s))\n  in order: %.300s\n  turned:   %.300s", module, n, m, both, turned)
		}
		if once == both {
			t.Errorf("%s: the second log changes nothing in the result; the comparison above proves nothing", module)
		}
	}
	single := traceOf(t, a, "base_spark_mt", "k:knock", one)
	double := traceOf(t, a, "base_spark_mt", "k:knock", one, one)
	if single.Total <= 0 || double.Total != single.Total || double.Logged.Total != single.Logged.Total {
		t.Errorf("driving placed on the map: %v s for a log named once, %v s for the same log named twice (with a knock reading: %v s and %v s)", single.Total, double.Total, single.Logged.Total, double.Logged.Total)
	}
	if code, msg := a.errorOf("GET", fmt.Sprintf("/api/trace?map=base_spark_mt&logs=%d,%d", one, 9999), nil); code != 404 || !strings.Contains(msg, "9999") {
		t.Errorf("a log that is not open: %d %q", code, msg)
	}
}
