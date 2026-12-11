package convert_test

// These tests deliberately use only the converter's public API. All calibration
// numbers below are invented fixture data, not vendor values or a usable tune.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gc8tune/internal/convert"
	"gc8tune/internal/tune"
)

type independentMap struct {
	Data  []string `json:"data"`
	ID    string   `json:"id"`
	Units string   `json:"units"`
}

func independentFixture(t *testing.T) []byte {
	t.Helper()
	row := func(n, decimals int, start, step float64) string {
		values := make([]string, n)
		for i := range values {
			values[i] = strconv.FormatFloat(start+float64(i)*step, 'f', decimals, 64)
		}
		return strings.Join(values, ", ")
	}
	constant := func(rows, columns int, value string) []string {
		out := make([]string, rows)
		for r := range out {
			out[r] = strings.TrimSuffix(strings.Repeat(value+", ", columns), ", ")
		}
		return out
	}
	wg := make([]string, 8)
	for r := range wg {
		wg[r] = row(8, 1, 10+float64(r), 0.1)
	}
	doc := map[string]any{
		".cal_id":  "AE481",
		".car_id":  "subaru_gc8g_wrx",
		".rom_id":  "1604680405",
		".version": "fixture-1",
		".meta": map[string]any{
			"Author":   "independent synthetic test",
			"Comments": "INVENTED TEST NUMBERS; NOT FOR A VEHICLE\r\nUnicode: λ °; escaped quote: \"",
			"opaque":   map[string]any{"keep": []any{true, nil, "unchanged"}},
		},
		"unrecognized-root-field": map[string]any{"token": "retain me"},
		"maps": []independentMap{
			{[]string{"11.25"}, "maf_bias", "g/s"},
			{[]string{"0"}, "wideband_enable", ""},
			{[]string{"1"}, "learning_enable", ""},
			{[]string{row(16, 0, 917, 300)}, "base_spark_rpm_index", "rpm"},
			{[]string{row(16, 2, 0.23, 0.13)}, "base_spark_map_index", "g/rev"},
			{constant(16, 16, "3.0"), "base_spark_mt", "°"},
			{constant(16, 16, "1.0"), "learned_spark_mt", "°"},
			{[]string{row(8, 0, 1217, 400)}, "wg_rpm_index", "rpm"},
			{[]string{row(8, 1, 0, 12.5)}, "wg_tps_index", "%"},
			{wg, "wg_base", "%"},
			{[]string{"1"}, "immo_enable", ""},
			{[]string{"inf, 14.125, 9.375, 6.625, 3.875"}, "gear_ratios_mt", ":1"},
			{[]string{"13.75, 17.25, 19.50"}, "independent_unknown", "fixture units"},
		},
	}
	raw, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
	if _, err := tune.Parse(raw); err != nil {
		t.Fatalf("independent synthetic fixture must be canonical: %v", err)
	}
	return raw
}

type independentLayout struct {
	MapID      string `json:"mapID"`
	Rows       int    `json:"rows"`
	Columns    int    `json:"columns"`
	Offset     int    `json:"offset"`
	ByteLength int    `json:"byteLength"`
	Editable   bool   `json:"editable"`
	LockReason string `json:"lockReason"`
	IsAxis     bool   `json:"isAxis"`
}

type independentBundle struct {
	source  []byte
	archive []byte
	files   map[string][]byte
	layouts map[string]independentLayout
}

func independentOpenZIP(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte)
	for _, entry := range r.File {
		if _, exists := files[entry.Name]; exists {
			t.Fatalf("export emitted duplicate archive member %q", entry.Name)
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name] = data
	}
	return files
}

func independentExport(t *testing.T) independentBundle {
	t.Helper()
	source := independentFixture(t)
	before := bytes.Clone(source)
	archive, summary, err := convert.Export(source)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(source, before) {
		t.Fatal("Export modified its source byte slice")
	}
	if summary == nil || summary.Maps != 13 {
		t.Fatalf("export summary does not name all 13 source maps: %+v", summary)
	}
	hash := sha256.Sum256(source)
	if summary.SourceSHA256 != hex.EncodeToString(hash[:]) {
		t.Fatal("source hash is not the hash of the exact source bytes")
	}
	files := independentOpenZIP(t, archive)
	want := []string{"README", "ecuflash.xml", "manifest.json", "romraider.xml", "source.tune", "workspace.bin"}
	got := make([]string, 0, len(files))
	for name := range files {
		got = append(got, name)
	}
	sort.Strings(got)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("workspace members = %v; want %v", got, want)
	}
	if !bytes.Equal(files["source.tune"], source) {
		t.Fatal("workspace did not preserve original tune bytes")
	}
	var manifest struct {
		Maps []independentLayout `json:"maps"`
	}
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	layouts := make(map[string]independentLayout)
	for _, layout := range manifest.Maps {
		if _, duplicate := layouts[layout.MapID]; duplicate || layout.MapID == "" {
			t.Fatalf("missing or repeated map identity in manifest: %+v", layout)
		}
		layouts[layout.MapID] = layout
	}
	if len(layouts) != 13 {
		t.Fatalf("manifest describes %d maps, want 13", len(layouts))
	}
	return independentBundle{source, archive, files, layouts}
}

