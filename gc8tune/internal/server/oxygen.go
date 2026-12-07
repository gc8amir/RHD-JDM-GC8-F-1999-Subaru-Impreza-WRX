package server

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"gc8tune/internal/autotune"
	"gc8tune/internal/logdata"
)

// An operator's record for one drive and one installed tune. Keeping the
// original column also prevents a later mapping from silently reusing proof.
type oxygenEvidence struct {
	TuneSHA      string  `json:"tuneSHA"`
	Key          string  `json:"key"`
	Column       string  `json:"column"`
	Units        string  `json:"units"`
	Controller   string  `json:"controller"`
	Calibration  string  `json:"calibration"`
	Installation string  `json:"installation"`
	Timing       string  `json:"timing"`
	Delay        float64 `json:"delay"`
}

type oxygenChoice struct {
	Key    string `json:"key"`
	Column string `json:"column"`
	Units  string `json:"units"`
}

func oxygenChoices(e *logEntry) []oxygenChoice {
	if e.Raw == nil || e.Log.SSMRecording || e.Log.TimeEstimated || slices.Contains(e.Log.Restart, true) {
		return nil
	}
	// The receipt identifies an original column by name. A repeated name
	// cannot distinguish two different inputs.
	counts := map[string]int{}
	for _, c := range e.Log.Channels {
		if !c.Derived {
			counts[logdata.Normalize(c.Name)]++
		}
	}
	var choices []oxygenChoice
	for _, c := range e.Log.Channels {
		switch c.Key {
		case logdata.ControllerLambda, logdata.FrontLambda, logdata.UnspecifiedLambda:
		default:
			continue
		}
		// Only an original, explicitly scaled input can be verified. In
		// particular a manual mapping cannot turn a target or volts into lambda.
		original := logdata.KeyFor(c.Name)
		if c.Derived || counts[logdata.Normalize(c.Name)] != 1 || c.UnverifiedScale || strings.TrimSpace(c.SrcUnits) == "" || (c.ByHand && original != "" && original != c.Key) {
			continue
		}
		// A mapped candidate has already passed the importer's unit converter.
		choices = append(choices, oxygenChoice{Key: c.Key, Column: c.Name, Units: c.SrcUnits})
	}
	return choices
}

// A mapping can change what a recording says about mixture even if no
// wideband has ever been verified. Include raw voltage and commanded targets.
func mappedOxygen(l *logdata.Log, column string) bool {
	for _, c := range l.Channels {
		if logdata.Normalize(c.Name) != column || c.Derived {
			continue
		}
		switch c.Key {
		case logdata.O2Front, logdata.LambdaTarget, logdata.FrontLambda, logdata.ControllerLambda, logdata.UnspecifiedLambda, logdata.DiagnosticLambda:
			return true
		}
	}
	return false
}

func (s *session) bindOxygen(e *logEntry) {
	l := e.Log
	l.ExternalWideband, l.WidebandTune, l.WidebandKey, l.WidebandDelay = false, "", "", nil
	e.Oxygen = nil
	if b := s.oxygenSources[l.SourceSHA]; b != nil {
		for _, choice := range oxygenChoices(e) {
			if choice.Column == b.Column && choice.Key == b.Key {
				e.Oxygen = b
				l.ExternalWideband = b.Key != logdata.FrontLambda
				l.WidebandTune, l.WidebandKey, l.WidebandDelay = b.TuneSHA, b.Key, &b.Delay
				return
			}
		}
	}
}

// The same immutable recording can be opened through more than one filename.
// Update every copy under the session lock and supersede every old snapshot.
func (s *session) setOxygen(hash string, proof *oxygenEvidence) {
	s.oxygenVersions[hash]++
	if proof == nil {
		delete(s.oxygenSources, hash)
	} else {
		s.oxygenSources[hash] = proof
	}
	for i := range s.written {
		if s.staleOxygen(s.written[i].sources) {
			s.written[i].OxygenSuperseded = true
		}
	}
	for _, e := range s.logs {
		if e.Log.SourceSHA == hash {
			s.bindOxygen(e)
			e.Added = time.Now()
		}
	}
}

