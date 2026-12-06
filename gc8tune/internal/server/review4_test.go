package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/tune"
)

// Tests for the findings of the fourth review run in what guards the draft
// and the written file.

// addTo adds an amount to cells of a map of the draft, as a screen that is
// up to date would.
func addTo(t *testing.T, a *app, id string, cells [][2]int, by float64) {
	t.Helper()
	var mv testMap
	a.must("GET", "/api/map?id="+id, nil, &mv)
	var out []map[string]any
	for _, rc := range cells {
		out = append(out, map[string]any{"r": rc[0], "c": rc[1], "v": *mv.Draft.Value[rc[0]][rc[1]] + by})
	}
	a.must("POST", "/api/edit", map[string]any{"mapId": id, "cells": out}, nil)
}

type lintView struct {
	Findings []struct {
		Severity string `json:"severity"`
		Title    string `json:"title"`
		Detail   string `json:"detail"`
	} `json:"findings"`
	AckKey string `json:"ackKey"`
	Rev    int    `json:"rev"`
}

func (l lintView) serious() (out []string) {
	for _, f := range l.Findings {
		if f.Severity == "danger" {
			out = append(out, f.Title+" | "+f.Detail)
		}
	}
	return out
}

type staleAnswer struct {
	Error string `json:"error"`
	Stale bool   `json:"stale"`
	State *struct {
		Draft struct {
			Rev     int `json:"rev"`
			Changes int `json:"changes"`
		} `json:"draft"`
	} `json:"state"`
}

