package convert

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/defs"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// These are deliberately invented data. They do not represent a calibration
// for a vehicle and contain no numbers taken from vendor tune files.
func coreSource(t *testing.T, maps ...map[string]any) []byte {
	t.Helper()
	doc := map[string]any{
		".cal_id": "AE481", ".rom_id": "1604680405", ".car_id": "subaru_gc8f_wrx", ".version": "invented-fixture",
		".meta": map[string]any{"Author": "converter unit test", "Comments": "invented test numbers", "extra": []any{nil, false, "λ"}},
		"maps":  maps, "unknown": map[string]any{"retain": "all these bytes"},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(raw, '\n')
}

func coreMap(id, units string, rows ...string) map[string]any {
	return map[string]any{"id": id, "units": units, "data": rows}
}

func TestExportDeterminismAndSelfHash(t *testing.T) {
	source := coreSource(t, coreMap("maf_bias", "g/s", "11.25"))
	a, sa, err := Export(source)
	if err != nil {
		t.Fatal(err)
	}
	b, sb, err := Export(bytes.Clone(source))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) || sa.WorkspaceID != sb.WorkspaceID {
		t.Fatal("same exact source produced different packages")
	}
	loaded, err := loadBundle(a)
	if err != nil {
		t.Fatal(err)
	}
	manifest := loaded.manifest
	want := manifest.ManifestSHA256
	manifest.ManifestSHA256 = ""
	encoded, err := canonical(manifest)
	if err != nil || digest(encoded) != want {
		t.Fatal("manifest self-hash does not follow the documented blank-field rule")
	}
	if manifest.Flashable || !manifest.Synthetic || len(loaded.files["workspace.bin"]) != (1<<20)+257 {
		t.Fatal("workspace does not identify itself as a nonnative synthetic file")
	}
	changedMetadata := bytes.Replace(source, []byte("all these bytes"), []byte("different metadata"), 1)
	_, other, err := Export(changedMetadata)
	if err != nil || other.WorkspaceID == sa.WorkspaceID {
		t.Fatal("workspace identity did not bind exact non-map source data")
	}
}

func TestRejectedInputsAndConservativeMapLocks(t *testing.T) {
	valid := coreSource(t, coreMap("maf_bias", "g/s", "11.25"))
	for name, source := range map[string][]byte{
		"empty":         nil,
		"size":          make([]byte, MaxSourceSize+1),
		"demonstration": bytes.Replace(valid, []byte("invented test numbers"), []byte(sim.Marker), 1),
		"duplicate map": coreSource(t, coreMap("maf_bias", "g/s", "11.25"), coreMap("maf_bias", "g/s", "12.75")),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := Export(source); err == nil {
				t.Fatal("source requiring refusal was exported")
			}
		})
	}
	for name, m := range map[string]map[string]any{
		"wrong shape":        coreMap("maf_bias", "g/s", "11.25, 12.75"),
		"wrong units":        coreMap("maf_bias", "fixture", "11.25"),
		"missing units":      {"id": "wideband_enable", "data": []string{"0"}},
		"null units":         {"id": "wideband_enable", "units": nil, "data": []string{"0"}},
		"sentinel":           coreMap("maf_bias", "g/s", "inf"),
		"too precise":        coreMap("maf_bias", "g/s", "11.2500000000000"),
		"out of float range": coreMap("maf_bias", "g/s", "999999999999999999999999999999999999999999.0"),
		"unsupported token":  coreMap("maf_bias", "g/s", "NaN"),
		"invalid flag":       coreMap("wideband_enable", "", "2"),
	} {
		t.Run(name, func(t *testing.T) {
			bundle, err := build(coreSource(t, m))
			if err != nil {
				t.Fatal(err)
			}
			layout := bundle.manifest.Maps[0]
			if layout.Editable || layout.LockReason == "" || bundle.manifest.Summary.LockedMaps != 1 {
				t.Fatalf("unsupported map was editable: %+v", layout)
			}
			for _, name := range []string{"romraider.xml", "ecuflash.xml"} {
				if bytes.Contains(bundle.files[name], []byte("storageaddress=")) || bytes.Contains(bundle.files[name], []byte("<table ")) {
					t.Fatalf("locked-only source emitted an editable table in %s", name)
				}
			}
		})
	}
}

