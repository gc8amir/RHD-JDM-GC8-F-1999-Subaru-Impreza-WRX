package server

import (
	"encoding/csv"
	"os"
	"reflect"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

func TestExplicitLiveChannelSelection(t *testing.T) {
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) {
			port := ssm.NewSimECU()
			port.Caps = []byte{1} // engine speed only
			return port, nil
		}
	})
	selection := func(ids []string, connected bool) liveStatus {
		t.Helper()
		a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": ids}, nil)
		waitLink(t, a, "selected channels", func(st linkStatus) bool {
			if connected {
				return st.State == "on" && st.Polls > 0
			}
			return st.State == "off" && st.Error != ""
		})
		var status liveStatus
		a.must("GET", "/api/live/status", nil, &status)
		return status
	}
	known := omittedLiveParam{ID: "maf_v", Name: "MAF sensor voltage", Reason: "The ECU did not advertise this channel when this link started."}
	optional, _ := ssm.ParamByID("iam")
	unconfirmed := omittedLiveParam{ID: optional.ID, Name: optional.Name, Reason: "Unconfirmed channels are turned off."}
	unknown := omittedLiveParam{ID: "future_sensor", Name: "future_sensor", Reason: "Unknown channel ID."}

	// Mix supported, unadvertised, opted-out and unrecognized IDs; duplicates are reported once.
	status := selection([]string{"rpm", "maf_v", "iam", "future_sensor", "maf_v", "rpm"}, true)
	if len(status.Params) != 1 || status.Params[0].ID != "rpm" || !reflect.DeepEqual(status.Omitted, []omittedLiveParam{known, unconfirmed, unknown}) {
		t.Fatalf("active %+v, omitted %+v", status.Params, status.Omitted)
	}
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	var saved recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &saved)
	file, err := os.Open(saved.Saved)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.Comment = '#'
	header, err := reader.Read()
	if err != nil || len(header) != 3 || header[2] != logdata.MissedScanColumn || !strings.Contains(header[0], "Time") || !strings.Contains(header[1], "Engine speed") {
		t.Fatalf("saved columns: %q, %v", header, err)
	}
	row, err := reader.Read()
	if err != nil || len(row) != 3 || row[2] != "0" || row[1] == "" {
		t.Fatalf("saved reading: %q, %v", row, err)
	}

	status = selection([]string{"maf_v", "future_sensor"}, false)
	if status.Polls != 0 || len(status.Params) != 0 || !reflect.DeepEqual(status.Omitted, []omittedLiveParam{known, unknown}) {
		t.Fatalf("empty selection: %+v", status)
	}
	for _, ids := range [][]string{{"rpm"}, nil} {
		status = selection(ids, true)
		if len(status.Params) != 1 || status.Params[0].ID != "rpm" || len(status.Omitted) != 0 {
			t.Fatalf("unexpected omissions persisted after a new request: %+v", status)
		}
	}
}