func draftFiles(t *testing.T, a *app) (names []string) {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(a.dir, "data", "drafts"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// A step that changes the draft or writes it counts only when it comes from
// a screen that shows the draft as it is. Two windows on the same program
// are the usual way to get a screen that does not: one of them is then out
// of date until it asks for something.
//
// The other window can have changed the draft by an edit, or by loading the
// demonstration and opening the tune again. The demonstration starts a new
// session; the revisions of the draft go on from where they were, so the
// revision the first window was drawn from does not come round again after
// as many steps as that window had seen.
func TestStepFromAScreenThatIsOutOfDateIsRefused(t *testing.T) {
	var block [][2]int
	for r := 9; r <= 11; r++ {
		for c := 11; c <= 13; c++ {
			block = append(block, [2]int{r, c})
		}
	}
	for _, way := range []struct {
		name    string
		windowB func(t *testing.T, a *app)
		changes int // cells in which the draft of window B differs from the current tune
	}{
		// Window B adds 2.5 degrees to nine cells of the base spark map.
		{"an edit in window B", func(t *testing.T, a *app) {
			addTo(t, a, "base_spark_mt", block, 2.5)
		}, 19},
		// Window B loads the demonstration, opens the same tune again and
		// makes the same change: three steps, as many as window A had seen.
		{"the demonstration in window B", func(t *testing.T, a *app) {
			a.must("POST", "/api/demo", nil, nil)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			addTo(t, a, "base_spark_mt", block, 2.5)
		}, 18},
	} {
		t.Run(way.name, func(t *testing.T) {
			a := newApp(t)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			a.must("POST", "/api/edit", map[string]any{"mapId": "rev_limit", "cells": []map[string]any{{"r": 0, "c": 0, "v": 7000.0}}}, nil)
			a.must("POST", "/api/edit", map[string]any{"mapId": "rev_limit", "cells": []map[string]any{{"r": 0, "c": 0, "v": 7050.0}}}, nil)

			// Window A draws the Review screen: one changed cell, nothing serious.
			var shown lintView
			a.must("GET", "/api/lint", nil, &shown)
			var diff struct {
				Maps []struct {
					ID    string            `json:"id"`
					Cells []json.RawMessage `json:"cells"`
				} `json:"maps"`
				Rev int `json:"rev"`
			}
			a.must("GET", "/api/diff", nil, &diff)
			if len(diff.Maps) != 1 || len(diff.Maps[0].Cells) != 1 || len(shown.serious()) != 0 || diff.Rev != shown.Rev || shown.Rev != a.rev() {
				t.Fatalf("window A: %d maps, serious %v, revisions %d and %d, state %d", len(diff.Maps), shown.serious(), diff.Rev, shown.Rev, a.rev())
			}

			way.windowB(t, a)
			var before testMap
			a.must("GET", "/api/map?id=base_spark_mt", nil, &before)
			now := a.rev()
			if now == shown.Rev {
				t.Errorf("after %s the draft stands at revision %d, the revision window A was drawn from; its steps would be taken for steps from a screen that shows the draft as it is", way.name, now)
			}

			// Every step window A can still ask for is refused, changes nothing,
			// and comes back with the state to draw.
			steps := []struct {
				name string
				path string
				body map[string]any
			}{
				{"write", "/api/draft/write", map[string]any{"name": "from-window-a"}},
				{"edit", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 9, "c": 11, "v": 20.0}}}},
				{"step up", "/api/edit", map[string]any{"mapId": "base_spark_mt", "nudge": 1, "cells": []map[string]any{{"r": 9, "c": 11, "v": 0}}}},
				{"undo", "/api/undo", map[string]any{}},
				{"redo", "/api/redo", map[string]any{}},
				{"revert", "/api/revert", map[string]any{"mapId": "base_spark_mt"}},
				{"accept", "/api/autotune/apply", map[string]any{"module": "maf", "run": 1}},
			}
			for _, old := range []any{shown.Rev, nil, -1, now + 1} {
				for _, s := range steps {
					body := map[string]any{}
					for k, v := range s.body {
						body[k] = v
					}
					label := fmt.Sprintf("%s with revision %v", s.name, old)
					if old == nil {
						// No revision at all: the helper would put the current one
						// in, so the body goes as text.
						raw, _ := json.Marshal(body)
						var ans staleAnswer
						if code := a.call("POST", s.path, json.RawMessage(raw), &ans); code != 409 || !ans.Stale || ans.State == nil || !strings.Contains(ans.Error, "does not say which state") {
							t.Errorf("%s: %d %+v", label, code, ans)
						}
						continue
					}
					body["rev"] = old
					var ans staleAnswer
					code := a.call("POST", s.path, body, &ans)
					if code != 409 || !ans.Stale || !strings.Contains(ans.Error, "changed since this screen was drawn") {
						t.Errorf("%s, sent from window A after %s: answered %d %q, not refused as out of date", label, way.name, code, ans.Error)
						continue
					}
					if ans.State == nil || ans.State.Draft.Rev != now || ans.State.Draft.Changes != way.changes {
						t.Errorf("%s: the answer does not carry the state to draw: %+v", label, ans.State)
					}
				}
			}
			if got := a.rev(); got != now {
				t.Errorf("the refused steps moved the draft from revision %d to %d", now, got)
			}
			var after testMap
			a.must("GET", "/api/map?id=base_spark_mt", nil, &after)
			if fmt.Sprint(after.Draft.Text) != fmt.Sprint(before.Draft.Text) {
				t.Error("a refused step changed the base spark map")
			}
			if names := draftFiles(t, a); len(names) != 0 {
				t.Fatalf("a refused write left files: %v", names)
			}

			// From a screen that shows the draft as it is, the same write goes
			// through, and the file holds what that screen lists.
			a.must("GET", "/api/lint", nil, &shown)
			var wr struct {
				Result struct {
					Draft struct {
						Path  string `json:"path"`
						Cells int    `json:"cells"`
					} `json:"draft"`
				} `json:"result"`
			}
			a.must("POST", "/api/draft/write", map[string]any{"name": "from-window-a", "rev": shown.Rev, "ack": true, "ackKey": shown.AckKey}, &wr)
			if wr.Result.Draft.Cells != way.changes {
				t.Errorf("the written draft holds %d changed cells, want %d", wr.Result.Draft.Cells, way.changes)
			}
		})
	}
}

