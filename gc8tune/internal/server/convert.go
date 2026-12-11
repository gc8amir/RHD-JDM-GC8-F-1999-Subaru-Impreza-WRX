package server

import (
	"archive/zip"
	"bytes"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"

	"gc8tune/internal/convert"
)

// Conversion is a separate file workflow. It never takes the session lock,
// changes the open tune or draft, or opens a serial port. The regular Host,
// Origin and token guard protects these routes just like every other API.
func (sv *Server) hConvertExport(w http.ResponseWriter, r *http.Request) {
	source, ok := readBody(w, r, convert.MaxSourceSize)
	if !ok {
		return
	}
	workspace, summary, err := convert.Export(source)
	if err != nil {
		fail(w, http.StatusBadRequest, "The editor workspace could not be made: "+err.Error())
		return
	}
	w.Header().Set("X-GC8-Source-SHA256", summary.SourceSHA256)
	w.Header().Set("X-GC8-Workspace-ID", summary.WorkspaceID)
	conversionDownload(w, "gc8tune-editor-workspace.zip", workspace)
}

func (sv *Server) hConvertInspect(w http.ResponseWriter, r *http.Request) {
	files, ok := readConversionUpload(w, r, false)
	if !ok {
		return
	}
	review, err := convert.Inspect(files.workspace, files.edited)
	if err != nil {
		fail(w, http.StatusBadRequest, "The edited workspace could not be reviewed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, review)
}

func (sv *Server) hConvertImport(w http.ResponseWriter, r *http.Request) {
	files, ok := readConversionUpload(w, r, true)
	if !ok {
		return
	}
	if !files.confirmed || !conversionHash(files.reviewSHA256) {
		fail(w, http.StatusConflict, "Review these workspace files and confirm the listed changes before downloading the converted tune.")
		return
	}
	// Recompute from the submitted bytes. A review of another source, edited
	// file, or effective result cannot authorize this download. The core also
	// verifies the output by parsing it back before returning any .tune bytes.
	output, review, err := convert.Import(files.workspace, files.edited)
	if err != nil {
		fail(w, http.StatusBadRequest, "The edited workspace could not be converted: "+err.Error())
		return
	}
	if subtle.ConstantTimeCompare([]byte(files.reviewSHA256), []byte(review.ReviewSHA256)) != 1 {
		fail(w, http.StatusConflict, "These files no longer match the review. Preview the changed cells again before downloading.")
		return
	}
	archive, err := conversionResultZIP(output, review)
	if err != nil {
		fail(w, http.StatusInternalServerError, "The converted tune and report could not be packaged. No download was made.")
		return
	}
	w.Header().Set("X-GC8-Review-SHA256", review.ReviewSHA256)
	w.Header().Set("X-GC8-Output-SHA256", review.OutputSHA256)
	conversionDownload(w, "gc8tune-converted-tune.zip", archive)
}

type conversionUpload struct {
	workspace    []byte
	edited       []byte
	reviewSHA256 string
	confirmed    bool
}

// Stream the parts instead of letting ParseMultipartForm spill uploads onto
// disk. The whole request and each part have a separate cap. Names are fixed;
// a caller cannot silently replace one part by repeating its field name.
func readConversionUpload(w http.ResponseWriter, r *http.Request, importing bool) (conversionUpload, bool) {
	var out conversionUpload
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/form-data" {
		fail(w, http.StatusBadRequest, "Choose the original workspace ZIP and the edited workspace BIN.")
		return out, false
	}
	const overhead = 64 << 10
	r.Body = http.MaxBytesReader(w, r.Body, int64(convert.MaxZIPSize+convert.MaxEditedSize+overhead))
	reader, err := r.MultipartReader()
	if err != nil {
		fail(w, http.StatusBadRequest, "The uploaded files could not be read.")
		return out, false
	}
	seen := map[string]bool{}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			conversionUploadError(w, err)
			return out, false
		}
		name := part.FormName()
		limit := 0
		switch name {
		case "workspace":
			limit = convert.MaxZIPSize
		case "edited":
			limit = convert.MaxEditedSize
		case "reviewSHA256":
			if importing {
				limit = 64
			}
		case "confirmed":
			if importing {
				limit = 5
			}
		}
		if limit == 0 || seen[name] {
			fail(w, http.StatusBadRequest, "The upload must contain each requested file and review field exactly once, with no other fields.")
			return out, false
		}
		seen[name] = true
		data, err := io.ReadAll(io.LimitReader(part, int64(limit)+1))
		if err != nil {
			conversionUploadError(w, err)
			return out, false
		}
		if len(data) > limit {
			fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("The %s upload exceeds its %d-byte limit.", name, limit))
			return out, false
		}
		if err := part.Close(); err != nil {
			conversionUploadError(w, err)
			return out, false
		}
		switch name {
		case "workspace":
			out.workspace = data
		case "edited":
			out.edited = data
		case "reviewSHA256":
			out.reviewSHA256 = string(data)
		case "confirmed":
			out.confirmed = string(data) == "true"
		}
	}
	if len(out.workspace) == 0 || len(out.edited) == 0 {
		fail(w, http.StatusBadRequest, "Both the original workspace ZIP and the edited workspace BIN are required and must contain data.")
		return out, false
	}
	return out, true
}

func conversionUploadError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(w, http.StatusRequestEntityTooLarge, "The workspace upload is too large.")
		return
	}
	// Do not include filenames or multipart parser internals in this message.
	// Core validation errors are reported separately after the upload succeeds.
	fail(w, http.StatusBadRequest, "The uploaded files are incomplete or could not be read.")
}

func conversionHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func conversionDownload(w http.ResponseWriter, name string, data []byte) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

func conversionResultZIP(output []byte, review *convert.Review) ([]byte, error) {
	report, err := json.MarshalIndent(review, "", "  ")
	if err != nil {
		return nil, err
	}
	const instructions = `gc8tune converter result

converted.tune is a projectLAMBDA tune file, made from the source embedded
in your original editor workspace. conversion-review.json records every
requested and resulting changed cell and the source, edited and output
SHA-256 hashes, plus static map findings against the source. Keep the report
with the tune. Read every finding; this conversion does not analyse drive logs.

The editor workspace BIN is synthetic. It is not a native ECU ROM image
and must never be used for ECU programming. This converter performs no ECU
operation. It does not certify that your calibration changes suit the engine.

Open converted.tune in projectLAMBDA and read its log window. If a map is
replaced with factory values or a cell is rejected, stop and investigate.
Compare the changed cells with the review. Save under a new name in Lambda
and compare that saved file before deciding how to use the tune. Keep the
previous tune. No flash-ready claim is made by a successful conversion.

This conversion did not modify the current tune, draft, or reference that
was open in gc8tune. Downloaded files are saved by your browser.
`
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{"converted.tune", output},
		{"conversion-review.json", append(report, '\n')},
		{"README.txt", []byte(instructions)},
	} {
		h := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		h.SetMode(0o600)
		writer, err := z.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := writer.Write(entry.data); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
