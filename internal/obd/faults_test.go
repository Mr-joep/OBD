package obd

import (
	"errors"
	"testing"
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
	if err != nil || len(fs) != 1 || fs[0] != (Fault{"Engine", "P0300", "Stored", "Misfires in several cylinders"}) {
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