// Accepting sends cell positions, not values. It counts only for the result
// the screen showed: an analysis that was run again since holds other values
// in the same cells.
func TestAcceptIsForTheResultTheScreenShowed(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) < 2 {
		t.Fatal("the demonstration has fewer than two drives")
	}
	type runView struct {
		testProposal
		View struct {
			Run int `json:"run"`
			Rev int `json:"rev"`
		} `json:"view"`
	}
	// Window A runs the airflow analysis over all drives and shows it.
	var first testProposal
	a.must("POST", "/api/autotune/run", map[string]any{"module": "maf"}, &first)
	var shownA runView
	a.must("GET", "/api/autotune/proposal?module=maf", nil, &shownA)
	if shownA.View.Run == 0 || shownA.View.Rev != a.rev() {
		t.Fatalf("the view of a result names run %d and revision %d (the draft is at %d)", shownA.View.Run, shownA.View.Rev, a.rev())
	}
	// Window B runs it again over one drive.
	var second testProposal
	a.must("POST", "/api/autotune/run", map[string]any{"module": "maf", "logs": []int{st.Logs[0].ID}}, &second)
	var shownB runView
	a.must("GET", "/api/autotune/proposal?module=maf", nil, &shownB)
	if shownB.View.Run == shownA.View.Run {
		t.Fatal("a second run has the number of the first")
	}
	differ := 0
	for i, mc := range first.View.Proposal.Maps {
		for j, c := range mc.Cells {
			if i < len(second.View.Proposal.Maps) && j < len(second.View.Proposal.Maps[i].Cells) && second.View.Proposal.Maps[i].Cells[j].New != c.New {
				differ++
			}
		}
	}
	if differ == 0 {
		t.Fatal("the two runs suggest the same values; the test needs them to differ")
	}

	// "Accept everything" in window A, which still shows the first result.
	rev := a.rev()
	for _, run := range []any{shownA.View.Run, nil, 0} {
		body := map[string]any{"module": "maf", "rev": rev}
		if run != nil {
			body["run"] = run
		}
		raw, _ := json.Marshal(body)
		var ans staleAnswer
		if code := a.call("POST", "/api/autotune/apply", json.RawMessage(raw), &ans); code != 409 || !ans.Stale || ans.State == nil || !strings.Contains(ans.Error, "was run again") {
			t.Errorf("accept for run %v: %d %+v", run, code, ans)
		}
	}
	if a.rev() != rev {
		t.Fatal("a refused accept changed the draft")
	}
	// For the result the program holds, it goes through.
	var res testProposal
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "maf", "rev": rev, "run": shownB.View.Run}, &res)
	if len(res.Result.Changes) == 0 {
		t.Error("accepting the result on screen wrote nothing")
	}
	// A request for an analysis that was never run still gets the plain answer.
	if code, msg := a.errorOf("POST", "/api/autotune/apply", map[string]any{"module": "fuel"}); code != 422 || !strings.Contains(msg, "run the analysis first") {
		t.Errorf("accept without a result: %d %q", code, msg)
	}

	// Window B loads the demonstration again, which starts a new session,
	// and runs the analysis over one drive there. Window A still shows its
	// first result. The numbers go on from where they were, so neither its
	// revision nor its result number names anything in the new session, and
	// its accept is refused.
	revBefore := a.rev()
	a.must("POST", "/api/demo", nil, nil)
	a.must("POST", "/api/autotune/run", map[string]any{"module": "maf", "logs": []int{st.Logs[0].ID}}, nil)
	var shownC runView
	a.must("GET", "/api/autotune/proposal?module=maf", nil, &shownC)
	if shownC.View.Run == shownA.View.Run || shownC.View.Run == shownB.View.Run {
		t.Errorf("after the demonstration was loaded again the new result is number %d; the results before were numbers %d and %d", shownC.View.Run, shownA.View.Run, shownB.View.Run)
	}
	if shownC.View.Rev <= revBefore {
		t.Errorf("after the demonstration was loaded again the draft is at revision %d; it was at revision %d before", shownC.View.Rev, revBefore)
	}
	raw, _ := json.Marshal(map[string]any{"module": "maf", "rev": shownA.View.Rev, "run": shownA.View.Run})
	var ans staleAnswer
	if code := a.call("POST", "/api/autotune/apply", json.RawMessage(raw), &ans); code != 409 || !ans.Stale {
		t.Errorf("\"Accept everything\" from window A (revision %d, result %d), drawn before the demonstration was loaded again: answered %d %q, not refused as out of date", shownA.View.Rev, shownA.View.Run, code, ans.Error)
	}
}

