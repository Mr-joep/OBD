package obd

import (
	"math"
	"testing"
)

func TestDecode(t *testing.T) {
	seen := map[uint8]bool{}
	for _, v := range values {
		if seen[v.PID] || v.Name == "" || v.Group == "" || v.size == 0 {
			t.Errorf("bad entry %+v", v)
		}
		seen[v.PID] = true
		v.calc(make([]byte, v.size)) // must not need more than size bytes
	}
	for _, c := range []struct {
		reply string
		want  float64
	}{
		{"410C0BB8", 750}, {"410540", 24}, {"410E7D", -1.5}, {"41155A66", 0.45}, {"41210102", 258},
		{"41230190", 40}, {"413480008000", 1}, {"413C1194", 410}, {"41430033", 20}, {"41448000", 1},
		{"415E0014", 1}, {"416287", 10}, {"416300FA", 250}, {"41330063", 0},
	} {
		msgs, _ := parseELM([]string{c.reply})
		_, x, err := Read(scripted{0x01: c.reply}, msgs[0][1])
		if err != nil || math.Abs(x-c.want) > 1e-9 {
			t.Errorf("%s = %v %v, want %v", c.reply, x, err, c.want)
		}
	}
	if _, _, err := Read(scripted{0x01: "410C0B"}, 0x0C); err == nil {
		t.Error("accepted a reply that is too short")
	}
}

func TestDescribe(t *testing.T) {
	for code, want := range map[string]string{
		"P0299": "Turbo: boost pressure too low",
		"P0304": "Misfire in cylinder 4",
		"P0312": "Misfire in cylinder 12",
		"P0313": "No description in this app",
		"P1234": "Meaning is specific to the car maker",
	} {
		if got := describe(code); got != want {
			t.Errorf("%s: %q", code, got)
		}
	}
}
