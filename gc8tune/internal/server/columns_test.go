package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/sim"
	"gc8tune/internal/ssm"
)

// The owner can say what a column of a log is. These tests are about what
// the server does with such a setting: which logs it reads again, what
// becomes of results that were worked out before, where the setting is kept,
// and what it refuses.

// columnsAnswer is what the program answers when a column is set, and (the
// columns part alone) when the settings are asked for.
type columnsAnswer struct {
	Columns struct {
		Channels []struct{ Key, Name, Units string }
		ByHand   []columnSetting
		Note     string
	}
	Reread []string
	Failed []string
	Error  string
}

func (r resultApp) setColumn(column, as string) columnsAnswer {
	r.t.Helper()
	var ans columnsAnswer
	r.must("POST", "/api/columns", map[string]any{"column": column, "as": as}, &ans)
	return ans
}

func (r resultApp) settings() (byHand []columnSetting, note string) {
	r.t.Helper()
	var v struct {
		ByHand []columnSetting
		Note   string
	}
	r.must("GET", "/api/columns", nil, &v)
	return v.ByHand, v.Note
}

// column returns what the program says about the column of that name in an
// open log.
func (r resultApp) column(id int, name string) (c chanData, fixed string) {
	r.t.Helper()
	var ld logData
	r.must("GET", "/api/log?id="+itoa(id), nil, &ld)
	for _, d := range ld.Data {
		if d.Column == name {
			return d, ld.Fixed
		}
	}
	r.t.Fatalf("log %d has no column %q", id, name)
	return chanData{}, ""
}