// A confirmation of serious warnings is for the draft it was given for. A
// draft can be made much worse without one sentence of its warnings
// changing, so the wording of the warnings alone is not what is confirmed.
func TestConfirmationIsForTheDraftItWasGivenFor(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/tune?slot=reference", plainTune(), nil)

	// The high-load block of the base spark map: one cell 6 degrees up,
	// the 24 around it one degree.
	var block [][2]int
	for r := 9; r <= 13; r++ {
		for c := 11; c <= 15; c++ {
			block = append(block, [2]int{r, c})
		}
	}
	addTo(t, a, "base_spark_mt", block[:1], 6)
	addTo(t, a, "base_spark_mt", block[1:], 1)
	var l1 lintView
	a.must("GET", "/api/lint", nil, &l1)
	if len(l1.serious()) != 1 || l1.AckKey == "" {
		t.Fatalf("draft 1: the test needs exactly one serious finding, got %q", l1.serious())
	}
	// The warnings are confirmed here. Then the 24 cells go from one degree
	// to five and a half.
	addTo(t, a, "base_spark_mt", block[1:], 4.5)
	var l2 lintView
	a.must("GET", "/api/lint", nil, &l2)
	if strings.Join(l2.serious(), "\n") != strings.Join(l1.serious(), "\n") {
		t.Fatalf("the test needs a draft made worse under the same serious warnings; got\n%q\nand\n%q", l1.serious(), l2.serious())
	}
	if l2.AckKey == l1.AckKey {
		t.Error("the key of the confirmation is the same for the two drafts")
	}
	code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "worse", "ack": true, "ackKey": l1.AckKey})
	if code != 422 || !strings.Contains(msg, "not the ones that were confirmed") {
		t.Errorf("write with the confirmation given for the other draft: %d %q", code, msg)
	}
	if names := draftFiles(t, a); len(names) != 0 {
		t.Errorf("files after the refused write: %v", names)
	}

	// Going back to the draft that was confirmed brings its key back; the
	// confirmation was for that draft.
	a.must("POST", "/api/undo", nil, nil)
	var l3 lintView
	a.must("GET", "/api/lint", nil, &l3)
	if l3.AckKey != l1.AckKey {
		t.Error("the same draft under the same tunes has another key")
	}
	// Another reference is another comparison: the key goes with it even
	// when the draft stays.
	a.must("POST", "/api/reference/close", nil, nil)
	var l4 lintView
	a.must("GET", "/api/lint", nil, &l4)
	if len(l4.serious()) > 0 && l4.AckKey == l1.AckKey {
		t.Error("closing the reference left the key of the confirmation as it was")
	}
	// With the key of the draft as it is, the write goes through.
	a.must("POST", "/api/draft/write", map[string]any{"name": "confirmed", "ack": true, "ackKey": l4.AckKey}, nil)
}

