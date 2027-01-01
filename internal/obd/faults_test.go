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
		"5906903E11080102":                           " 0", // another layout
		"":                                           " 0",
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

func TestFaultBytes(t *testing.T) {
	for _, b := range [][3]byte{{0x90, 0x3E, 0x11}, {0x90, 0x4A, 0}, {0x40, 0x35, 0x13}, {0xC1, 0, 0x87}, {0x02, 0x99, 0}} {
		var got [3]byte
		if f := newModuleFault(faultCode(b[0], b[1]), b[2], 8); !f.bytes(&got[0], &got[1], &got[2]) || got != b {
			t.Errorf("%s: % X, want % X", f.Code, got, b)
		}
	}
	var x byte
	for _, code := range []string{"", "P03", "X0300", "PZZZZ", "P4300"} {
		if (Fault{Code: code}).bytes(&x, &x, &x) {
			t.Errorf("%q is not a code", code)
		}
	}
}
