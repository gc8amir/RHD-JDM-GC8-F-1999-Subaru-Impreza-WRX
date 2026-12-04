package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gc8tune/internal/autotune"
	"gc8tune/internal/grid"
	"gc8tune/internal/tune"
)

// Checklist is what has to happen between writing a draft and driving on it.
// It is shown after writing and repeated in the change report.
var Checklist = []string{
	"Open the draft in projectLAMBDA and read its log window. A line saying that a map could not be read and that factory values are used instead, or that a cell holds an invalid value, means the program rejected what this file holds there: do not put that tune in the car.",
	"In projectLAMBDA, save the tune under a new name and run the round-trip check here with that file. It should come back with every cell identical; a difference shows a value the program rounded, limited or replaced.",
	"Look at each changed map in projectLAMBDA and compare a few cells with the change report.",
	"Keep the previous tune file, so that going back is a matter of writing it again.",
	"On the first drive, log and watch knock correction, the ignition advance multiplier, fuel trims and boost before using full throttle.",
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._()\-]{0,119}$`)

// Windows treats these names as devices whatever extension follows, so a
// file of that name would be written to the console or a port.
var deviceName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)

// reservedName reports whether Windows would take name for a device.
func reservedName(name string) bool {
	stem := name
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	return deviceName.MatchString(strings.TrimSpace(stem))
}

// usableName reports whether name is a plain file name that means the same
// file on every system this program runs on.
func usableName(name string) bool {
	if !safeName.MatchString(name) || strings.Contains(name, "..") {
		return false
	}
	return !reservedName(name)
}

type writeRequest struct {
	Name     string  `json:"name"`
	Note     string  `json:"note"`
	Comments *string `json:"comments"` // replaces the tune's comment text when set
	Ack      bool    `json:"ack"`      // the user has read the warnings
	AckKey   string  `json:"ackKey"`   // which warnings: the key the checks gave out with them
}

// ackKey names the serious findings of a list. A confirmation counts only
// for the warnings it was given for: the page sends back the key it got
// with the checks, and a draft whose serious warnings have changed since
// has another key.
func ackKey(findings []autotune.Finding) string {
	h := sha256.New()
	n := 0
	for _, f := range findings {
		if f.Severity != autotune.Danger {
			continue
		}
		n++
		fmt.Fprintf(h, "%s\x00%s\x00%s\n", f.Title, f.MapID, f.Detail)
	}
	if n == 0 {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

type writeResult struct {
	Draft     writtenDraft       `json:"draft"`
	Index     int                `json:"index"`
	Verified  []string           `json:"verified"`
	Checklist []string           `json:"checklist"`
	Findings  []autotune.Finding `json:"findings"`
}

func defaultDraftName(current string, now time.Time) string {
	base := strings.TrimSuffix(filepath.Base(current), filepath.Ext(current))
	clean := make([]rune, 0, len(base))
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == ' ', r == '(', r == ')':
			clean = append(clean, r)
		default:
			clean = append(clean, '_')
		}
	}
	base = strings.Trim(string(clean), " ._")
	if base == "" {
		base = "tune"
	}
	if len(base) > 60 {
		base = base[:60]
	}
	return fmt.Sprintf("%s_draft_%s.tune", base, now.Format("20060102-150405"))
}

// changeKey identifies one cell change for set comparison.
func changeKey(c tune.Change) string {
	return fmt.Sprintf("%s|%d|%d|%s|%s", c.MapID, c.Row, c.Col, c.Old, c.New)
}

// verifyWritten proves that the file on disk is the current tune with
// exactly the intended cells changed and nothing else touched.
func verifyWritten(current, draft *tune.File, path string, commentsEdited bool) ([]string, error) {
	onDisk, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the draft could not be read back: %w", err)
	}
	if !bytes.Equal(onDisk, draft.Bytes()) {
		return nil, errors.New("the bytes on disk differ from the draft that was written")
	}
	back, err := tune.Parse(onDisk)
	if err != nil {
		return nil, fmt.Errorf("the draft does not read back as a valid tune: %w", err)
	}
	var ok []string
	ok = append(ok, "The file on disk is byte for byte the draft that was built.")
	cells, structural := tune.Diff(current, back)
	if len(structural) > 0 {
		return nil, fmt.Errorf("the draft differs from the current tune in structure: %s", strings.Join(structural, "; "))
	}
	want, _ := tune.Diff(current, draft)
	if len(cells) != len(want) {
		return nil, fmt.Errorf("the file holds %d changed cells, %d were intended", len(cells), len(want))
	}
	wantSet := map[string]bool{}
	for _, c := range want {
		wantSet[changeKey(c)] = true
	}
	for _, c := range cells {
		if !wantSet[changeKey(c)] {
			return nil, fmt.Errorf("the file holds a change that was not intended: %s row %d column %d", c.MapID, c.Row+1, c.Col+1)
		}
	}
	ok = append(ok, fmt.Sprintf("Read back and compared with the current tune: exactly the %d intended cells differ.", len(cells)))
	if len(current.Maps) != len(back.Maps) {
		return nil, errors.New("the number of maps changed")
	}
	for i := range current.Maps {
		if current.Maps[i].ID != back.Maps[i].ID || current.Maps[i].Units != back.Maps[i].Units ||
			current.Maps[i].Rows() != back.Maps[i].Rows() || current.Maps[i].Cols() != back.Maps[i].Cols() {
			return nil, fmt.Errorf("map %d changed its id, units or size", i+1)
		}
	}
	ok = append(ok, fmt.Sprintf("All %d maps are present in the original order with their original sizes and units.", len(back.Maps)))
	for _, k := range []string{".cal_id", ".car_id", ".rom_id", ".version"} {
		if current.Field(k) != back.Field(k) {
			return nil, fmt.Errorf("the field %s changed", k)
		}
	}
	ck, bk := current.MetaKeys(), back.MetaKeys()
	if strings.Join(ck, "\x00") != strings.Join(bk, "\x00") {
		return nil, errors.New("the set of description fields changed")
	}
	for _, k := range ck {
		if k == "Comments" && commentsEdited {
			continue
		}
		if current.Meta(k) != back.Meta(k) {
			return nil, fmt.Errorf("the description field %q changed", k)
		}
	}
	if commentsEdited {
		ok = append(ok, "Calibration, car, firmware and program version fields are unchanged; of the description fields only the comment text was replaced, as asked.")
	} else {
		ok = append(ok, "Calibration, car, firmware, program version and description fields are unchanged.")
	}
	return ok, nil
}

// writeDraft writes the draft as a new file next to a report of what
// changed. It never replaces a file.
func (sv *Server) writeDraft(req writeRequest) (*writeResult, error) {
	s := sv.s
	if s.current == nil {
		return nil, errors.New("no tune is open")
	}
	if s.current.Demo || isDemo(s.draft) {
		return nil, errors.New("this is the built-in demonstration tune. It is made-up data for trying the program and is never written as a tune file")
	}
	changes := s.netChanges()
	if len(changes) == 0 {
		return nil, errors.New("the draft is identical to the current tune; there is nothing to write")
	}
	// Axis breakpoints out of order are never written when the current
	// tune has them in order: no confirmation makes such a file usable.
	for _, m := range s.draft.Maps {
		d := defSet.Describe(m)
		if !d.IsAxis || m.Rows() != 1 || grid.Monotonic(m.Values()[0]) != 0 {
			continue
		}
		if cm := s.current.File.Map(m.ID); cm != nil && cm.Rows() == 1 && grid.Monotonic(cm.Values()[0]) != 0 {
			return nil, fmt.Errorf("the breakpoints of %q are out of order in the draft. Put them in order, or revert that axis, before writing", d.Name)
		}
	}
	findings := autotune.LintDraft(s.cal(), s.current.Cal, s.refCal())
	if key := ackKey(findings); key != "" {
		if !req.Ack {
			return nil, errors.New("the checks list at least one serious warning. Read the warnings and confirm before writing")
		}
		if req.AckKey != key {
			return nil, errors.New("the serious warnings are not the ones that were confirmed: the draft or the reference has changed since. Read the checks again and confirm before writing")
		}
	}
	now := time.Now()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = defaultDraftName(s.current.Name, now)
	}
	if !strings.HasSuffix(strings.ToLower(name), ".tune") {
		name += ".tune"
	}
	if !usableName(name) {
		return nil, errors.New("use a plain file name: letters, digits, spaces, dots, dashes, underscores and brackets, and not a name Windows keeps for a device (CON, NUL, COM1 and the like)")
	}
	dir := filepath.Join(sv.cfg.DataDir, "drafts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, name)
	if _, err := os.Lstat(path); err == nil {
		return nil, fmt.Errorf("%s already exists. Drafts are never overwritten; choose another name", name)
	}
	// The change report goes beside the draft under the same name. It must
	// not replace a file either, for example the report of an earlier draft
	// whose tune file was moved elsewhere.
	reportPath := strings.TrimSuffix(path, filepath.Ext(path)) + ".changes.md"
	if _, err := os.Lstat(reportPath); err == nil {
		return nil, fmt.Errorf("%s already exists in the drafts folder, and the change report of this draft would take that name. Nothing is overwritten; choose another name", filepath.Base(reportPath))
	}
	out := s.draft.Clone()
	commentsEdited := false
	if req.Comments != nil && *req.Comments != s.current.File.Meta("Comments") {
		if err := out.SetMeta("Comments", *req.Comments); err != nil {
			return nil, err
		}
		commentsEdited = true
	}
	if err := out.WriteNew(path); err != nil {
		return nil, err
	}
	// A fault inside the comparison counts as a failed comparison: the file
	// must not stay under its name unless every check has passed.
	verified, err := func() (v []string, err error) {
		defer func() {
			if p := recover(); p != nil {
				v, err = nil, fmt.Errorf("the comparison itself failed (%v)", p)
			}
		}()
		return verifyWritten(s.current.File, out, path, commentsEdited)
	}()
	if err != nil {
		// Leave nothing behind that could be mistaken for a good draft.
		bad := path + ".REJECTED"
		if os.Rename(path, bad) != nil {
			os.Remove(path)
		}
		return nil, fmt.Errorf("the written file failed verification and was set aside: %w", err)
	}
	data := out.Bytes()
	wd := writtenDraft{Path: path, SHA: sha(data), Time: now, Cells: len(changes), data: data}
	wd.Report = reportPath
	report := s.changeReport(name, wd, req.Note, verified, findings, commentsEdited)
	if err := writeNewFile(wd.Report, []byte(report)); err != nil {
		wd.Report = ""
	}
	s.written = append(s.written, wd)
	return &writeResult{Draft: wd, Index: len(s.written) - 1, Verified: verified, Checklist: Checklist, Findings: findings}, nil
}

// writeNewFile creates a file and fails if the name is taken.
func writeNewFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

func mdEscape(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\r", "")
	return strings.ReplaceAll(s, "\n", " ")
}

// changeReport is the human-readable record kept beside a draft.
func (s *session) changeReport(name string, wd writtenDraft, note string, verified []string, findings []autotune.Finding, commentsEdited bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Draft tune: %s\n\n", name)
	fmt.Fprintf(&b, "Written %s by gc8tune. This file records what the draft changes and what was checked. It is not a substitute for looking at the tune in projectLAMBDA before it goes in the car.\n\n", wd.Time.Format("2006-01-02 15:04:05 -0700"))
	if strings.TrimSpace(note) != "" {
		fmt.Fprintf(&b, "**Note:** %s\n\n", mdEscape(note))
	}
	b.WriteString("| | File | SHA-256 |\n|---|---|---|\n")
	fmt.Fprintf(&b, "| Starting point (current tune) | %s | `%s` |\n", mdEscape(s.current.Name), s.current.SHA)
	if s.reference != nil {
		fmt.Fprintf(&b, "| Reference | %s | `%s` |\n", mdEscape(s.reference.Name), s.reference.SHA)
	}
	fmt.Fprintf(&b, "| Draft | %s | `%s` |\n\n", mdEscape(name), wd.SHA)
	fmt.Fprintf(&b, "Calibration %s, car `%s`, firmware `%s`, saved by program version %s.\n\n", s.draft.CalID(), s.draft.CarID(), s.draft.RomID(), s.draft.Version())

	maps := s.diffMaps(s.current.File, s.draft)
	total := 0
	for _, m := range maps {
		total += len(m.Cells)
	}
	fmt.Fprintf(&b, "## What changed: %d cells in %d maps\n\n", total, len(maps))
	b.WriteString("| Map | Cells changed | Smallest change | Largest change |\n|---|---|---|---|\n")
	for _, m := range maps {
		fmt.Fprintf(&b, "| %s (`%s`) | %d of %d | %+.3g %s | %+.3g %s |\n", mdEscape(m.Name), m.ID, len(m.Cells), m.Size, m.Min, m.Units, m.Max, m.Units)
	}
	b.WriteString("\n")
	if commentsEdited {
		b.WriteString("The comment text of the tune was replaced as well.\n\n")
	}
	for _, m := range maps {
		fmt.Fprintf(&b, "### %s (`%s`)\n\n", mdEscape(m.Name), m.ID)
		b.WriteString("| Row | Column | Current | Draft | Change |\n|---|---|---|---|---|\n")
		const limit = 300
		for i, c := range m.Cells {
			if i == limit {
				fmt.Fprintf(&b, "| … | … | … | … | %d more cells |\n", len(m.Cells)-limit)
				break
			}
			row, col := c.RowLabel, c.ColLabel
			if row == "" {
				row = fmt.Sprint(c.Row + 1)
			}
			if col == "" {
				col = fmt.Sprint(c.Col + 1)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %+.4g |\n", mdEscape(row), mdEscape(col), c.Old, c.New, c.Delta)
		}
		b.WriteString("\n")
	}
	if s.reference != nil {
		ref := s.diffMaps(s.reference.File, s.draft)
		n := 0
		for _, m := range ref {
			n += len(m.Cells)
		}
		fmt.Fprintf(&b, "## Against the reference\n\nThe draft differs from the reference in %d cells of %d maps:\n\n", n, len(ref))
		sort.Slice(ref, func(i, j int) bool { return len(ref[i].Cells) > len(ref[j].Cells) })
		for _, m := range ref {
			fmt.Fprintf(&b, "- %s (`%s`): %d cells, %+.3g to %+.3g %s\n", m.Name, m.ID, len(m.Cells), m.Min, m.Max, m.Units)
		}
		b.WriteString("\n")
	}
	b.WriteString("## How the changes were made\n\n")
	if len(s.undo) == 0 {
		b.WriteString("No steps recorded.\n")
	}
	for i, g := range s.undo {
		fmt.Fprintf(&b, "%d. %s — %s (%d cells)\n", i+1, g.Time.Format("15:04:05"), mdEscape(g.Label), len(g.Cells))
	}
	b.WriteString("\nSteps that were undone are not listed. The table above is the net result.\n\n")
	b.WriteString("## Verified when writing\n\n")
	for _, v := range verified {
		fmt.Fprintf(&b, "- %s\n", v)
	}
	b.WriteString("\n## Checks on the draft\n\n")
	if len(findings) == 0 {
		b.WriteString("No findings.\n")
	}
	carried := 0
	for _, f := range findings {
		if f.Inherited && f.Severity != autotune.Danger {
			carried++
			continue
		}
		fmt.Fprintf(&b, "- **%s — %s.** %s\n", strings.ToUpper(f.Severity), mdEscape(f.Title), mdEscape(f.Detail))
	}
	if carried > 0 {
		b.WriteString("\nAlready so in the current tune (the draft does not add to these):\n\n")
		for _, f := range findings {
			if f.Inherited && f.Severity != autotune.Danger {
				fmt.Fprintf(&b, "- %s — %s. %s\n", strings.ToUpper(f.Severity), mdEscape(f.Title), mdEscape(f.Detail))
			}
		}
	}
	b.WriteString("\n## Before this goes in the car\n\n")
	for i, c := range Checklist {
		fmt.Fprintf(&b, "%d. %s\n", i+1, c)
	}
	return b.String()
}

// roundTrip compares a file saved by the vendor program with the draft it
// was loaded from.
type roundTripResult struct {
	Identical  bool      `json:"identical"`
	Cells      []diffMap `json:"cells"`
	Count      int       `json:"count"`
	Structural []string  `json:"structural"`
	Notes      []string  `json:"notes"`
	Against    string    `json:"against"`
}

func (s *session) roundTrip(index int, name string, data []byte) (*roundTripResult, error) {
	if index < 0 || index >= len(s.written) {
		return nil, errors.New("write a draft first; the check compares a file saved by projectLAMBDA with that draft")
	}
	wd := s.written[index]
	mine, err := tune.Parse(wd.data)
	if err != nil {
		return nil, err
	}
	theirs, err := tune.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read as a tune: %w", name, err)
	}
	res := &roundTripResult{Against: filepath.Base(wd.Path)}
	cells, structural := tune.Diff(mine, theirs)
	res.Structural = structural
	res.Count = len(cells)
	res.Cells = s.diffMaps(mine, theirs)
	res.Identical = len(cells) == 0 && len(structural) == 0
	if mine.Version() != theirs.Version() {
		res.Notes = append(res.Notes, fmt.Sprintf("The draft carries program version %s; the file from projectLAMBDA says %s. That is expected when the program saves a file from another version.", mine.Version(), theirs.Version()))
	}
	for _, k := range mine.MetaKeys() {
		if mine.Meta(k) != theirs.Meta(k) {
			res.Notes = append(res.Notes, fmt.Sprintf("The description field %q differs. The published base maps suggest that projectLAMBDA changes the line ends of comments when it saves a file; a difference of that kind does not affect the engine.", k))
		}
	}
	if res.Identical {
		res.Notes = append(res.Notes, "Every cell of every map came back exactly as written. The program accepted all values as they are.")
	} else if len(structural) == 0 {
		res.Notes = append(res.Notes, "The cells listed came back different. Each one is a value the program rounded, limited or replaced. A whole map coming back different, with values you did not enter, is the sign of a map that failed to load and was replaced by factory values.")
	}
	return res, nil
}
