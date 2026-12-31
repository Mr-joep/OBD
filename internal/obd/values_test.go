package obd

import (
	"encoding/hex"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestTables(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range append(append(append([]Value{}, values...), vagValues...), append(append([]Value{}, hondaValues...), psaValues...)...) {
		n := 0
		for _, p := range v.parts {
			n += p.size
		}
		if seen[v.ID] || v.Name == "" || v.Group == "" || n == 0 || v.mode == 0x22 && v.low >= v.high {
			t.Errorf("bad entry %+v", v)
		}
		seen[v.ID] = true
		v.calc(make([]byte, n)) // must not need more bytes than asked for
	}
}

// elmLines is a link that answers with real ELM327 reply lines.
type elmLines map[string]string

func (s elmLines) Request(req []byte) ([]byte, error) {
	if !Allowed(req) {
		return nil, ErrNotAllowed
	}
	r, ok := s[strings.ToUpper(hex.EncodeToString(req))]
	if !ok {
		return nil, Refused{0x31}
	}
	msgs, err := parseELM(strings.Fields(r))
	if err != nil {
		return nil, err
	}
	_, err = match(req, msgs[0])
	return msgs[0], err
}
func (elmLines) Close() error { return nil }

// These replies come from the real car.
func TestRealReplies(t *testing.T) {
	r := NewReader(elmLines{
		"010C0B0E0F0411": "00E 0:410C0BA40B1A 1:0E7D0F5B040F11 2:1DAAAAAAAAAAAA",
		"2211F0F43311BD": "00C 0:6211F03209F4 1:336311BD0E27AA",
		"22159F11D7":     "009 0:62159F212F11 1:D72134AAAAAAAA",
		"0167":           "4167038B8E",
		"22F40E10E210E3": "00A 0:62F40E7A10E2 1:0010E3FCAAAAAA",
		"22120E":         "62120E00006226",
		"016D":           "00D 0:416D02000006 1:9A280000000028",
	})
	r.pids, r.dids = maxPIDs, maxDIDs
	for _, c := range []struct {
		ids  []string
		want []float64
	}{
		{[]string{"01:0C", "01:0B", "01:0E", "01:0F", "01:04", "01:11"}, []float64{745, 26, -1.5, 51, 5.882, 11.373}},
		{[]string{"boost", "22:11F0", "22:11BD"}, []float64{0.011, 100.07, 89.2}},
		{[]string{"22:159F", "22:11D7"}, []float64{169.9, 170}},
		{[]string{"01:67"}, []float64{102}},
		{[]string{"22:F40E", "22:10E2", "22:10E3"}, []float64{-3, 0, -3}},
		{[]string{"22:120E"}, []float64{25.126}},
		{[]string{"01:6D"}, []float64{169}},
	} {
		if g := r.Groups(c.ids); len(g) != 1 {
			t.Errorf("%q: %d groups", c.ids, len(g))
		}
		got, err := r.Read(c.ids)
		if err != nil || len(got) != len(c.ids) {
			t.Errorf("%q: %v %v", c.ids, got, err)
			continue
		}
		for i, x := range got {
			if x.Error != "" || math.Abs(x.Value-c.want[i]) > 0.01 {
				t.Errorf("%s = %v %s, want %v", x.ID, x.Value, x.Error, c.want[i])
			}
		}
	}
}

func TestReadFallsBack(t *testing.T) {
	r := NewReader(elmLines{"010C05": "410C0BB8", "0105": "410540", "010C": "410C0BB8"})
	r.pids = maxPIDs
	got, err := r.Read([]string{"01:0C", "01:05", "01:0F"})
	if err != nil || got[0].Value != 750 || got[1].Value != 24 || got[2].Error == "" {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := r.Read([]string{"01:0C", "22:11BD"}); err == nil {
		t.Error("read two services in one request")
	}
}

func TestDescribeCar(t *testing.T) {
	c := describeCar([]Item{{"VIN", "WVWZZZAUZJW000000"}, {"Hardware number", "05E907309"}, {"Part number", "05E906018"}, {"System name", notAvailable}})
	if !reflect.DeepEqual(c, Car{Maker: "Volkswagen", Model: "Golf 7", Year: 2018, ECU: "05E906018", VAG: true, Checked: true}) {
		t.Errorf("%+v", c)
	}
	if c := describeCar([]Item{{"VIN", "WBA00000000000000"}}); c.Maker != "BMW" || c.VAG || c.Year != 0 {
		t.Errorf("%+v", c)
	}
	if c := describeCar(nil); c.VAG || c.Maker != "" {
		t.Errorf("%+v", c)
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
		if got := describe("", code); got != want {
			t.Errorf("%s: %q", code, got)
		}
	}
}

// A car that stays silent on one value must not lose the others.
func TestSilentValue(t *testing.T) {
	r := NewReader(elmLines{"010C05": "410C0BB8", "0105": "NODATA"})
	r.pids = maxPIDs
	got, err := r.Read([]string{"01:0C", "01:05"})
	if err != nil || got[0].Value != 750 || got[1].Error == "" {
		t.Errorf("%+v %v", got, err)
	}
}
