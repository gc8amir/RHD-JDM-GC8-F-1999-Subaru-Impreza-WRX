package server

import (
	"fmt"
	"net/http"
	"strings"

	"gc8tune/internal/ssm"
)

// hLineLimit tells what the diagnostic line allows for the values whose ids
// are given in "ids", separated by commas, before they are read: the page
// shows it while values are being chosen. It is worked out from the bytes a
// reading of them puts on the line (ssm.Plan.MostPerSecond). Nothing is
// sent to the ECU.
func (sv *Server) hLineLimit(w http.ResponseWriter, r *http.Request) {
	var ps []ssm.Param
	seen := map[string]bool{}
	for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		p, ok := ssm.ParamByID(id)
		if !ok {
			fail(w, http.StatusBadRequest, fmt.Sprintf("No value has the id %q.", id))
			return
		}
		ps = append(ps, p)
	}
	if len(ps) == 0 {
		fail(w, http.StatusBadRequest, "Name at least one value.")
		return
	}
	pl, err := ssm.NewPlan(ps)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, limitOf(pl))
}