func independentCell(t *testing.T, bundle independentBundle, binaryData []byte, id string, row, column int, value float32) {
	t.Helper()
	layout, ok := bundle.layouts[id]
	if !ok || row < 0 || row >= layout.Rows || column < 0 || column >= layout.Columns {
		t.Fatalf("invalid test target %q [%d,%d]: %+v", id, row, column, layout)
	}
	offset := layout.Offset + 4*(row*layout.Columns+column)
	if offset < 0 || offset+4 > len(binaryData) {
		t.Fatalf("layout outside workspace: %+v", layout)
	}
	binary.BigEndian.PutUint32(binaryData[offset:offset+4], math.Float32bits(value))
}

func independentRepack(t *testing.T, files map[string][]byte, addedName string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		member, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write(files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if addedName != "" {
		member, err := w.Create(addedName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write([]byte("unexpected synthetic member")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestIndependentNoEditPreservesEverySourceByte(t *testing.T) {
	b := independentExport(t)
	archiveBefore, binaryBefore := bytes.Clone(b.archive), bytes.Clone(b.files["workspace.bin"])
	review, err := convert.Inspect(b.archive, b.files["workspace.bin"])
	if err != nil || review == nil || len(review.Changes) != 0 {
		t.Fatalf("unchanged workspace review = %+v, %v", review, err)
	}
	result, imported, err := convert.Import(b.archive, b.files["workspace.bin"])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result, b.source) {
		t.Fatal("no-edit import changed source bytes, metadata, unknown fields or sentinel text")
	}
	if imported == nil || len(imported.Changes) != 0 {
		t.Fatalf("no-edit import reported changes: %+v", imported)
	}
	if !bytes.Equal(b.archive, archiveBefore) || !bytes.Equal(b.files["workspace.bin"], binaryBefore) {
		t.Fatal("Inspect or Import modified its input slices")
	}
}

func TestIndependentScalarEditChangesExactlyOneOriginalToken(t *testing.T) {
	b := independentExport(t)
	edited := bytes.Clone(b.files["workspace.bin"])
	independentCell(t, b, edited, "maf_bias", 0, 0, 12.345)
	before := bytes.Clone(edited)
	out, review, err := convert.Import(b.archive, edited)
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Replace(b.source, []byte(`"11.25"`), []byte(`"12.35"`), 1)
	if !bytes.Equal(out, want) {
		t.Fatal("single scalar edit changed bytes beyond its original numeric token, or rounded incorrectly")
	}
	if review == nil || len(review.Changes) != 1 {
		t.Fatalf("wanted exactly one reviewed change: %+v", review)
	}
	change := review.Changes[0]
	if change.MapID != "maf_bias" || change.Row != 0 || change.Column != 0 || change.Before != "11.25" || change.After != "12.35" || !change.Rounded {
		t.Fatalf("review does not accurately describe the imported token: %+v", change)
	}
	hash := sha256.Sum256(out)
	if review.OutputSHA256 != hex.EncodeToString(hash[:]) {
		t.Fatal("review output hash is not the hash of the returned tune")
	}
	if !bytes.Equal(edited, before) || !bytes.Equal(b.files["source.tune"], b.source) {
		t.Fatal("import modified the workspace source or edited binary")
	}
}

func TestIndependentTokenPrecisionAndFlagsAreExplicit(t *testing.T) {
	b := independentExport(t)
	t.Run("original precision without inferred native snapping", func(t *testing.T) {
		edited := bytes.Clone(b.files["workspace.bin"])
		independentCell(t, b, edited, "wg_base", 0, 0, 12.345)
		out, review, err := convert.Import(b.archive, edited)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := tune.Parse(out)
		if err != nil {
			t.Fatal(err)
		}
		if parsed.Map("wg_base").Text(0, 0) != "12.3" {
			t.Fatal("engineering-value import must preserve original decimal precision without silently snapping to an inferred native grid")
		}
		if review == nil || len(review.Changes) != 1 || review.Changes[0].After != "12.3" || !review.Changes[0].Rounded {
			t.Fatalf("token rounding was not exposed in review: %+v", review)
		}
		original, _ := tune.Parse(b.source)
		changes, structural := tune.Diff(original, parsed)
		if len(changes) != 1 || len(structural) != 0 || changes[0].MapID != "wg_base" {
			t.Fatal("quantized edit changed other cells or structure")
		}
	})
	t.Run("flag accepts exact state", func(t *testing.T) {
		edited := bytes.Clone(b.files["workspace.bin"])
		independentCell(t, b, edited, "wideband_enable", 0, 0, 1)
		out, review, err := convert.Import(b.archive, edited)
		if err != nil || review == nil || len(review.Changes) != 1 {
			t.Fatalf("exact flag edit: %+v %v", review, err)
		}
		f, err := tune.Parse(out)
		if err != nil || f.Map("wideband_enable").Text(0, 0) != "1" {
			t.Fatalf("exact flag was not retained: %v", err)
		}
	})
	for _, value := range []float32{-1, 0.5, 2} {
		t.Run(fmt.Sprintf("flag rejects %g", value), func(t *testing.T) {
			edited := bytes.Clone(b.files["workspace.bin"])
			independentCell(t, b, edited, "wideband_enable", 0, 0, value)
			if _, _, err := convert.Import(b.archive, edited); err == nil {
				t.Fatalf("non-Boolean flag %g was silently accepted or rounded", value)
			}
		})
	}
}

func TestIndependentReviewNamesSeriousChangeAndBindsActualBytes(t *testing.T) {
	b := independentExport(t)
	edited := bytes.Clone(b.files["workspace.bin"])
	independentCell(t, b, edited, "learning_enable", 0, 0, 0)
	review, err := convert.Inspect(b.archive, edited)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, finding := range review.Findings {
		if finding.MapID == "learning_enable" && finding.Severity == "danger" && !finding.Inherited {
			found = true
		}
	}
	if !found {
		t.Fatalf("converter review omitted the existing serious protection finding for the synthetic changed map: %+v", review.Findings)
	}
	first, second := bytes.Clone(b.files["workspace.bin"]), bytes.Clone(b.files["workspace.bin"])
	independentCell(t, b, first, "maf_bias", 0, 0, 12.341)
	independentCell(t, b, second, "maf_bias", 0, 0, 12.342)
	a, err := convert.Inspect(b.archive, first)
	if err != nil {
		t.Fatal(err)
	}
	c, err := convert.Inspect(b.archive, second)
	if err != nil {
		t.Fatal(err)
	}
	if a.OutputSHA256 != c.OutputSHA256 {
		t.Fatal("test precondition failed: both requested values should round to the same source token")
	}
	if a.ReviewSHA256 == "" || a.ReviewSHA256 == c.ReviewSHA256 || a.EditedSHA256 == c.EditedSHA256 {
		t.Fatal("review identity must change with actual edited bytes even when token rounding gives the same returned tune")
	}
}

func TestIndependentLockedAndNonFiniteChangesRejected(t *testing.T) {
	b := independentExport(t)
	for _, id := range []string{"immo_enable", "gear_ratios_mt", "independent_unknown"} {
		t.Run(id, func(t *testing.T) {
			layout := b.layouts[id]
			if layout.Editable || layout.LockReason == "" {
				t.Fatalf("unsupported, sentinel or protected control map not explicitly locked: %+v", layout)
			}
			edited := bytes.Clone(b.files["workspace.bin"])
			independentCell(t, b, edited, id, 0, 0, 2.125)
			if _, err := convert.Inspect(b.archive, edited); err == nil {
				t.Fatal("Inspect accepted a change to a locked map")
			}
			if out, _, err := convert.Import(b.archive, edited); err == nil || len(out) != 0 {
				t.Fatal("Import returned a tune after a locked-map change")
			}
		})
	}
	for _, bits := range []uint32{0x7fc00000, 0x7f800000, 0xff800000} {
		t.Run(fmt.Sprintf("non-finite-%08x", bits), func(t *testing.T) {
			edited := bytes.Clone(b.files["workspace.bin"])
			independentCell(t, b, edited, "maf_bias", 0, 0, math.Float32frombits(bits))
			if out, _, err := convert.Import(b.archive, edited); err == nil || len(out) != 0 {
				t.Fatal("Import returned a tune after a non-finite edit")
			}
		})
	}
}

func TestIndependentAxisEditIsSingleSourceAndMonotone(t *testing.T) {
	b := independentExport(t)
	edited := bytes.Clone(b.files["workspace.bin"])
	independentCell(t, b, edited, "base_spark_rpm_index", 0, 1, 1234)
	out, review, err := convert.Import(b.archive, edited)
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Replace(b.source, []byte("917, 1217, 1517"), []byte("917, 1234, 1517"), 1)
	if !bytes.Equal(out, want) {
		t.Fatal("shared-axis edit changed table data, metadata or another axis")
	}
	if review == nil || len(review.Changes) != 1 || !review.Changes[0].IsAxis {
		t.Fatalf("shared-axis edit not reported exactly once as an axis: %+v", review)
	}
	for _, value := range []float32{917, 900, 1517, 1700} {
		edited = bytes.Clone(b.files["workspace.bin"])
		independentCell(t, b, edited, "base_spark_rpm_index", 0, 1, value)
		if _, _, err := convert.Import(b.archive, edited); err == nil {
			t.Fatalf("nonmonotonic or duplicate final axis value %g accepted", value)
		}
	}
}

func TestIndependentCorruptWorkspacesAndWrongInputsRejected(t *testing.T) {
	b := independentExport(t)
	baseline := b.files["workspace.bin"]
	for name, value := range map[string][]byte{
		"truncated binary": baseline[:len(baseline)-1],
		"extended binary":  append(bytes.Clone(baseline), 0),
		"empty binary":     nil,
	} {
		t.Run(name, func(t *testing.T) {
			if out, _, err := convert.Import(b.archive, value); err == nil || len(out) != 0 {
				t.Fatal("wrong-sized binary produced an imported tune")
			}
		})
	}
	for _, offset := range []int{0, 128, len(baseline) - 1} {
		t.Run(fmt.Sprintf("immutable byte %d", offset), func(t *testing.T) {
			edited := bytes.Clone(baseline)
			edited[offset] ^= 0x55
			if out, _, err := convert.Import(b.archive, edited); err == nil || len(out) != 0 {
				t.Fatal("header/identity/padding change produced an imported tune")
			}
		})
	}
	for _, member := range []string{"source.tune", "manifest.json", "workspace.bin", "romraider.xml", "ecuflash.xml"} {
		t.Run("tampered "+member, func(t *testing.T) {
			files := make(map[string][]byte, len(b.files))
			for name, value := range b.files {
				files[name] = bytes.Clone(value)
			}
			files[member][len(files[member])/2] ^= 1
			if out, _, err := convert.Import(independentRepack(t, files, ""), baseline); err == nil || len(out) != 0 {
				t.Fatalf("tampered %s produced an imported tune", member)
			}
		})
	}
	for _, added := range []string{"source.tune", "../source.tune", "unexpected.txt"} {
		t.Run("extra member "+added, func(t *testing.T) {
			if out, _, err := convert.Import(independentRepack(t, b.files, added), baseline); err == nil || len(out) != 0 {
				t.Fatal("unexpected or duplicate ZIP member was accepted")
			}
		})
	}
	t.Run("truncated archive", func(t *testing.T) {
		if _, _, err := convert.Import(b.archive[:len(b.archive)/2], baseline); err == nil {
			t.Fatal("truncated ZIP accepted")
		}
	})
	t.Run("binary belongs to another source", func(t *testing.T) {
		otherSource := bytes.Replace(b.source, []byte("retain me"), []byte("other source"), 1)
		other, _, err := convert.Export(otherSource)
		if err != nil {
			t.Fatal(err)
		}
		otherFiles := independentOpenZIP(t, other)
		if _, _, err := convert.Import(b.archive, otherFiles["workspace.bin"]); err == nil {
			t.Fatal("binary from another exact source was accepted")
		}
	})
	for _, replacement := range [][2]string{{"AE481", "OTHER"}, {"1604680405", "9999999999"}, {"subaru_gc8g_wrx", "another_car"}} {
		t.Run("wrong source "+replacement[0], func(t *testing.T) {
			if _, _, err := convert.Export(bytes.Replace(b.source, []byte(replacement[0]), []byte(replacement[1]), 1)); err == nil {
				t.Fatal("incompatible source identity accepted for AE481 workspace")
			}
		})
	}
}

// This independent XML tree knows no converter structs or XML helpers. It
// validates the external contract used by RomRaider, not a self-round-trip of
// the generator's own structures. Actual RomRaider GUI acceptance is separate.
type independentXML struct {
	XMLName  xml.Name
	Attrs    []xml.Attr       `xml:",any,attr"`
	Text     string           `xml:",chardata"`
	Children []independentXML `xml:",any"`
}

func (n independentXML) attr(name string) string {
	for _, attr := range n.Attrs {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

func (n independentXML) child(name string) independentXML {
	for _, child := range n.Children {
		if child.XMLName.Local == name {
			return child
		}
	}
	return independentXML{}
}

func independentHex(t *testing.T, raw string) int {
	t.Helper()
	value, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(raw), "0x"), 16, 32)
	if err != nil {
		t.Fatalf("expected hexadecimal address, got %q: %v", raw, err)
	}
	return int(value)
}

func TestIndependentDefinitionsDecodeWorkspaceAndShareAxes(t *testing.T) {
	b := independentExport(t)
	var rr independentXML
	if err := xml.Unmarshal(b.files["romraider.xml"], &rr); err != nil {
		t.Fatal(err)
	}
	if rr.XMLName.Local != "roms" {
		t.Fatalf("RomRaider document root = %q, want roms", rr.XMLName.Local)
	}
	rom := rr.child("rom")
	id := rom.child("romid")
	if id.child("memmodel").attr("endian") != "big" {
		t.Fatal("RomRaider must explicitly use the workspace's big-endian float memory model")
	}
	identity := strings.TrimSpace(id.child("internalidstring").Text)
	address := independentHex(t, id.child("internalidaddress").Text)
	if identity == "" || identity == "AE481" || identity == "1604680405" || address+len(identity) > len(b.files["workspace.bin"]) {
		t.Fatalf("missing, native-looking or invalid synthetic identity: %q at %d", identity, address)
	}
	if string(b.files["workspace.bin"][address:address+len(identity)]) != identity {
		t.Fatal("RomRaider XML identity does not identify the generated workspace")
	}
	if got := strings.TrimSpace(id.child("filesize").Text); got != strconv.Itoa(len(b.files["workspace.bin"])) && got != strconv.Itoa(len(b.files["workspace.bin"]))+"b" {
		t.Fatalf("RomRaider file size does not describe exact workspace bytes: %q", got)
	}
	byAddress := make(map[int][]independentXML)
	for _, table := range rom.Children {
		if table.XMLName.Local == "table" {
			byAddress[independentHex(t, table.attr("storageaddress"))] = append(byAddress[independentHex(t, table.attr("storageaddress"))], table)
		}
	}
	for _, mapID := range []string{"maf_bias", "base_spark_mt", "learned_spark_mt", "wg_base"} {
		layout := b.layouts[mapID]
		tables := byAddress[layout.Offset]
		if len(tables) != 1 {
			t.Fatalf("%s has %d top-level XML tables at its own storage address", mapID, len(tables))
		}
		table := tables[0]
		if table.attr("storagetype") != "float" || table.attr("endian") != "big" {
			t.Fatalf("%s external storage is not big-endian float32", mapID)
		}
		scaling := table.child("scaling")
		if scaling.attr("expression") != "x" || scaling.attr("to_byte") != "x" {
			t.Fatalf("%s engineering-value workspace requires identity external scaling", mapID)
		}
		if mapID == "maf_bias" {
			value := math.Float32frombits(binary.BigEndian.Uint32(b.files["workspace.bin"][layout.Offset : layout.Offset+4]))
			if value != 11.25 {
				t.Fatalf("independent definition-guided decode = %g, want invented fixture value 11.25", value)
			}
		}
		if mapID == "base_spark_mt" || mapID == "learned_spark_mt" {
			if table.attr("type") != "3D" || table.attr("sizex") != "16" || table.attr("sizey") != "16" {
				t.Fatalf("%s dimensions do not match the independent fixture", mapID)
			}
			axes := make(map[string]independentXML)
			for _, axis := range table.Children {
				if axis.XMLName.Local == "table" {
					axes[axis.attr("type")] = axis
				}
			}
			for axisType, axisID := range map[string]string{"X Axis": "base_spark_map_index", "Y Axis": "base_spark_rpm_index"} {
				axis := axes[axisType]
				if independentHex(t, axis.attr("storageaddress")) != b.layouts[axisID].Offset || axis.attr("storagetype") != "float" {
					t.Fatalf("%s %s does not share the authoritative %s span", mapID, axisType, axisID)
				}
			}
		}
	}
	var ef independentXML
	if err := xml.Unmarshal(b.files["ecuflash.xml"], &ef); err != nil {
		t.Fatal(err)
	}
	if ef.XMLName.Local != "rom" {
		t.Fatalf("EcuFlash root = %q, want rom", ef.XMLName.Local)
	}
	if strings.TrimSpace(ef.child("romid").child("internalidstring").Text) != identity {
		t.Fatal("external definitions do not identify the same synthetic workspace")
	}
}