func (r resultApp) added(id int) time.Time {
	r.t.Helper()
	for _, l := range r.state().Logs {
		if l.ID == id {
			return l.Added
		}
	}
	r.t.Fatalf("log %d is not open", id)
	return time.Time{}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

// renamed is a drive whose coolant temperature stands in a column of a name
// the program does not know.
func renamed(t *testing.T, l *logdata.Log) string {
	t.Helper()
	whole, _ := csvOf(t, l, 1)
	const known = "Coolant temperature (°C)"
	if strings.Count(whole, known) != 1 {
		t.Fatalf("the drive has no column %q to rename", known)
	}
	return strings.Replace(whole, known, "Kuehlwasser (C)", 1)
}

// A column set by hand is read that way in every open log that holds a
// column of that name, and in no other. The logs are read again from the
// bytes they were opened from. A result that was worked out from such a log
// before is marked and its suggestions are no longer accepted; a result made
// from another log stands.
func TestAColumnSetByHandIsReadInTheOpenLogsThatHoldIt(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	cal := a.sv.s.current.Cal
	// The first analysis needs measured warm coolant before a raw auxiliary
	// column is remapped. The simulator reports the same sensor in both columns.
	drive := sim.NewEngine(cal, offAirflow(), 3).Drive("a", sim.MixedDrive(2))
	drive.Add(&logdata.Channel{Name: "Kuehlwasser", Units: "C", Data: drive.Get(logdata.ECT)})
	whole, _ := csvOf(t, drive, 1)
	a.mustUploadAs("/api/logs", "a.csv", []byte(whole))
	other, _ := csvOf(t, sim.NewEngine(cal, offAirflow(), 4).Drive("b", sim.MixedDrive(2)), 1)
	a.mustUploadAs("/api/logs", "b.csv", []byte(other))
	idA, _, _ := a.log("a.csv")
	idB, _, _ := a.log("b.csv")

	if c, fixed := a.column(idA, "Kuehlwasser"); c.Key != "" || c.ByHand || c.SrcUnits != "C" || fixed != "" {
		t.Fatalf("before anything is set: %+v, fixed %q", c.chanInfo, fixed)
	}
	if byHand, note := a.settings(); len(byHand) != 0 || note != "" {
		t.Fatalf("settings at the start: %v, %q", byHand, note)
	}
	maf := a.run("maf", idA)
	knock := a.run("knock", idB)
	if maf.View.Pending < 5 {
		t.Fatalf("the airflow analysis suggests %d cell(s); the test needs suggestions", maf.View.Pending)
	}
	addedA, addedB := a.added(idA), a.added(idB)

	ans := a.setColumn("Kuehlwasser", logdata.ECT)
	if !reflect.DeepEqual(ans.Reread, []string{"a.csv"}) || len(ans.Failed) != 0 {
		t.Errorf("read again: %v, failed: %v; want a.csv alone", ans.Reread, ans.Failed)
	}
	if want := []columnSetting{{Column: "Kuehlwasser", As: logdata.ECT}}; !reflect.DeepEqual(ans.Columns.ByHand, want) {
		t.Errorf("the settings after one was made: %v", ans.Columns.ByHand)
	}
	if len(ans.Columns.Channels) != len(logdata.Known) {
		t.Errorf("%d channels are offered, the program knows %d", len(ans.Columns.Channels), len(logdata.Known))
	}
	c, _ := a.column(idA, "Kuehlwasser")
	if c.Key != logdata.ECT || !c.ByHand || c.Units != "°C" || !strings.Contains(c.Note, "set by hand") {
		t.Errorf("the column after it was set: %+v", c.chanInfo)
	}
	if !a.added(idA).After(addedA) {
		t.Errorf("a.csv was read again but does not say so (the pages go by the time it was opened)")
	}
	if !a.added(idB).Equal(addedB) {
		t.Errorf("b.csv holds no such column and was read again")
	}

	// The result made from a.csv is marked, and says why.
	got := a.result("maf")
	want := "a.csv was read again after this result was worked out, because what one of its columns is was set by hand. The result was worked out from the log as it was before, not as it is now, so its suggestions are no longer accepted. Run the analysis again."
	if got.View.Outdated != want {
		t.Errorf("the result made from a.csv says\n  %q\nwant\n  %q", got.View.Outdated, want)
	}
	if !strings.HasSuffix(got.from(), "read again)") {
		t.Errorf("the result lists its log as %q", got.from())
	}
	a.refused("after a column of a.csv was set", "maf", "a.csv")
	if k := a.result("knock"); k.View.Outdated != "" {
		t.Errorf("the result made from b.csv is marked: %q", k.View.Outdated)
	}
	if code, ans := a.accept("knock", knock); code != 200 {
		t.Errorf("the suggestions of the result made from b.csv were refused (%d): %s", code, ans.Error)
	}

	// The same setting again changes nothing: no log is read again.
	addedA = a.added(idA)
	if ans := a.setColumn("Kuehlwasser", logdata.ECT); len(ans.Reread) != 0 || !a.added(idA).Equal(addedA) {
		t.Errorf("the same setting again read %v again", ans.Reread)
	}
	// The name goes by its letters and digits: another spelling is the same column.
	if ans := a.setColumn("  KUEHL-wasser ", logdata.ECT); len(ans.Reread) != 0 || len(ans.Columns.ByHand) != 1 {
		t.Errorf("the same column in another spelling: read again %v, settings %v", ans.Reread, ans.Columns.ByHand)
	}

	// Not used, and automatic again.
	if ans := a.setColumn("Kuehlwasser", "-"); !reflect.DeepEqual(ans.Reread, []string{"a.csv"}) {
		t.Errorf("set to not used: read again %v", ans.Reread)
	}
	if c, _ := a.column(idA, "Kuehlwasser"); c.Key != "" || !c.ByHand {
		t.Errorf("the column set to not used: %+v", c.chanInfo)
	}
	ans = a.setColumn("Kuehlwasser", "")
	if !reflect.DeepEqual(ans.Reread, []string{"a.csv"}) || len(ans.Columns.ByHand) != 0 {
		t.Errorf("set back to automatic: read again %v, settings %v", ans.Reread, ans.Columns.ByHand)
	}
	if c, _ := a.column(idA, "Kuehlwasser"); c.Key != "" || c.ByHand {
		t.Errorf("the column back on automatic: %+v", c.chanInfo)
	}
	// Automatic for a column that is on automatic: nothing happens.
	if ans := a.setColumn("Kuehlwasser", ""); len(ans.Reread) != 0 {
		t.Errorf("automatic twice read %v again", ans.Reread)
	}
}

// A result made from two logs, one read again because its file grew in the
// log folder and one because a column was set, names each with its reason.
func TestAResultSaysWhyEachOfItsLogsWasReadAgain(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.folder = filepath.Join(a.dir, "vendor-logs")
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	cal := a.sv.s.current.Cal
	whole, half := csvOf(t, sim.NewEngine(cal, offAirflow(), 5).Drive("grows", sim.MixedDrive(2)), 0.5)
	appear(t, a.folder, "grows.csv", half)
	grows, short := a.opened("grows.csv", 0)
	a.mustUploadAs("/api/logs", "a.csv", []byte(renamed(t, sim.NewEngine(cal, offAirflow(), 3).Drive("a", sim.MixedDrive(2)))))
	idA, _, _ := a.log("a.csv")
	a.run("maf", grows, idA)

	a.setColumn("Kuehlwasser", logdata.ECT)
	appear(t, a.folder, "grows.csv", whole)
	a.opened("grows.csv", short)
	want := "grows.csv was read again from the log folder after this result was worked out. a.csv was read again after this result was worked out, because what one of its columns is was set by hand. The result was worked out from the logs as they were before, not as they are now, so its suggestions are no longer accepted. Run the analysis again."
	if got := a.result("maf").View.Outdated; got != want {
		t.Errorf("the result says\n  %q\nwant\n  %q", got, want)
	}
	a.refused("after both logs were read again", "maf", "grows.csv", "a.csv")

	// The file in the folder holds the column as well by now? It does not:
	// a log is named once, with the reason it was first read again for.
	a.setColumn("Kuehlwasser", "-")
	if got := a.result("maf").View.Outdated; got != want {
		t.Errorf("after a.csv was read a second time the result says\n  %q\nwant\n  %q", got, want)
	}
}

// A log from the log folder that was read again because its file grew is
// read, when a column of it is set, from the file as it was read last: the
// bytes that are kept are those of the last reading, not of the first.
func TestALogReadAgainForAColumnIsTheFileAsItWasLastRead(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.folder = filepath.Join(a.dir, "vendor-logs")
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	whole := renamed(t, sim.NewEngine(a.sv.s.current.Cal, offAirflow(), 5).Drive("grows", sim.MixedDrive(2)))
	lines := strings.SplitAfter(whole, "\n")
	appear(t, a.folder, "grows.csv", strings.Join(lines[:len(lines)/2], ""))
	id, short := a.opened("grows.csv", 0)
	appear(t, a.folder, "grows.csv", whole)
	_, long := a.opened("grows.csv", short)
	if ans := a.setColumn("Kuehlwasser", logdata.ECT); !reflect.DeepEqual(ans.Reread, []string{"grows.csv"}) {
		t.Fatalf("read again: %v", ans.Reread)
	}
	if _, n, _ := a.log("grows.csv"); n != long {
		t.Errorf("after a column was set the log holds %d samples; the file as it was read last holds %d (and held %d at first)", n, long, short)
	}
	if c, _ := a.column(id, "Kuehlwasser"); c.Key != logdata.ECT {
		t.Errorf("the column after it was set: %+v", c.chanInfo)
	}
}

// The settings are kept in the data folder and hold for the logs opened
// later: by hand, from the log folder, and after the program was started
// again.
func TestColumnSettingsAreKeptAndUsedForLogsOpenedLater(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.folder = filepath.Join(a.dir, "vendor-logs")
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	// The folder is watched from the start: only a file that is written
	// after that is opened by itself.
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	cal := a.sv.s.current.Cal
	drive := renamed(t, sim.NewEngine(cal, offAirflow(), 3).Drive("a", sim.MixedDrive(1)))

	// Set before any log is open: nothing to read again.
	if ans := a.setColumn("Kuehlwasser", logdata.ECT); len(ans.Reread) != 0 {
		t.Fatalf("no log is open, yet %v was read again", ans.Reread)
	}
	file := filepath.Join(a.sv.cfg.DataDir, columnsFile)
	kept, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("the setting was not written to the data folder: %v", err)
	}
	var disk columnsOnDisk
	if err := json.Unmarshal(kept, &disk); err != nil || !reflect.DeepEqual(disk.Columns, []columnSetting{{Column: "Kuehlwasser", As: logdata.ECT}}) {
		t.Fatalf("%s holds %s (%v)", columnsFile, kept, err)
	}

	a.mustUploadAs("/api/logs", "a.csv", []byte(drive))
	id, _, _ := a.log("a.csv")
	if c, _ := a.column(id, "Kuehlwasser"); c.Key != logdata.ECT || !c.ByHand {
		t.Errorf("a log opened by hand after the setting was made: %+v", c.chanInfo)
	}
	appear(t, a.folder, "folder.csv", drive)
	fid, _ := a.opened("folder.csv", 0)
	if c, _ := a.column(fid, "Kuehlwasser"); c.Key != logdata.ECT || !c.ByHand {
		t.Errorf("a log opened from the log folder after the setting was made: %+v", c.chanInfo)
	}
	// A file of the folder that is opened from its list.
	a.must("POST", "/api/logs/remove", map[string]any{"id": fid}, nil)
	a.must("POST", "/api/watch/import", map[string]any{"name": "folder.csv"}, nil)
	fid, _, _ = a.log("folder.csv")
	if c, _ := a.column(fid, "Kuehlwasser"); c.Key != logdata.ECT || !c.ByHand {
		t.Errorf("a log opened from the list of the log folder after the setting was made: %+v", c.chanInfo)
	}
	// Both are read again when the setting changes.
	if ans := a.setColumn("Kuehlwasser", "-"); !reflect.DeepEqual(ans.Reread, []string{"a.csv", "folder.csv"}) {
		t.Errorf("read again: %v, want both logs in the order they were opened", ans.Reread)
	}
	a.setColumn("Kuehlwasser", logdata.ECT)

	// The program started again on the same data folder.
	b := resultApp{app: newAppWith(t, func(c *Config) { c.DataDir = a.sv.cfg.DataDir })}
	if byHand, note := b.settings(); !reflect.DeepEqual(byHand, []columnSetting{{Column: "Kuehlwasser", As: logdata.ECT}}) || note != "" {
		t.Fatalf("after a new start the settings are %v (%q)", byHand, note)
	}
	b.must("POST", "/api/tune?slot=current", plainTune(), nil)
	b.mustUploadAs("/api/logs", "a.csv", []byte(drive))
	id, _, _ = b.log("a.csv")
	if c, _ := b.column(id, "Kuehlwasser"); c.Key != logdata.ECT || !c.ByHand {
		t.Errorf("after a new start the column is read as %+v", c.chanInfo)
	}

	// Back to automatic: the file holds no setting any more.
	b.setColumn("Kuehlwasser", "")
	kept, _ = os.ReadFile(file)
	if err := json.Unmarshal(kept, &disk); err != nil || len(disk.Columns) != 0 {
		t.Errorf("after the last setting was taken back %s holds %s (%v)", columnsFile, kept, err)
	}
}

