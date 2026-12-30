package adapter

import "testing"

func TestRemoteAddress(t *testing.T) {
	for id, want := range map[string]string{
		`BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0000\7&2AF6B5F&0&001DA568ABCD_C00000000`: "001da568abcd",
		`BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&2AF6B5F&0&000000000000_00000001`:  "", // incoming port
		`USB\VID_16D0&PID_117E\205B31`: "",
	} {
		if got := remoteAddress(id); got != want {
			t.Errorf("%s: %q", id, got)
		}
	}
}

func TestListOnThisPC(t *testing.T) {
	l, err := List()
	if err != nil {
		t.Error(err)
	}
	for _, i := range l {
		t.Logf("%s | %s | %s", i.ID, i.Name, i.Kind)
	}
	if len(l) < 2 {
		t.Error("the simulated cars are missing")
	}
}