func TestInvisibleEditRejectedAndReviewHashStable(t *testing.T) {
	source := coreSource(t, coreMap("maf_bias", "g/s", "11.25"))
	archive, _, err := Export(source)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadBundle(archive)
	if err != nil {
		t.Fatal(err)
	}
	image := bytes.Clone(b.files["workspace.bin"])
	at := b.manifest.Maps[0].Offset
	binary.BigEndian.PutUint32(image[at:], math.Float32bits(11.2501))
	if _, err := Inspect(archive, image); err == nil || !strings.Contains(err.Error(), "disappears") {
		t.Fatalf("a binary-only edit disappearing at source precision was not refused: %v", err)
	}
	binary.BigEndian.PutUint32(image[at:], math.Float32bits(12.75))
	inspected, err := Inspect(archive, image)
	if err != nil {
		t.Fatal(err)
	}
	_, imported, err := Import(archive, image)
	if err != nil {
		t.Fatal(err)
	}
	if inspected.ReviewSHA256 != imported.ReviewSHA256 || inspected.OutputSHA256 != imported.OutputSHA256 {
		t.Fatal("Inspect and Import disagree about the same contents")
	}
	want := imported.ReviewSHA256
	imported.ReviewSHA256 = ""
	encoded, err := canonical(imported)
	if err != nil || digest(encoded) != want {
		t.Fatal("review hash does not bind the documented report contents")
	}
}

func TestFallbackAxesAreOrdinalAndFixedAxesAreImmutable(t *testing.T) {
	dm := defs.AE481().Map("wg_base")
	rows := make([]string, dm.Rows())
	for i := range rows {
		rows[i] = strings.TrimSuffix(strings.Repeat("13.0, ", dm.Cols()), ", ")
	}
	source := coreSource(t, coreMap("wg_base", dm.Units, rows...))
	archive, _, err := Export(source)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadBundle(archive)
	if err != nil {
		t.Fatal(err)
	}
	m := b.manifest.Maps[0]
	for _, axis := range []*AxisLayout{m.XAxis, m.YAxis} {
		if axis == nil || !axis.Ordinal || axis.Editable || !strings.Contains(axis.Name, "Ordinal") {
			t.Fatalf("missing physical axis was not an explicit immutable ordinal: %+v", axis)
		}
		image := bytes.Clone(b.files["workspace.bin"])
		image[axis.Offset] ^= 1
		if _, err := Inspect(archive, image); err == nil {
			t.Fatal("altered generated ordinal axis was accepted")
		}
	}
	// A fixed physical axis comes from the existing map definition. Test
	// values in the map itself remain entirely invented.
	dm = defs.AE481().Map("maf_scale")
	row := strings.TrimSuffix(strings.Repeat("31.25, ", dm.Cols()), ", ")
	archive, _, err = Export(coreSource(t, coreMap("maf_scale", dm.Units, row)))
	if err != nil {
		t.Fatal(err)
	}
	b, err = loadBundle(archive)
	if err != nil {
		t.Fatal(err)
	}
	axis := b.manifest.Maps[0].XAxis
	if axis == nil || axis.Ordinal || axis.Kind != "fixed" || axis.Editable {
		t.Fatalf("verified fixed physical axis was not represented faithfully: %+v", axis)
	}
	image := bytes.Clone(b.files["workspace.bin"])
	image[axis.Offset] ^= 1
	if _, err := Inspect(archive, image); err == nil {
		t.Fatal("altered fixed physical axis was accepted")
	}
}

func TestReverseVerificationRejectsUndeclaredMetadataChange(t *testing.T) {
	source, err := tune.Parse(coreSource(t, coreMap("maf_bias", "g/s", "11.25")))
	if err != nil {
		t.Fatal(err)
	}
	draft := source.Clone()
	if err := draft.SetMeta("Comments", "an undeclared replacement"); err != nil {
		t.Fatal(err)
	}
	if err := verifyOutput(source, draft, nil); err == nil {
		t.Fatal("a metadata-only difference escaped numeric change verification")
	}
}
