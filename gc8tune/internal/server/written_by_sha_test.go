package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/model"
)

// A page names a written draft by the SHA-256 of its file: in the link that
// saves a copy of it and in the round-trip check. It used to name it by its
// place in the list of written drafts. That list starts again when the
// current tune is opened again, so a link kept from before (a second tab,
// a page that was not reloaded) then named whatever draft was written into
// the same place next, and the program sent that one under the old link.

// download asks for a written draft the way a link of the page does.
func (a *app) download(query string) (code int, body []byte, disposition string) {
	a.t.Helper()
	req, err := http.NewRequest("GET", a.ts.URL+"/api/draft/download"+query, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("X-GC8-Token", "test-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return resp.StatusCode, body, resp.Header.Get("Content-Disposition")
}

// writeNamed changes one cell of the base ignition map by the given amount
// and writes the draft under the given name.
func writeNamed(t *testing.T, a *app, name string, by float64) writtenDraft {
	t.Helper()
	addTo(t, a, model.SparkBase, [][2]int{{9, 9}}, by)
	var ans struct {
		Result writeResult `json:"result"`
	}
	a.must("POST", "/api/draft/write", map[string]any{"name": name, "ack": true, "ackKey": a.ackKey()}, &ans)
	if ans.Result.Draft.SHA == "" || filepath.Base(ans.Result.Draft.Path) != name+".tune" {
		t.Fatalf("writing %s: %+v", name, ans.Result.Draft)
	}
	return ans.Result.Draft
}

// refusedText returns what a refusal says. The program answers a refusal
// with {"error": "..."}.
func refusedText(t *testing.T, body []byte) string {
	t.Helper()
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatalf("a refusal that is not JSON: %v\n%.200s", err, body)
	}
	return e.Error
}

func TestALinkToAWrittenDraftGivesThatDraftOrNothing(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	first := writeNamed(t, a, "first", -1)
	second := writeNamed(t, a, "second", -1)
	if first.SHA == second.SHA {
		t.Fatal("the two drafts hold the same bytes; the test needs two different ones")
	}
	// Each link gives the file it names, whichever was written last.
	for _, d := range []writtenDraft{first, second} {
		code, body, disp := a.download("?sha=" + d.SHA)
		if code != 200 || sha(body) != d.SHA {
			t.Errorf("the link of %s answered %d with %d bytes of SHA-256 %s, want the draft itself (%s)", filepath.Base(d.Path), code, len(body), sha(body), d.SHA)
		}
		if !strings.Contains(disp, filepath.Base(d.Path)) {
			t.Errorf("the link of %s is sent under the name %q", filepath.Base(d.Path), disp)
		}
	}

	// The current tune is opened again and another draft is written. It
	// stands where the first one stood in the list.
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	third := writeNamed(t, a, "third", -3)
	if third.SHA == first.SHA || third.SHA == second.SHA {
		t.Fatal("the third draft holds the bytes of an earlier one; the test needs another one")
	}
	if code, body, _ := a.download("?sha=" + third.SHA); code != 200 || sha(body) != third.SHA {
		t.Errorf("the link of the third draft answered %d (SHA-256 %s)", code, sha(body))
	}
	// The links from before name drafts that are not listed any more. They
	// give nothing, and say so; they never give another draft.
	for _, d := range []writtenDraft{first, second} {
		code, body, _ := a.download("?sha=" + d.SHA)
		if code != 404 {
			t.Errorf("the old link of %s answered %d, want 404", filepath.Base(d.Path), code)
		}
		if sha(body) == third.SHA || bytes.Contains(body, []byte(`"maps"`)) {
			t.Errorf("the old link of %s sent a tune (SHA-256 %s)", filepath.Base(d.Path), sha(body))
			continue
		}
		msg := refusedText(t, body)
		for _, want := range []string{"lists no written draft with this SHA-256", "still in the drafts folder", "Nothing was sent"} {
			if !strings.Contains(msg, want) {
				t.Errorf("the old link of %s does not say %q: %q", filepath.Base(d.Path), want, msg)
			}
		}
	}
	// A link of the kind the page used to draw (a place in the list), a
	// link without anything, and one that names no draft at all.
	for _, c := range []struct {
		query string
		code  int
		says  string
	}{
		{"?i=0", 400, "does not say which written draft"},
		{"", 400, "does not say which written draft"},
		{"?sha=", 400, "does not say which written draft"},
		{"?sha=0000", 404, "lists no written draft"},
		{"?sha=" + strings.ToUpper(third.SHA), 404, "lists no written draft"},
		{"?sha=" + third.SHA[:8], 404, "lists no written draft"},
		{"?sha=" + third.SHA + "0", 404, "lists no written draft"},
		{"?i=0&sha=" + first.SHA, 404, "lists no written draft"},
	} {
		code, body, _ := a.download(c.query)
		if code != c.code {
			t.Errorf("download%s answered %d, want %d", c.query, code, c.code)
		}
		if bytes.Contains(body, []byte(`"maps"`)) {
			t.Errorf("download%s sent a tune", c.query)
			continue
		}
		if msg := refusedText(t, body); !strings.Contains(msg, c.says) || !strings.Contains(msg, "Nothing was sent") {
			t.Errorf("download%s: %q", c.query, msg)
		}
	}
}

// The answer to a write names the draft by what it is (path, SHA-256) and
// carries no place in a list for a page to keep.
func TestTheAnswerToAWriteCarriesNoPlaceInAList(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	addTo(t, a, model.SparkBase, [][2]int{{9, 9}}, -1)
	var ans struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	a.must("POST", "/api/draft/write", map[string]any{"name": "one", "ack": true, "ackKey": a.ackKey()}, &ans)
	if _, ok := ans.Result["draft"]; !ok {
		t.Fatalf("the answer names no draft: %v", ans.Result)
	}
	for _, k := range []string{"index", "i", "place", "n"} {
		if _, ok := ans.Result[k]; ok {
			t.Errorf("the answer to a write carries %q", k)
		}
	}
}

func TestTheRoundTripCheckComparesWithTheDraftItNames(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	type answer struct {
		Identical bool   `json:"identical"`
		Count     int    `json:"count"`
		Against   string `json:"against"`
	}
	// Before any draft is written there is nothing to compare with.
	if code, msg := a.errorOf("POST", "/api/roundtrip?sha=abc", plainTune()); code != 422 || !strings.Contains(msg, "write a draft first") {
		t.Errorf("round trip before any draft: %d %q", code, msg)
	}
	first := writeNamed(t, a, "first", -1)
	second := writeNamed(t, a, "second", -1)
	bytesOf := func(d writtenDraft) []byte {
		code, body, _ := a.download("?sha=" + d.SHA)
		if code != 200 {
			t.Fatalf("download of %s: %d", d.Path, code)
		}
		return body
	}
	one, two := bytesOf(first), bytesOf(second)
	for _, c := range []struct {
		against   writtenDraft
		file      []byte
		identical bool
		what      string
	}{
		{first, one, true, "the first draft against itself"},
		{second, two, true, "the second draft against itself"},
		{first, two, false, "the second file against the first draft"},
		{second, one, false, "the first file against the second draft"},
	} {
		var got answer
		a.must("POST", "/api/roundtrip?sha="+c.against.SHA, c.file, &got)
		if got.Identical != c.identical || (got.Count == 0) != c.identical || got.Against != filepath.Base(c.against.Path) {
			t.Errorf("%s: identical %v with %d cell(s) against %q, want identical %v against %q", c.what, got.Identical, got.Count, got.Against, c.identical, filepath.Base(c.against.Path))
		}
	}
	// A request that does not say which draft is not compared with the
	// last one: the page that asks may show another.
	for _, q := range []string{"", "?i=0", "?sha="} {
		if code, msg := a.errorOf("POST", "/api/roundtrip"+q, two); code != 422 || !strings.Contains(msg, "does not say which written draft") || !strings.Contains(msg, "Nothing was compared") {
			t.Errorf("round trip%s: %d %q", q, code, msg)
		}
	}
	// After the current tune was opened again the drafts from before are
	// not listed; a page from before is told so.
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	third := writeNamed(t, a, "third", -3)
	if code, msg := a.errorOf("POST", "/api/roundtrip?sha="+first.SHA, one); code != 422 || !strings.Contains(msg, "lists no written draft with this SHA-256") || !strings.Contains(msg, "Nothing was compared") {
		t.Errorf("round trip against a draft from before: %d %q", code, msg)
	}
	var got answer
	a.must("POST", "/api/roundtrip?sha="+third.SHA, bytesOf(third), &got)
	if !got.Identical || got.Against != "third.tune" {
		t.Errorf("round trip of the third draft: %+v", got)
	}
}