func (s *session) staleOxygen(used []usedLog) bool {
	for _, log := range used {
		if s.oxygenVersions[log.SHA] != log.OxygenVersion {
			return true
		}
	}
	return false
}

func (s *session) staleOxygenEdit() string {
	for _, edit := range s.undo {
		if s.staleOxygen(edit.From) {
			return fmt.Sprintf("Oxygen evidence for %q has changed. Undo that accepted step and rerun its analysis before exporting.", edit.Label)
		}
	}
	return ""
}

type oxygenRequest struct {
	ID           int       `json:"id"`
	SourceSHA    string    `json:"sourceSHA"`
	TuneSHA      string    `json:"tuneSHA"`
	Added        time.Time `json:"added"`
	Clear        bool      `json:"clear"`
	Key          string    `json:"key"`
	Column       string    `json:"column"`
	Controller   string    `json:"controller"`
	Calibration  string    `json:"calibration"`
	Installation string    `json:"installation"`
	Timing       string    `json:"timing"`
	Delay        *float64  `json:"delay"`
}

func (req oxygenRequest) proof(e *logEntry, current *slot) (*oxygenEvidence, error) {
	for _, choice := range oxygenChoices(e) {
		if choice.Key != req.Key || choice.Column != req.Column {
			continue
		}
		if req.Key == logdata.FrontLambda && autotune.FrontWidebandFingerprint(current.Cal) != current.SHA {
			return nil, errors.New("the installed tune must enable and define a valid front wideband conversion")
		}
		b := &oxygenEvidence{TuneSHA: current.SHA, Key: choice.Key, Column: choice.Column, Units: choice.Units,
			Controller: strings.TrimSpace(req.Controller), Calibration: strings.TrimSpace(req.Calibration),
			Installation: strings.TrimSpace(req.Installation), Timing: strings.TrimSpace(req.Timing)}
		for _, field := range []string{b.Controller, b.Calibration, b.Installation, b.Timing} {
			if field == "" || len(field) > 500 || strings.ContainsAny(field, "\n\r") {
				return nil, errors.New("provide the controller and input, calibration and units, installed-revision evidence, and alignment evidence for this drive (one line each, up to 500 bytes)")
			}
		}
		if req.Delay == nil || math.IsNaN(*req.Delay) || math.IsInf(*req.Delay, 0) || *req.Delay < 0 || *req.Delay > 2 {
			return nil, errors.New("enter the verified wideband delay for this drive, from 0 to 2 seconds")
		}
		b.Delay = *req.Delay
		return b, nil
	}
	return nil, errors.New("choose an original wideband-capable channel with explicit units and a recorded clock")
}

func (sv *Server) hOxygen(w http.ResponseWriter, r *http.Request) {
	var req oxygenRequest
	if !readJSON(w, r, &req) {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	s := sv.s
	for _, e := range s.logs {
		if e.ID != req.ID {
			continue
		}
		if req.SourceSHA == "" || req.SourceSHA != e.Log.SourceSHA || !req.Added.Equal(e.Added) || s.current == nil || req.TuneSHA != s.current.SHA {
			fail(w, 409, "the log, its interpretation, or the current tune has changed; reopen the log and review the source again")
			return
		}
		if err := s.locked(); err != nil {
			fail(w, 422, err.Error())
			return
		}
		var b *oxygenEvidence
		if !req.Clear {
			var err error
			if b, err = req.proof(e, s.current); err != nil {
				fail(w, 422, err.Error())
				return
			}
		}
		old := s.oxygenSources[req.SourceSHA]
		if !(old == nil && b == nil || old != nil && b != nil && *old == *b) {
			s.setOxygen(req.SourceSHA, b)
		}
		writeJSON(w, 200, sv.state())
		return
	}
	fail(w, 404, "that log is no longer open")
}