// A draft that could not be read back was never compared with what was
// built. It must not stay in the drafts folder under the name of a tune,
// and the name must stay free for the next try.
func TestFailedReadBackLeavesNoTuneFile(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/edit", map[string]any{"mapId": "rev_limit", "cells": []map[string]any{{"r": 0, "c": 0, "v": 7000.0}}}, nil)

	real := readDraftBack
	t.Cleanup(func() { readDraftBack = real })
	fails := 0
	readDraftBack = func(path string) ([]byte, error) {
		fails++
		return nil, errors.New("made-up fault: another program holds the file")
	}
	tunes := func() (out []string) {
		for _, n := range draftFiles(t, a) {
			if strings.HasSuffix(strings.ToLower(n), ".tune") {
				out = append(out, n)
			}
		}
		return out
	}
	for i, want := range []string{"unverified.tune.REJECTED", "unverified.tune.REJECTED-2"} {
		code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "unverified"})
		if code != 422 || !strings.Contains(msg, "failed verification") || !strings.Contains(msg, "set aside as "+want) {
			t.Errorf("try %d: %d %q", i+1, code, msg)
		}
		if got := tunes(); len(got) != 0 {
			t.Errorf("try %d: the write failed at the read-back and left %v in the drafts folder", i+1, got)
		}
		if _, err := os.Lstat(filepath.Join(a.dir, "data", "drafts", want)); err != nil {
			t.Errorf("try %d: the file that failed is not kept as %s: %v", i+1, want, err)
		}
	}
	if fails != 2 {
		t.Fatalf("the read-back was asked for %d times, want 2", fails)
	}
	var st struct {
		Written []json.RawMessage `json:"written"`
	}
	a.must("GET", "/api/state", nil, &st)
	if len(st.Written) != 0 {
		t.Errorf("the program lists %d written drafts", len(st.Written))
	}

	// Neither a file left by a write that did not finish nor a rejected one
	// is taken for a draft or replaced.
	part := filepath.Join(a.dir, "data", "drafts", "unverified.tune.part")
	if err := os.WriteFile(part, []byte("left over"), 0o644); err != nil {
		t.Fatal(err)
	}
	readDraftBack = real
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "unverified"}); code != 422 || !strings.Contains(msg, "unverified.tune.part") || !strings.Contains(msg, "did not finish") {
		t.Errorf("with a working file of that name in the folder: %d %q", code, msg)
	}
	if b, _ := os.ReadFile(part); string(b) != "left over" {
		t.Error("the left-over working file was touched")
	}
	if err := os.Remove(part); err != nil {
		t.Fatal(err)
	}
	// With the fault gone the same name works, and no working file stays.
	a.must("POST", "/api/draft/write", map[string]any{"name": "unverified"}, nil)
	names := strings.Join(draftFiles(t, a), " ")
	for _, want := range []string{"unverified.tune", "unverified.changes.md", "unverified.tune.REJECTED", "unverified.tune.REJECTED-2"} {
		if !strings.Contains(" "+names+" ", " "+want+" ") {
			t.Errorf("%s is missing from the drafts folder: %s", want, names)
		}
	}
	if strings.Contains(names, ".part") {
		t.Errorf("a working file stayed behind: %s", names)
	}
	data, err := os.ReadFile(filepath.Join(a.dir, "data", "drafts", "unverified.tune"))
	if err != nil {
		t.Fatal(err)
	}
	if f, err := tune.Parse(data); err != nil || f.Map("rev_limit").Text(0, 0) != "7000" {
		t.Errorf("the written draft: %v", err)
	}
}

