package obd

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// scripted answers each request with fixed ELM327 reply lines.
type scripted map[byte]string

func (s scripted) Request(req []byte) ([]byte, error) {
	msgs, err := parseELM([]string{s[req[0]]})
	if err != nil {
		return nil, err
	}
	return msgs[0], nil
}
func (scripted) Close() error { return nil }

// The real car does not answer mode 0A at all.
func TestFaultsWithoutPermanentCodes(t *testing.T) {
	fs, err := faultsNow(scripted{0x03: "43010300", 0x07: "4700", 0x0A: "NO DATA"})
	if err != nil || len(fs) != 1 || fs[0] != (Fault{Unit: "Engine", Code: "P0300", Kind: "Stored"}) {
		t.Errorf("%v %v", fs, err)
	}
	// Silence on the other modes must not look like "no faults".
	for _, s := range []scripted{
		{0x03: "NO DATA", 0x07: "4700", 0x0A: "4A00"},
		{0x03: "4300", 0x07: "NO DATA", 0x0A: "4A00"},
	} {
		if fs, err := faultsNow(s); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%v %v", fs, err)
		}
	}
}

func faultsNow(l Link) ([]Fault, error) {
	r, err := NewReader(l).Faults(func(string) {})
	return r.Faults, err
}

// What an instrument cluster of a Golf 7 stores with a fault; the numbers are
// invented.
func TestMoment(t *testing.T) {
	now := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	for reply, want := range map[string]string{
		"5906903E11080102010265 01E0DC0000 6AC683C0": "2026-11-03 08:15 123100",
		"5906903E11080102010265 01E0DC0000 00000000": " 0", // no date
		"5906903E11080102010265 0000000000 6AC683C0": " 0", // no mileage
		"5906903E11080102010265 FFFFFF0000 6AC683C0": " 0",
		"5906903E11080102010265 01E0DC0000 FFFFFFFF": " 0",
		"5906903E11080102010265 01E0DC0000 6EC683C0": " 0", // next year
		"5906903E11080102010265 01E0DC0000 6AFE83C0": " 0", // 31 November
		// The brakes of a Caddy 2018: a counter instead of a date.
		"590600012908010202 02B5 01E0DC00012B8F45E77100": " 123100",
		"5906903E11080102": " 0", // another layout
		"":                 " 0",
	} {
		msg, err := hex.DecodeString(strings.ReplaceAll(reply, " ", ""))
		if err != nil {
			t.Fatal(err)
		}
		if when, km := moment(msg, now); fmt.Sprint(when, " ", km) != want {
			t.Errorf("%s: %q %d, want %q", reply, when, km, want)
		}
	}
}

// What the control units of a Golf 7 and a Skoda Fabia gave.
func TestVAGNumbers(t *testing.T) {
	link := &byUnit{replies: map[uint32]map[string]string{
		0x757: {"190208": "59021900060608", "1906000606FF": "59060006060801060102" + "49" + "01E0DC00006AC683C0" + "71028D00190285901016197E100F02AC"},
		0x714: {"190209": "590299 903E1108 904A0008"},
	}}
	radar := Unit{0x757, 0x7C1, false}
	fs, err := moduleFaults(link, radar, true)
	if err == nil {
		err = stored(link, radar, fs)
	}
	if err != nil || len(fs) != 1 || fs[0].Code != "1542" || fs[0].When != "2026-11-03 08:15" || fs[0].KM != 123100 {
		t.Errorf("%+v %v", fs, err)
	}
	link.replies[0x714]["190209"] = strings.ReplaceAll(link.replies[0x714]["190209"], " ", "")
	if fs, err = moduleFaults(link, Unit{0x714, 0x77E, false}, true); err != nil || len(fs) != 2 || fs[0].Code != "9453073" || fs[1].Code != "9456128" {
		t.Errorf("%+v %v", fs, err)
	}
	// Silence must not look like "no faults".
	if _, err := moduleFaults(link, Unit{0x715, 0x77F, false}, true); !errors.Is(err, ErrNoAnswer) {
		t.Error(err)
	}
}