// A file of settings that cannot be read, or cannot be written, is said so:
// the settings then hold until the program ends, and the owner is told.
func TestColumnSettingsThatCannotBeKeptAreSaidSo(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, columnsFile)
	if err := os.WriteFile(file, []byte("not what the program wrote"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := resultApp{app: newAppWith(t, func(c *Config) { c.DataDir = dir })}
	byHand, note := a.settings()
	if len(byHand) != 0 || !strings.Contains(note, "could not be read") || !strings.Contains(note, columnsFile) {
		t.Errorf("with a file that holds something else: settings %v, note %q", byHand, note)
	}
	// A setting writes the file anew, and the note is gone.
	if ans := a.setColumn("Kuehlwasser", logdata.ECT); ans.Columns.Note != "" {
		t.Errorf("after a setting was written: %q", ans.Columns.Note)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "Kuehlwasser") {
		t.Errorf("the file was not written anew: %s", data)
	}

	// The file is in the way as a folder: it can be neither read nor replaced.
	dir = t.TempDir()
	file = filepath.Join(dir, columnsFile)
	if err := os.MkdirAll(filepath.Join(file, "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := resultApp{app: newAppWith(t, func(c *Config) { c.DataDir = dir })}
	if _, note := b.settings(); !strings.Contains(note, "could not be read") {
		t.Errorf("with a folder in the place of the file: %q", note)
	}
	ans := b.setColumn("Kuehlwasser", logdata.ECT)
	if !strings.Contains(ans.Columns.Note, "could not be written") || !strings.Contains(ans.Columns.Note, "until the program ends") {
		t.Errorf("a setting that could not be written: %q", ans.Columns.Note)
	}
	if byHand, _ := b.settings(); len(byHand) != 1 {
		t.Errorf("the setting that could not be written does not hold in the running program: %v", byHand)
	}
	// No file is left lying about in the data folder.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("%s was left in the data folder", e.Name())
		}
	}
}

// What a column cannot be set to.
func TestWhatAColumnCannotBeSetTo(t *testing.T) {
	a := resultApp{app: newApp(t)}
	for _, tc := range []struct {
		column, as string
		code       int
		says       string
	}{
		{"Kuehlwasser", "coolant", 400, `"coolant" is not a channel`},
		{"Kuehlwasser", "Coolant temperature", 400, "is not a channel"},
		{"温度", logdata.ECT, 400, "holds no letter or digit"},
		{"   ", logdata.ECT, 400, "holds no letter or digit"},
		{strings.Repeat("a", 201), logdata.ECT, 400, "holds no letter or digit"},
	} {
		code, msg := a.errorOf("POST", "/api/columns", map[string]any{"column": tc.column, "as": tc.as})
		if code != tc.code || !strings.Contains(msg, tc.says) {
			t.Errorf("column %q as %q: %d %q, want %d and %q", tc.column, tc.as, code, msg, tc.code, tc.says)
		}
	}
	if byHand, _ := a.settings(); len(byHand) != 0 {
		t.Errorf("a refused setting was kept: %v", byHand)
	}

	// No more settings than the program keeps.
	saved := maxColumnSettings
	maxColumnSettings = 2
	t.Cleanup(func() { maxColumnSettings = saved })
	a.setColumn("one", logdata.ECT)
	a.setColumn("two", logdata.IAT)
	code, msg := a.errorOf("POST", "/api/columns", map[string]any{"column": "three", "as": logdata.RPM})
	if code != 422 || !strings.Contains(msg, "2 columns are set by hand already") {
		t.Errorf("a third setting where two are kept: %d %q", code, msg)
	}
	// One that is kept can still be changed, and taking one back makes room.
	if ans := a.setColumn("two", "-"); len(ans.Columns.ByHand) != 2 {
		t.Errorf("changing a setting at the bound: %v", ans.Columns.ByHand)
	}
	a.setColumn("one", "")
	if ans := a.setColumn("three", logdata.RPM); len(ans.Columns.ByHand) != 2 {
		t.Errorf("after one was taken back: %v", ans.Columns.ByHand)
	}
}

// The logs the program made itself are read as it wrote them: a setting does
// not change them, they are not read again, and they say so.
func TestALogTheProgramMadeItselfIsNotChangedByASetting(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.must("POST", "/api/demo", nil, nil)
	logs := a.state().Logs
	if len(logs) == 0 {
		t.Fatal("the demonstration opened no log")
	}
	id := logs[0].ID
	var ld logData
	a.must("GET", "/api/log?id="+itoa(id), nil, &ld)
	if !strings.Contains(ld.Fixed, "made by the program itself") {
		t.Errorf("a demonstration drive does not say that its columns are fixed: %q", ld.Fixed)
	}
	name := ""
	for _, d := range ld.Data {
		if d.Key == logdata.ECT {
			name = d.Column
		}
	}
	if name == "" {
		t.Fatal("the demonstration drive has no coolant temperature")
	}
	before := a.added(id)
	if ans := a.setColumn(name, "-"); len(ans.Reread) != 0 || len(ans.Failed) != 0 {
		t.Errorf("a demonstration drive was read again: %v (failed: %v)", ans.Reread, ans.Failed)
	}
	if c, _ := a.column(id, name); c.Key != logdata.ECT || c.ByHand || !a.added(id).Equal(before) {
		t.Errorf("the column of the demonstration drive after the setting: %+v", c.chanInfo)
	}
	// The same file opened by hand is a file like any other: the setting holds.
	whole, _ := csvOf(t, a.sv.s.logs[0].Log, 1)
	a.mustUploadAs("/api/logs", "copy.csv", []byte(whole))
	cid, _, _ := a.log("copy.csv")
	if c, fixed := a.column(cid, name); c.Key != "" || !c.ByHand || fixed != "" {
		t.Errorf("the same drive opened from a file: %+v, fixed %q", c.chanInfo, fixed)
	}

	// A recording of the live link.
	k, _ := ssm.ParamByID("knock")
	entry, _, _, err := a.sv.endRecording(&recording{start: time.Now(), t: []float64{0, 0.25, 0.5}, params: []ssm.Param{k}, cols: [][]float64{{0, -1, -1}}})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Raw != nil || fixedColumns(entry) == "" {
		t.Errorf("a recording of the live link can have its columns set by hand")
	}
}

// A file is read without the lock, which can take a while. A column that is
// set in the meantime is not lost: the log is read once more before it is
// opened.
func TestAColumnSetWhileAFileIsReadIsApplied(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	drive := []byte(renamed(t, sim.NewEngine(a.sv.s.current.Cal, offAirflow(), 3).Drive("a", sim.MixedDrive(1))))

	// The upload read the file with the settings as they were ...
	columns, rev := a.sv.mappingNow()
	l, err := readNamedLog("a.csv", drive, columns, nil)
	if err != nil {
		t.Fatal(err)
	}
	// ... nothing was set meanwhile: the log is used as it was read.
	a.sv.mu.Lock()
	same, err := a.sv.asSetNow("a.csv", drive, l, rev)
	a.sv.mu.Unlock()
	if err != nil || same != l {
		t.Fatalf("without a change the log was read again (%v)", err)
	}
	// ... a column was set meanwhile: it is read once more.
	a.setColumn("Kuehlwasser", logdata.ECT)
	a.sv.mu.Lock()
	again, err := a.sv.asSetNow("a.csv", drive, l, rev)
	a.sv.mu.Unlock()
	if err != nil || again == l || !again.Has(logdata.ECT) || l.Has(logdata.ECT) {
		t.Errorf("a column set while the file was read is not in the log that is opened (%v)", err)
	}
}