// A verified draft never takes the place of a file that appeared under its
// name while it was being written.
func TestPublishNeverReplacesAFile(t *testing.T) {
	dir := t.TempDir()
	part, path := filepath.Join(dir, "a.tune.part"), filepath.Join(dir, "a.tune")
	if err := os.WriteFile(part, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("there first"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publish(part, path); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("publish over a file: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "there first" {
		t.Errorf("the file that was there holds %q", b)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := publish(part, path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Errorf("the published file holds %q", b)
	}
	if _, err := os.Lstat(part); err == nil {
		t.Error("the working name is still there after publishing")
	}
}

// The name the program puts in the file name box must be one it accepts,
// whatever the opened tune was called.
func TestSuggestedDraftNameIsAlwaysUsable(t *testing.T) {
	now := time.Date(2026, 12, 4, 19, 47, 14, 0, time.UTC)
	jp := string(rune(0x7D14)) + string(rune(0x6B63))
	names := []string{
		"base map.tune", "(1) base.tune", "(old) wrx.tune", "-wrx.tune", "wrx..v2.tune", "COM1.backup.tune",
		"con.1.tune", "aux.old.tune", "con.tune", "nul", "NUL.tune", "lpt9..tune", jp + " (1).tune", jp + ".tune",
		"", ".", "..", "...tune", ".tune", " .tune", "---", "(((", "a", strings.Repeat("x", 300) + ".tune",
		strings.Repeat(".", 80) + "a.tune", "a" + strings.Repeat(".", 80) + ".tune", "con .tune", " con.x.tune", "_con.tune",
		`C:\maps\wrx.tune`, "/home/me/wrx.tune", "wrx.tune.tune", "wrx.TUNE", "a\tb.tune", "a\x00b.tune", "été.tune",
	}
	rng := rand.New(rand.NewSource(20261205))
	alphabet := []rune("ab9 ._-()/\\\t" + jp + "CONnulAuxCom1Lpt2:*?")
	for i := 0; i < 5000; i++ {
		n := make([]rune, rng.Intn(40))
		for j := range n {
			n[j] = alphabet[rng.Intn(len(alphabet))]
		}
		names = append(names, string(n)+".tune")
	}
	for _, n := range names {
		got := defaultDraftName(n, now)
		if why := nameProblem(got); why != "" {
			t.Errorf("tune opened as %q: the suggested name %q is refused: %s", n, got, why)
		}
		if !strings.HasSuffix(got, "_draft_20261204-194714.tune") {
			t.Errorf("tune opened as %q: the suggested name %q does not end as a draft name", n, got)
		}
	}
	// What a plain name looks like stays as it was.
	if got := defaultDraftName("base map.tune", now); got != "base map_draft_20261204-194714.tune" {
		t.Errorf("plain name: %q", got)
	}

	// Through the program: open a tune under an awkward name, change a
	// cell, write with the suggested name.
	for _, n := range []string{"(1) base.tune", "wrx..v2.tune", "con.1.tune", jp + " (1).tune", "-wrx.tune"} {
		a := newApp(t)
		a.mustUploadAs("/api/tune?slot=current", n, plainTune())
		a.must("POST", "/api/edit", map[string]any{"mapId": "rev_limit", "cells": []map[string]any{{"r": 0, "c": 0, "v": 7300}}}, nil)
		var st struct {
			Draft struct {
				Name string `json:"suggestedName"`
			} `json:"draft"`
		}
		a.must("GET", "/api/state", nil, &st)
		if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": st.Draft.Name}); code != 200 {
			t.Errorf("tune opened as %q: writing with the suggested name %q: %d %s", n, st.Draft.Name, code, msg)
		}
	}

	// A name that is refused is refused with the reason.
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/edit", map[string]any{"mapId": "rev_limit", "cells": []map[string]any{{"r": 0, "c": 0, "v": 7300}}}, nil)
	for name, want := range map[string]string{
		"-wrx":                   "begin with a letter or a digit",
		"(1) wrx":                "begin with a letter or a digit",
		"wrx..v2":                "two dots in a row",
		"con.1":                  "keeps for a device",
		"wrx:v2":                 "plain file name",
		"../escape":              "begin with a letter or a digit",
		"a/b":                    "plain file name",
		strings.Repeat("x", 130): "120 characters",
	} {
		code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": name})
		if code != 422 || !strings.Contains(msg, want) || !strings.Contains(msg, "Nothing was written") {
			t.Errorf("name %q: %d %q, want a message with %q", name, code, msg, want)
		}
	}
	if names := draftFiles(t, a); len(names) != 0 {
		t.Errorf("refused names left files: %v", names)
	}
}

// A suggestion replaces a value the draft was given by hand only when the
// request asks for it, and then the answer says how many such values went.
func TestOverwritingAHandEditIsAskedForAndCounted(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	var p testProposal
	a.must("POST", "/api/autotune/run", map[string]any{"module": "knock"}, &p)
	mapID, row, col := "", 0, 0
	var oldV, newV float64
	for _, mc := range p.View.Proposal.Maps {
		for _, c := range mc.Cells {
			if mapID == "" && c.New < c.Old && (mc.MapID == "base_spark_mt" || mc.MapID == "learned_spark_mt") {
				mapID, row, col, oldV, newV = mc.MapID, c.Row, c.Col, c.Old, c.New
			}
		}
	}
	if mapID == "" {
		t.Fatal("no timing reduction suggested on the demonstration data")
	}
	// The owner takes more timing out by hand than the analysis suggests.
	hand := oldV - 4
	a.must("POST", "/api/edit", map[string]any{"mapId": mapID, "mirror": false, "cells": []map[string]any{{"r": row, "c": col, "v": hand}}}, nil)
	cell := func() float64 {
		var mv testMap
		a.must("GET", "/api/map?id="+mapID, nil, &mv)
		v, _ := strconv.ParseFloat(mv.Draft.Text[row][col], 64)
		return v
	}
	type applied struct {
		Result struct {
			Changes     []json.RawMessage `json:"changes"`
			Conflicts   int               `json:"conflicts"`
			Overwritten int               `json:"overwritten"`
			Notes       []string          `json:"notes"`
		} `json:"result"`
	}
	var r1 applied
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "knock"}, &r1)
	if cell() != hand || r1.Result.Conflicts == 0 || r1.Result.Overwritten != 0 {
		t.Errorf("accept everything: the hand value %v is now %v; %d conflicts, %d overwritten", hand, cell(), r1.Result.Conflicts, r1.Result.Overwritten)
	}
	if len(r1.Result.Changes) == 0 {
		t.Error("the other suggestions were not written; a conflict skips its own cell only")
	}
	var r2 applied
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "knock", "force": true}, &r2)
	if cell() == hand || r2.Result.Overwritten != r1.Result.Conflicts || len(r2.Result.Notes) == 0 || !strings.Contains(strings.Join(r2.Result.Notes, " "), "They now hold the suggestion instead, as asked") {
		t.Errorf("accept with overwrite: the cell holds %v (suggestion %v); %d overwritten of %d conflicts; notes %q", cell(), newV, r2.Result.Overwritten, r1.Result.Conflicts, r2.Result.Notes)
	}

	// The tick on the page counts for one accept. It is not kept in the
	// page's memory, where it would outlive the result it was ticked for.
	src, err := os.ReadFile("web/js/views/auto.js")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "mem.force") {
		t.Error("auto.js keeps the overwrite tick in the memory of the page")
	}
	if n := strings.Count(string(src), "force = false;"); n < 4 {
		t.Errorf("auto.js drops the overwrite tick in %d places; after an accept, on a run, when a result is drawn again and at the start all need it", n)
	}
}

// mustUploadAs sends a file under a name of its own, the way the page does.
func (a *app) mustUploadAs(path, name string, data []byte) {
	a.t.Helper()
	req, err := http.NewRequest("POST", a.ts.URL+path, bytes.NewReader(data))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("X-GC8-Token", "test-token")
	req.Header.Set("X-Filename", url.PathEscape(name))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != 200 {
		a.t.Fatalf("upload %q: %d %s", name, resp.StatusCode, body)
	}
}
