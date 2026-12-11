package convert

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"gc8tune/internal/autotune"
	"gc8tune/internal/defs"
	"gc8tune/internal/grid"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

const formatName = "gc8tune-synthetic-editor-workspace"
const workspaceWarning = "SYNTHETIC EDITOR WORKSPACE - NOT AN ECU ROM - DO NOT FLASH"

var memberNames = []string{"source.tune", "workspace.bin", "romraider.xml", "ecuflash.xml", "manifest.json", "README"}

type bundle struct {
	source   *tune.File
	manifest Manifest
	files    map[string][]byte
	allowed  []bool
}

// Export creates a deterministic ZIP containing the exact source and two
// external-editor definitions. Its workspace.bin contains engineering values
// in an intentionally synthetic format, never a converted native ROM.
func Export(source []byte) ([]byte, *Summary, error) {
	b, err := build(source)
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, name := range memberNames {
		h := &zip.FileHeader{Name: name, Method: zip.Store}
		h.SetModTime(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
		h.SetMode(0600)
		f, err := w.CreateHeader(h)
		if err != nil {
			return nil, nil, fmt.Errorf("create workspace ZIP: %w", err)
		}
		if _, err := f.Write(b.files[name]); err != nil {
			return nil, nil, fmt.Errorf("write workspace ZIP: %w", err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, nil, fmt.Errorf("finish workspace ZIP: %w", err)
	}
	if out.Len() > MaxZIPSize {
		return nil, nil, fmt.Errorf("generated workspace exceeds %d bytes", MaxZIPSize)
	}
	summary := b.manifest.Summary
	return out.Bytes(), &summary, nil
}

// Inspect validates the original package and edited binary, then returns the
// exact changes and checks that Import would produce. It changes no files.
func Inspect(workspaceZIP, editedBIN []byte) (*Review, error) {
	_, review, err := evaluate(workspaceZIP, editedBIN)
	return review, err
}

// Import returns an in-memory Lambda tune containing only the reviewed cell
// changes. The caller must present the Review and independently verify any
// file it writes. Import has no ECU, serial-port or network operations.
func Import(workspaceZIP, editedBIN []byte) ([]byte, *Review, error) {
	return evaluate(workspaceZIP, editedBIN)
}

func digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func canonical(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func build(source []byte) (*bundle, error) {
	if len(source) == 0 || len(source) > MaxSourceSize {
		return nil, fmt.Errorf("source tune must contain 1 to %d bytes", MaxSourceSize)
	}
	if bytes.Contains(source, []byte(sim.Marker)) {
		return nil, fmt.Errorf("the demonstration tune cannot be exported for external editing")
	}
	t, err := tune.Parse(source)
	if err != nil {
		return nil, fmt.Errorf("source tune: %w", err)
	}
	d := defs.AE481()
	if t.CalID() != d.Calibration || t.RomID() != d.Rom || !contains(d.Cars, t.CarID()) {
		return nil, fmt.Errorf("converter requires %s / %s and an accepted AE481 car ID; got %q / %q / %q", d.Calibration, d.Rom, t.CalID(), t.RomID(), t.CarID())
	}
	if len(t.Maps) == 0 || len(t.Maps) > maxMaps {
		return nil, fmt.Errorf("source must contain 1 to %d maps", maxMaps)
	}
	// Missing units are distinguishable from an explicitly empty units string.
	// The lossless tune parser already rejected duplicate JSON keys and IDs.
	var document struct {
		Maps []struct {
			ID    string          `json:"id"`
			Units json.RawMessage `json:"units"`
		} `json:"maps"`
	}
	if err := json.Unmarshal(source, &document); err != nil {
		return nil, fmt.Errorf("source structure: %w", err)
	}
	unitsPresent := make(map[string]bool, len(document.Maps))
	for _, m := range document.Maps {
		var units string
		unitsPresent[m.ID] = len(m.Units) > 0 && string(m.Units) != "null" && json.Unmarshal(m.Units, &units) == nil
	}
	definition, err := json.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("encode definition identity: %w", err)
	}
	sourceHash, definitionHash := digest(source), digest(definition)
	workspaceID := "GC8TUNE_NONFLASH_" + digest([]byte(fmt.Sprintf("%s/%d\n%s\n%s", formatName, FormatVersion, sourceHash, definitionHash)))
	warnings := []string{
		workspaceWarning + ". Open only for offline editing; import the returned .tune through the normal Lambda workflow.",
		"Workspace cells are big-endian float32 engineering values. Unchanged cells keep their exact source text. Edited cells round only to the original token's decimal precision; inferred native storage grids are not applied.",
		"The source tune is the comparison reference. This conversion has no engine logs, full native ROM, native map addresses, checksum implementation or evidence that an edited tune is suitable for the engine.",
	}
	summary := Summary{SourceSHA256: sourceHash, WorkspaceID: workspaceID, CalibrationID: t.CalID(), ROMID: t.RomID(), CarID: t.CarID(), Maps: len(t.Maps), Warnings: warnings}
	b := &bundle{source: t, files: make(map[string][]byte), allowed: make([]bool, WorkspaceSize)}
	image := bytes.Repeat([]byte{0xA5}, WorkspaceSize)
	for i := 0; i < headerSize; i++ {
		image[i] = 0
	}
	copy(image, []byte(workspaceWarning+"\nFormat: "+formatName+" v1\n"))
	copy(image[identityAt:], []byte(workspaceID))
	copy(image[512:], []byte("SOURCE_SHA256="+sourceHash+"\nDEFINITION_SHA256="+definitionHash+"\nWORKSPACE_BYTES="+strconv.Itoa(WorkspaceSize)+"\nSTORAGE=IEEE754_FLOAT32_BIG_ENDIAN_ENGINEERING_VALUES\n"))
	copy(image[len(image)-128:], []byte("END OF SYNTHETIC NONFLASH WORKSPACE; PADDING AND HEADER ARE IMMUTABLE"))
	next := headerSize
	allocate := func(count int) (int, error) {
		next = (next + 15) &^ 15
		if count < 1 || count > maxValues || next > WorkspaceSize-256-count*4 {
			return 0, fmt.Errorf("source exceeds the synthetic workspace capacity")
		}
		at := next
		next += count * 4
		return at, nil
	}
	layouts := make([]MapLayout, 0, len(t.Maps))
	byID := make(map[string]int, len(t.Maps))
	for _, tm := range t.Maps {
		if len(tm.ID) > 256 || len(tm.Units) > 128 {
			return nil, fmt.Errorf("map identity or units exceed supported text limits")
		}
		if tm.Rows() > maxValues || tm.Cols() > maxValues || tm.Rows() > maxValues/tm.Cols() {
			return nil, fmt.Errorf("map %q exceeds %d values", tm.ID, maxValues)
		}
		count := tm.Rows() * tm.Cols()
		summary.Values += count
		if summary.Values > maxValues {
			return nil, fmt.Errorf("source exceeds %d values", maxValues)
		}
		at, err := allocate(count)
		if err != nil {
			return nil, err
		}
		dm := d.Map(tm.ID)
		m := MapLayout{MapID: tm.ID, Name: tm.ID, Units: tm.Units, Rows: tm.Rows(), Columns: tm.Cols(), Offset: at, ByteLength: count * 4}
		if dm != nil {
			m.Name, m.Category, m.IsAxis = dm.Name, dm.Cat, dm.IsAxis
		}
		m.LockReason = lockReason(tm, dm, unitsPresent[tm.ID])
		m.Editable = m.LockReason == ""
		if m.Editable {
			summary.EditableMaps++
			for i := at; i < at+m.ByteLength; i++ {
				b.allowed[i] = true
			}
		} else {
			summary.LockedMaps++
			summary.Warnings = append(summary.Warnings, tm.ID+" is preserved and locked: "+m.LockReason)
		}
		for r := 0; r < tm.Rows(); r++ {
			for c := 0; c < tm.Cols(); c++ {
				v := tm.Value(r, c)
				bits := math.Float32bits(float32(v))
				if math.IsNaN(v) {
					bits = 0x7fc00000 // deterministic sentinel for an opaque, locked cell
				}
				binary.BigEndian.PutUint32(image[at+4*(r*tm.Cols()+c):], bits)
			}
		}
		byID[tm.ID] = len(layouts)
		layouts = append(layouts, m)
	}
	// All map spans exist before axes are bound, so shared index maps always
	// point to one source of truth regardless of source map ordering.
	for i := range layouts {
		m := &layouts[i]
		if !m.Editable {
			continue
		}
		dm := d.Map(m.MapID)
		for _, item := range []struct {
			axis *defs.Axis
			n    int
			name string
			dst  **AxisLayout
		}{{dm.X, m.Columns, "column", &m.XAxis}, {dm.Y, m.Rows, "row", &m.YAxis}} {
			if item.n == 1 {
				continue
			}
			a, values, warning := resolveAxis(t, layouts, byID, item.axis, item.n, item.name)
			if warning != "" {
				summary.Warnings = append(summary.Warnings, m.MapID+": "+warning)
			}
			if a.MapID == "" {
				at, err := allocate(len(values))
				if err != nil {
					return nil, err
				}
				a.Offset = at
				for j, value := range values {
					binary.BigEndian.PutUint32(image[at+4*j:], math.Float32bits(float32(value)))
				}
			}
			*item.dst = a
		}
	}
	b.manifest = Manifest{Format: formatName, Version: FormatVersion, Synthetic: true, Flashable: false, ByteOrder: "big", StorageType: "IEEE754 float32 engineering values", WorkspaceSize: WorkspaceSize, HeaderSize: headerSize, SourceSHA256: sourceHash, DefinitionSHA256: definitionHash, WorkspaceSHA256: digest(image), Summary: summary, Maps: layouts, Members: make(map[string]string)}
	b.files["source.tune"] = bytes.Clone(source)
	b.files["workspace.bin"] = image
	if b.files["romraider.xml"], err = romraiderXML(b); err != nil {
		return nil, fmt.Errorf("RomRaider definition: %w", err)
	}
	if b.files["ecuflash.xml"], err = ecuflashXML(b); err != nil {
		return nil, fmt.Errorf("EcuFlash definition: %w", err)
	}
	b.files["README"] = []byte(readme(b.manifest))
	for _, name := range memberNames {
		if name != "manifest.json" {
			b.manifest.Members[name] = digest(b.files[name])
		}
	}
	manifest, err := canonical(b.manifest)
	if err != nil {
		return nil, fmt.Errorf("workspace manifest: %w", err)
	}
	// Self-hash is over canonical JSON with manifestSHA256 set to "".
	b.manifest.ManifestSHA256 = digest(manifest)
	b.files["manifest.json"], err = canonical(b.manifest)
	if err != nil {
		return nil, fmt.Errorf("workspace manifest: %w", err)
	}
	for name, contents := range b.files {
		if name != "workspace.bin" && len(contents) > MaxSourceSize {
			return nil, fmt.Errorf("generated member %q exceeds %d bytes", name, MaxSourceSize)
		}
	}
	return b, nil
}

func contains(values []string, needle string) bool {
	for _, v := range values {
		if v == needle {
			return true
		}
	}
	return false
}

func securityControl(id string) bool {
	id = strings.ToLower(id)
	for _, fragment := range []string{"immo", "immobil", "security", "unlock", "password", "seed_key", "license", "licence", "authentication"} {
		if strings.Contains(id, fragment) {
			return true
		}
	}
	return false
}

func lockReason(tm *tune.Map, dm *defs.Map, unitsPresent bool) string {
	switch {
	case securityControl(tm.ID):
		return "security or immobilizer control is outside the editor bridge"
	case dm == nil || !dm.Known:
		return "no verified AE481 definition"
	case tm.ReadOnly != "":
		return tm.ReadOnly
	case !unitsPresent:
		return "units are missing or are not a text string"
	case tm.Units != dm.Units:
		return fmt.Sprintf("units %q do not match defined units %q", tm.Units, dm.Units)
	case tm.Rows() != dm.Rows() || tm.Cols() != dm.Cols():
		return fmt.Sprintf("shape %dx%d does not match defined shape %dx%d", tm.Rows(), tm.Cols(), dm.Rows(), dm.Cols())
	}
	for r := 0; r < tm.Rows(); r++ {
		for c := 0; c < tm.Cols(); c++ {
			v := tm.Value(r, c)
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return "map contains a sentinel, non-finite value or unsupported numeric text"
			}
			if math.IsInf(float64(float32(v)), 0) || (v != 0 && float32(v) == 0) {
				return "a value is outside the usable float32 range"
			}
			if tm.Decimals(r, c) > maxDecimals || len(tm.Text(r, c)) > 128 {
				return "a numeric token exceeds supported precision or length"
			}
			if dm.Flag && v != 0 && v != 1 {
				return "a Boolean flag contains a value other than 0 or 1"
			}
		}
	}
	if dm.IsAxis {
		if tm.Rows() != 1 || grid.Monotonic(tm.Values()[0]) == 0 {
			return "stored axis is not a single strictly ordered row"
		}
		vals := tm.Values()[0]
		f32 := make([]float64, len(vals))
		for i, v := range vals {
			f32[i] = float64(float32(v))
		}
		if grid.Monotonic(f32) != grid.Monotonic(vals) {
			return "float32 storage would collapse or reorder axis breakpoints"
		}
	}
	return ""
}

func resolveAxis(t *tune.File, maps []MapLayout, byID map[string]int, axis *defs.Axis, n int, direction string) (*AxisLayout, []float64, string) {
	if axis != nil && axis.Count == n {
		if axis.Kind == defs.KindIndex {
			if i, ok := byID[axis.MapID]; ok {
				m := maps[i]
				if m.Editable && m.IsAxis && m.Rows == 1 && m.Columns == n && m.Units == axis.Units {
					return &AxisLayout{Name: axis.Name, Units: axis.Units, Kind: "index", MapID: axis.MapID, Offset: m.Offset, Count: n, Editable: true}, nil, ""
				}
			}
		}
		if axis.Kind == defs.KindValues && len(axis.Values) == n && finiteOrdered(axis.Values) {
			return &AxisLayout{Name: axis.Name + " (fixed; import read-only)", Units: axis.Units, Kind: "fixed", Count: n}, axis.Values, ""
		}
		if axis.Kind == defs.KindLabels && len(axis.Labels) == n {
			values := make([]float64, n)
			for i := range values {
				values[i] = float64(i + 1)
			}
			return &AxisLayout{Name: "Ordinal " + direction + " position: " + axis.Name + " (see description)", Units: "position", Kind: "labels", Count: n, Ordinal: true, Labels: axis.Labels}, values, "named positions use explicitly ordinal axis numbers; label meanings are listed in the definition description"
		}
	}
	values := make([]float64, n)
	for i := range values {
		values[i] = float64(i + 1)
	}
	return &AxisLayout{Name: "Ordinal " + direction + " (no verified physical axis)", Units: "position", Kind: "ordinal", Count: n, Ordinal: true}, values, direction + " axis is unavailable or unsupported; external editor shows ordinal positions only"
}

func finiteOrdered(values []float64) bool {
	converted := make([]float64, len(values))
	for i, v := range values {
		converted[i] = float64(float32(v))
		if math.IsNaN(v) || math.IsInf(v, 0) || math.IsInf(converted[i], 0) {
			return false
		}
	}
	return grid.Monotonic(values) != 0 && grid.Monotonic(values) == grid.Monotonic(converted)
}

func loadBundle(raw []byte) (*bundle, error) {
	if len(raw) == 0 || len(raw) > MaxZIPSize {
		return nil, fmt.Errorf("workspace ZIP must contain 1 to %d bytes", MaxZIPSize)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("workspace ZIP: %w", err)
	}
	if len(z.File) != len(memberNames) {
		return nil, fmt.Errorf("workspace ZIP must contain exactly the six original members")
	}
	files := make(map[string][]byte, len(z.File))
	seen := make(map[string]bool, len(z.File))
	total := 0
	for _, f := range z.File {
		if !contains(memberNames, f.Name) || seen[f.Name] || !f.Mode().IsRegular() {
			return nil, fmt.Errorf("unexpected, repeated or non-regular ZIP member %q", f.Name)
		}
		seen[f.Name] = true
		limit := MaxSourceSize
		if f.Name == "workspace.bin" {
			limit = WorkspaceSize
		}
		if f.UncompressedSize64 > uint64(limit) {
			return nil, fmt.Errorf("workspace member %q exceeds %d bytes", f.Name, limit)
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open workspace member %q: %w", f.Name, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(r, int64(limit)+1))
		closeErr := r.Close()
		if readErr != nil || closeErr != nil || len(data) > limit || uint64(len(data)) != f.UncompressedSize64 {
			return nil, fmt.Errorf("workspace member %q is damaged or exceeds its size limit", f.Name)
		}
		total += len(data)
		if total > MaxZIPSize {
			return nil, fmt.Errorf("expanded workspace exceeds %d bytes", MaxZIPSize)
		}
		files[f.Name] = data
	}
	b, err := build(files["source.tune"])
	if err != nil {
		return nil, fmt.Errorf("embedded source: %w", err)
	}
	for _, name := range memberNames {
		if !bytes.Equal(files[name], b.files[name]) {
			return nil, fmt.Errorf("workspace member %q does not match the source-derived package; use the original exported ZIP and supply the edited BIN separately", name)
		}
	}
	return b, nil
}

func evaluate(workspaceZIP, editedBIN []byte) ([]byte, *Review, error) {
	if len(editedBIN) != WorkspaceSize {
		return nil, nil, fmt.Errorf("edited workspace must contain exactly %d bytes; got %d", WorkspaceSize, len(editedBIN))
	}
	b, err := loadBundle(workspaceZIP)
	if err != nil {
		return nil, nil, err
	}
	baseline := b.files["workspace.bin"]
	for i, v := range editedBIN {
		if v != baseline[i] && !b.allowed[i] {
			return nil, nil, fmt.Errorf("edited workspace changes immutable byte 0x%X (header, identity, locked map, fixed axis or padding)", i)
		}
	}
	draft := b.source.Clone()
	review := &Review{Summary: b.manifest.Summary, Changes: []Change{}, Warnings: append([]string{}, b.manifest.Summary.Warnings...), Findings: []autotune.Finding{}, EditedSHA256: digest(editedBIN)}
	changedAxes := make(map[string]bool)
	for _, m := range b.manifest.Maps {
		if !m.Editable {
			continue
		}
		tm, dm := draft.Map(m.MapID), defs.AE481().Map(m.MapID)
		for r := 0; r < m.Rows; r++ {
			for c := 0; c < m.Columns; c++ {
				at := m.Offset + 4*(r*m.Columns+c)
				bits := binary.BigEndian.Uint32(editedBIN[at : at+4])
				if bits == binary.BigEndian.Uint32(baseline[at:at+4]) {
					continue
				}
				value := float64(math.Float32frombits(bits))
				if math.IsNaN(value) || math.IsInf(value, 0) {
					return nil, nil, fmt.Errorf("%s[%d,%d]: edited value must be finite", m.MapID, r, c)
				}
				if dm.Flag && value != 0 && value != 1 {
					return nil, nil, fmt.Errorf("%s[%d,%d]: a flag must be exactly 0 or 1 before rounding", m.MapID, r, c)
				}
				after, err := tm.Format(r, c, value)
				if err != nil {
					return nil, nil, err
				}
				before := tm.Text(r, c)
				afterValue, err := strconv.ParseFloat(after, 64)
				if err != nil || math.IsNaN(afterValue) || math.IsInf(afterValue, 0) {
					return nil, nil, fmt.Errorf("%s[%d,%d]: rounded value is not finite", m.MapID, r, c)
				}
				if after == before || afterValue == tm.Value(r, c) {
					return nil, nil, fmt.Errorf("%s[%d,%d]: binary edit disappears when rounded to the source token's %d decimals; restore this cell or choose a representable change", m.MapID, r, c, tm.Decimals(r, c))
				}
				if (dm.Min != nil && afterValue < *dm.Min) || (dm.Max != nil && afterValue > *dm.Max) {
					return nil, nil, fmt.Errorf("%s[%d,%d]: rounded value %s lies outside the definition's allowed range", m.MapID, r, c, after)
				}
				if err := tm.SetText(r, c, after); err != nil {
					return nil, nil, err
				}
				// Render the full decoded binary value, so the report does not
				// conceal float32 representation error behind display rounding.
				requested := strconv.FormatFloat(value, 'g', -1, 64)
				review.Changes = append(review.Changes, Change{MapID: m.MapID, Row: r, Column: c, Before: before, Requested: requested, After: after, Units: m.Units, IsAxis: m.IsAxis, Rounded: afterValue != value})
				if m.IsAxis {
					changedAxes[m.MapID] = true
				}
			}
		}
	}
	for _, m := range b.manifest.Maps {
		if !changedAxes[m.MapID] {
			continue
		}
		old, edited := b.source.Map(m.MapID).Values()[0], draft.Map(m.MapID).Values()[0]
		if grid.Monotonic(edited) != grid.Monotonic(old) || !finiteOrdered(edited) {
			return nil, nil, fmt.Errorf("%s: final rounded axis must retain its original strict order with distinct breakpoints", m.MapID)
		}
	}
	output := draft.Bytes()
	if len(output) > MaxSourceSize {
		return nil, nil, fmt.Errorf("converted tune exceeds the source size limit of %d bytes", MaxSourceSize)
	}
	returned, err := tune.Parse(output)
	if err != nil {
		return nil, nil, fmt.Errorf("converted tune failed read-back parsing: %w", err)
	}
	if err := verifyOutput(b.source, returned, review.Changes); err != nil {
		return nil, nil, err
	}
	review.OutputSHA256 = digest(output)
	sourceModel := model.Bind(b.source)
	review.Findings = autotune.LintDraft(model.Bind(returned), sourceModel, sourceModel)
	if review.Findings == nil {
		review.Findings = []autotune.Finding{}
	}
	for _, change := range review.Changes {
		if change.Rounded {
			review.Warnings = append(review.Warnings, fmt.Sprintf("%s[%d,%d]: requested %s; source precision writes %s %s", change.MapID, change.Row, change.Column, change.Requested, change.After, change.Units))
		}
	}
	encoded, err := canonical(review)
	if err != nil {
		return nil, nil, fmt.Errorf("encode import review: %w", err)
	}
	review.ReviewSHA256 = digest(encoded)
	return output, review, nil
}

// verifyOutput independently reparses the candidate and compares all changed
// cells. Reversing precisely those edits must recover every original byte,
// including field order, metadata, unknown fields, units and formatting.
func verifyOutput(source, returned *tune.File, changes []Change) error {
	cells, structural := tune.Diff(source, returned)
	if len(structural) != 0 || len(cells) != len(changes) {
		return fmt.Errorf("converted tune contains undeclared structural or cell changes")
	}
	for i, cell := range cells {
		change := changes[i]
		if cell.MapID != change.MapID || cell.Row != change.Row || cell.Col != change.Column || cell.Old != change.Before || cell.New != change.After {
			return fmt.Errorf("converted tune does not match its declared cell changes")
		}
	}
	reversed := returned.Clone()
	for _, change := range changes {
		if err := reversed.Map(change.MapID).SetText(change.Row, change.Column, change.Before); err != nil {
			return fmt.Errorf("converted tune failed reverse verification: %w", err)
		}
	}
	if !bytes.Equal(source.Bytes(), reversed.Bytes()) {
		return fmt.Errorf("converted tune changed bytes beyond the declared numeric tokens")
	}
	return nil
}

func readme(m Manifest) string {
	return fmt.Sprintf(`%s

Workspace identity: %s
Source SHA-256: %s
Calibration: %s / ROM ID: %s / car ID: %s

This package is an OFFLINE EDITOR BRIDGE. workspace.bin is %d bytes long,
has a synthetic NONFLASH identity and contains big-endian IEEE-754 float32
engineering values. Its allocated offsets have no relationship to ECU
memory. It has no executable firmware, native map encoding or ECU checksum.
Never write workspace.bin with an ECU programming tool or to any ECU.

1. Keep this ZIP unchanged. Extract copies of workspace.bin and the chosen
   XML definition. Keep source.tune and manifest.json as provenance.
2. Load romraider.xml into RomRaider, or ecuflash.xml into an editor that
   accepts that definition dialect. Open the extracted workspace.bin for
   offline editing. Use the definition generated for this exact package.
3. Save your edited BIN under a different filename without changing its
   length or applying checksum corrections. Do not use an editor's ECU
   read/write controls, automatic checksum fix or ROM patch facilities.
4. Give the ORIGINAL ZIP and the edited BIN to the converter's Inspect.
   Review every cell, rounding notice and static finding. Import recomputes
   exactly this review and returns a Lambda .tune file containing only the
   accepted cell edits. Use the review digest to bind approval to content.
5. Open the returned .tune in Lambda, check its messages, and save it again
   for comparison in gc8tune. The bridge cannot prove how Lambda will
   quantize or interpret an edit and performs no ECU operations.

Only known maps with matching shapes and units are editable. Unknown,
security/immobilizer, unsupported, and sentinel-containing maps are locked
and omitted from the external definitions. Axis maps share one storage
span wherever referenced. Numeric fixed axes and ordinal axes are immutable;
an editor may let you alter them, but import will reject those alterations.
Ordinal axes are named as ordinal and must not be read as RPM, load or any
other measured quantity. Label meanings appear in table descriptions.

An untouched float32 cell preserves the source's exact token, even if that
decimal was not represented exactly in binary. An edited cell is decoded
from float32 and rounded to that source token's existing decimal precision.
The review reports before, decoded request and exact output text. A change
that disappears at that precision is rejected. Native storage grids are
not silently imposed. Source-incompatible flag values, out-of-range edits,
and duplicate/reversed axis breakpoints are rejected. Other static findings
are advisory and carry no engine-log evidence.

All six original members are regenerated from source.tune and compared on
import. The manifest self-hash is SHA-256 of its canonical indented JSON,
including the trailing newline, with manifestSHA256 set to the empty string.
The review hash uses the same rule with reviewSHA256 empty. Hashes bind
content; they are not author signatures or proof that a source is stock.
Packages are versioned and tied to the embedded definitions; use the same
converter build for exporting and importing a workspace.

Counts: %d maps; %d editable; %d locked; %d source values.
`, workspaceWarning, m.Summary.WorkspaceID, m.SourceSHA256, m.Summary.CalibrationID, m.Summary.ROMID, m.Summary.CarID, WorkspaceSize, m.Summary.Maps, m.Summary.EditableMaps, m.Summary.LockedMaps, m.Summary.Values)
}
