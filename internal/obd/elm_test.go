package obd

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestParseELM(t *testing.T) {
	good := map[string]struct {
		lines []string
		want  [][]byte
	}{
		"short":     {[]string{"410C1AF8"}, [][]byte{{0x41, 0x0C, 0x1A, 0xF8}}},
		"spaces":    {[]string{"SEARCHING...", "41 0C 1A F8 "}, [][]byte{{0x41, 0x0C, 0x1A, 0xF8}}},
		"long":      {[]string{"008", "0:490201575657", "1:3132AAAAAAAAAA"}, [][]byte{{0x49, 2, 1, 'W', 'V', 'W', '1', '2'}}},
		"wait then": {[]string{"7F2278", "62F18741"}, [][]byte{{0x7F, 0x22, 0x78}, {0x62, 0xF1, 0x87, 0x41}}},
	}
	for name, c := range good {
		got, err := parseELM(c.lines)
		if err != nil || len(got) != len(c.want) {
			t.Errorf("%s: % X %v", name, got, err)
			continue
		}
		for i := range got {
			if !bytes.Equal(got[i], c.want[i]) {
				t.Errorf("%s: % X", name, got)
			}
		}
	}
	for _, lines := range [][]string{{"NO DATA"}, {"?"}, {"CAN ERROR"}, {"UNABLE TO CONNECT"}, {"STOPPED"}, {"BUFFER FULL"},
		{"014", "0:490201575657"}, {"014", "0:490201575657", "2:00000000000000"}, {"1:0000"}, {"hello"}} {
		if m, err := parseELM(lines); err == nil {
			t.Errorf("%q: % X", lines, m)
		}
	}
}

func FuzzParseELM(f *testing.F) {
	f.Add("014\r0:490201575657\r1:00")
	f.Fuzz(func(t *testing.T, s string) {
		var lines []string
		for _, l := range bytes.Split([]byte(s), []byte("\r")) {
			lines = append(lines, string(l))
		}
		parseELM(lines)
	})
}

// quietPort accepts everything and answers only when told to.
type quietPort struct{ answer bool }

func (p *quietPort) Read(b []byte) (int, error) {
	if p.answer {
		p.answer = false
		return copy(b, "OK\r>"), nil
	}
	time.Sleep(time.Millisecond)
	return 0, nil
}
func (p *quietPort) Write(b []byte) (int, error) { return len(b), nil }
func (p *quietPort) Close() error                { return nil }

func TestSilentAdapterCountsAsLost(t *testing.T) {
	p := &quietPort{}
	e := &ELM{port: p}
	ask := func() error {
		e.stale = false // skip the pause
		_, err := e.command("X", 5*time.Millisecond)
		return err
	}
	for i := 0; i < maxSilent-1; i++ {
		if err := ask(); err != errTimeout {
			t.Fatal(err)
		}
	}
	p.answer = true
	if err := ask(); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= maxSilent; i++ {
		if err := ask(); errors.Is(err, ErrLost) != (i == maxSilent) {
			t.Errorf("timeout %d: %v", i, err)
		}
	}
}
