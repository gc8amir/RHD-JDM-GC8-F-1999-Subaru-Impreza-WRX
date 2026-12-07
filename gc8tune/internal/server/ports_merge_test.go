package server

import (
	"testing"

	"go.bug.st/serial/enumerator"
)

func TestIncludePairedCOMPortMissingFromDeviceDescriptions(t *testing.T) {
	details := []*enumerator.PortDetails{{Name: "COM4", Product: "Bluetooth serial (COM4)"}}
	got := availablePorts(details, []string{"COM7", "COM4", "", "COM7"}, nil)
	if len(got) != 3 || got[0].Name != "COM4" || got[0].Detail != details[0].Product ||
		got[1].Name != "COM7" || got[1].Detail != "" || !got[2].Sim {
		t.Fatalf("port list = %+v", got)
	}
}
