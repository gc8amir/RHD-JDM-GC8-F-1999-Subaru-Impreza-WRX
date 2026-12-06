package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What the page does in a browser is checked with a browser (see
// docs/reviews/2026-12-06-chatgpt/checks). These tests read the page's
// scripts and hold on to the few lines those checks stand on, so that a
// change which takes one of them out is noticed without a browser.

func pageScript(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("web", "js", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// bodyOf returns the text of the function or arrow function that begins at
// the given line start, up to the brace that closes it.
func bodyOf(t *testing.T, src, start string) string {
	t.Helper()
	at := strings.Index(src, start)
	if at < 0 {
		t.Fatalf("the script has no %q", start)
	}
	open := strings.Index(src[at:], "{")
	if open < 0 {
		t.Fatalf("%q opens no block", start)
	}
	depth := 0
	for i := at + open; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return src[at : i+1]
			}
		}
	}
	t.Fatalf("%q is not closed", start)
	return ""
}

// The maps screen keeps apart the map that is chosen (in the list, in the
// address) and the map that is drawn. After another map is chosen, the one
// before stays on the screen until the answer for the new one is in. The
// screen used to send an edit under the id of the chosen map with the cells
// of the drawn one: with a slow answer, a value set in the table that was
// still on the screen went into the other map. Everything the screen sends
// or asks for now goes by the map that is drawn, nothing is changed while
// the two differ, and an answer that is not for the last request is dropped.
func TestTheMapsScreenSendsAndAsksByTheMapItShows(t *testing.T) {
	src := pageScript(t, "views/maps.js")

	// Every request that changes the draft names the drawn map and the
	// revision that came with it, together.
	for path, want := range map[string]int{"/api/edit": 2, "/api/revert": 1} {
		call := "api.post('" + path + "', {"
		rest, n := src, 0
		for {
			at := strings.Index(rest, call)
			if at < 0 {
				break
			}
			n++
			rest = rest[at+len(call):]
			end := strings.Index(rest, "}));")
			if end < 0 {
				t.Fatalf("a request to %s does not end", path)
			}
			body := rest[:end]
			if !strings.HasPrefix(strings.TrimSpace(body), "mapId: mv.info.id,") {
				t.Errorf("a request to %s does not begin with the id of the map that is drawn: {%s}", path, body)
			}
			if !strings.HasSuffix(strings.TrimSpace(body), "rev: mv.rev") {
				t.Errorf("a request to %s does not end with the revision the drawn map came with: {%s}", path, body)
			}
		}
		if n != want {
			t.Errorf("%d request(s) to %s in maps.js, %d looked at when this test was written: look at the new one", n, path, want)
		}
	}
	if n := strings.Count(src, "api.post("); n != 3 {
		t.Errorf("maps.js sends %d requests that change something; this test knows three (two edits, one revert)", n)
	}
	for _, never := range []string{"{ mapId,", "{mapId,", "mapId: mapId", "encodeURIComponent(mapId)}&logs"} {
		if strings.Contains(src, never) {
			t.Errorf("maps.js sends the id of the chosen map somewhere: %q", never)
		}
	}

	// The driving is placed on the drawn map as well.
	trace := bodyOf(t, src, "    async function loadTrace() {")
	for _, want := range []string{"const shown = mv.info.id;", "const key = shown + '|'", "/api/trace?map=${encodeURIComponent(shown)}"} {
		if !strings.Contains(trace, want) {
			t.Errorf("loadTrace lacks %q", want)
		}
	}
	if strings.Contains(trace, "mapId") {
		t.Errorf("loadTrace uses the chosen map")
	}

	// Only the answer to the last request for a map is drawn.
	load := bodyOf(t, src, "    async function loadMap(keepSelection) {")
	ask := strings.Index(load, "const ask = ++mapAsk;")
	get := strings.Index(load, "await api.get('/api/map?id=' + encodeURIComponent(mapId))")
	drop := strings.Index(load, "if (dead || ask !== mapAsk) return;")
	draw := strings.Index(load, "mv = got;")
	if ask < 0 || get < 0 || drop < 0 || draw < 0 || !(ask < get && get < drop && drop < draw) {
		t.Errorf("loadMap must count its request, wait for the answer, drop one that is not for the last request, and only then draw (found at %d, %d, %d, %d)", ask, get, drop, draw)
	}
	if n := strings.Count(src, "mv = got;"); n != 1 {
		t.Errorf("the drawn map is replaced in %d places; loadMap is the one that checks the answer", n)
	}

	// While another map is on its way, nothing is changed.
	if !strings.Contains(src, "const switching = () => !!mv && mv.info.id !== mapId;") {
		t.Errorf("maps.js does not say when the drawn map is not the chosen one")
	}
	editable := bodyOf(t, src, "    const editable = () => {")
	if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(editable, "    const editable = () => {")), "if (switching()) return stillLoading;") {
		t.Errorf("editable() must refuse first of all while another map is being loaded:\n%s", editable)
	}
	for _, fn := range []string{"    async function send(cellValues, label) {", "    async function nudge(n) {", "    function beginEdit(initial) {"} {
		body := bodyOf(t, src, fn)
		why := strings.Index(body, "const why = editable();")
		stop := strings.Index(body, "if (why) { app.toast('info', why); return; }")
		post := strings.Index(body, "api.post(")
		if why < 0 || stop < why || (post >= 0 && post < stop) {
			t.Errorf("%s must ask editable() and stop before it does anything", strings.TrimSpace(fn))
		}
	}
	revert := bodyOf(t, src, "    async function revert() {")
	stop := strings.Index(revert, "if (switching()) { app.toast('info', stillLoading); return; }")
	if post := strings.Index(revert, "api.post("); stop < 0 || post < stop {
		t.Errorf("revert() must stop while another map is being loaded, before it sends anything")
	}
	css, err := os.ReadFile(filepath.Join("web", "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".maps-main.switching > * { pointer-events: none;") {
		t.Errorf("the style sheet does not take the pointer away from a map that is being replaced")
	}
}

// A written draft is named by the SHA-256 of its file in every link and
// request of the page, never by its place in a list.
func TestThePageNamesAWrittenDraftByItsSHA256(t *testing.T) {
	api := pageScript(t, "api.js")
	if !strings.Contains(api, "`/api/draft/download?sha=${encodeURIComponent(sha256)}&t=${encodeURIComponent(token)}`") {
		t.Errorf("api.js does not build the download link from the SHA-256 of the draft")
	}
	review := pageScript(t, "views/review.js")
	if !strings.Contains(review, "fetch(`/api/roundtrip?sha=${encodeURIComponent(sha256)}`") {
		t.Errorf("review.js does not name the draft of the round-trip check by its SHA-256")
	}
	if n := strings.Count(review, "api.downloadURL("); n != 2 || strings.Count(review, "api.downloadURL(last.draft.sha256)")+strings.Count(review, "api.downloadURL(w.sha256)") != 2 {
		t.Errorf("review.js draws %d download link(s); each one must be built from the SHA-256 of its draft", n)
	}
	if n := strings.Count(review, "roundTripBox("); n != 3 || strings.Count(review, "roundTripBox(last.draft.sha256)")+strings.Count(review, "roundTripBox(w.sha256)") != 2 {
		t.Errorf("review.js draws the round-trip check in %d place(s); each one must be given the SHA-256 of its draft", n-1)
	}
	for name, src := range map[string]string{"api.js": api, "views/review.js": review} {
		for _, never := range []string{"?i=", "&i=", ".index", "written[", "(w, i)", "{ w, i }"} {
			if strings.Contains(src, never) {
				t.Errorf("%s still names a written draft by its place in a list: %q", name, never)
			}
		}
	}
}
