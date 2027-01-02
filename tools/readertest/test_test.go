package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"canmon/internal/obd"
	"canmon/internal/sim"
)

func TestMain(m *testing.M) {
	obd.SetShortWaits()
	pause = 0
	os.Exit(m.Run())
}

const vin = "WVWZZZAUZJW000000" // of the simulated Golf

// poor is a cheap copy: it loses the last line of every long reply.
type poor struct {
	*sim.ELM
	buf []byte
}

func (p *poor) Read(b []byte) (int, error) {
	if len(p.buf) == 0 {
		x := make([]byte, 64<<10)
		n, err := p.ELM.Read(x)
		if err != nil {
			return 0, err
		}
		for _, part := range []string{"2:", "7E822"} {
			if i := bytes.Index(x[:n], []byte("\r"+part)); i >= 0 {
				j := i + 1 + bytes.IndexByte(x[i+1:n], '\r')
				n = i + copy(x[i:], x[j:n])
			}
		}
		p.buf = x[:n]
	}
	n := copy(b, p.buf)
	p.buf = p.buf[n:]
	return n, nil
}

func result(t *testing.T, open func() io.ReadWriteCloser) *report {
	rep := &report{}
	test(rep, []int{38400}, func(int) (io.ReadWriteCloser, error) { return open(), nil }, func(string) {})
	text := rep.text()
	if i := strings.Index(text, fmt.Sprintf("%X", vin[6:12])); i >= 0 || strings.Contains(text, vin[6:]) {
		t.Errorf("the VIN is in the report: %.200s", text[max(i, 0):])
	}
	return rep
}

func contains(t *testing.T, rep *report, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(rep.summary(), s) {
			t.Errorf("%q is not in\n%s", s, rep.summary())
		}
	}
}

func TestGoodReader(t *testing.T) {
	t.Parallel()
	rep := result(t, func() io.ReadWriteCloser { return sim.NewELM() })
	contains(t, rep, "ELM327 v1.5", "knows all commands", "11-bit", "Short replies: 10 of 10", "as the app does: 4 of 4 good",
		"at once: 4 of 4 good", "how many lines to expect: 4 of 4 good", "App: reads the car (Volkswagen Golf 7), 100 values", "100 of 100 questions good", "UDS: dashboard, brakes, airbag", "Steering assist (44)")
}

func TestPoorReader(t *testing.T) {
	t.Parallel()
	rep := result(t, func() io.ReadWriteCloser { return &poor{ELM: sim.NewELM()} })
	contains(t, rep, "Short replies: 10 of 10", "as the app does: 0 of 4 good (stops after 13 of 20 bytes)",
		"App: reads the car")
}

func TestOtherCars(t *testing.T) {
	t.Parallel()
	contains(t, result(t, func() io.ReadWriteCloser { return sim.NewCivicELM() }), "29-bit", "App: reads the car (Honda")
	contains(t, result(t, func() io.ReadWriteCloser { return sim.NewOldELM() }), "protocol 3", "App: reads the car (Toyota")
}

func TestHide(t *testing.T) {
	for in, want := range map[string]string{
		"014": "014", "0:490201575657": "0:490201575657", "1:5A5A5A41555A4A": "1:xxxxxxxxxxxxxx", "1: 5A 5A": "1: xx xx", "NO DATA": "NO DATA", "CAN ERROR": "CAN ERROR", "?": "?",
		"7E81014490201575657": "7E81014490201575657", "7E8215A5A5A41555A4A": "7E821xxxxxxxxxxxxxx", "18DAF110215A5A5A41": "18DAF11021xxxxxxxx",
		"5A4A57303030": "xxxxxxxxxxxx", "49020457303030": "490204xxxxxxxx", "1:5A5A5A2:313233": "1:xxxxxxx:xxxxxx", "215A5A5A": "21xxxxxx", "0902": "0902",
	} {
		if got := hide(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestWhole(t *testing.T) {
	for in, want := range map[string]string{
		"014|0:490201575657|1:5A5A5A41555A4A|2:57303030303030": "ok", "014|0:490201575657|2:57303030303030": "part 1 is missing",
		"014|0:490201575657": "stops after 6 of 20 bytes", "0:490201575657": "the line with the length is missing", "014|014|0:490201575657": "two replies through each other",
		"490201000000|49020257565A": "ok, in short lines", "NO DATA": "no long reply: NO DATA",
	} {
		if got := whole(strings.Split(in, "|")); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestFrames(t *testing.T) {
	for in, want := range map[string]string{
		"7E81014490201575657|7E8215A5A5A41555A4A|7E82257303030303030": "ok", "7E81014490201575657|7E82257303030303030": "part 1 is missing",
		"7E81014490201575657|7E8215A5A5A41555A4A": "stops after 13 of 20 bytes", "7E8215A5A5A41555A4A": "the first part is missing",
		"7E81014490201575657|7E91014490201575657|7E8215A5A5A41555A4A|7E9215A5A5A41555A4A|7E82257303030303030|7E92257303030303030": "ok",
	} {
		if got := frames(strings.Split(in, "|"), 3); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// A device that says nothing, or something else, still gives a report.
func TestNoReader(t *testing.T) {
	t.Parallel()
	port := sim.NewELM()
	port.Mute = true
	contains(t, result(t, func() io.ReadWriteCloser { return port }), "does not answer like an ELM327")
}

func TestChannel(t *testing.T) {
	for in, want := range map[string]struct {
		to int
		ok bool
	}{
		"20100D00003400701": {0x740, true}, "201 00 D0 00 03 40 07 01 ": {0x740, true}, "20100D60003400701": {0, true},
		"20200D00003400701": {}, "NO DATA": {}, "20100D0": {}, "20100C00010000301": {}, "": {},
	} {
		if to, ok := channel(in, 1); to != want.to || ok != want.ok {
			t.Errorf("%q: %X %v", in, to, ok)
		}
	}
}

// older is a reader in a car with TP 2.0 control units 01 and 03. It may hang on
// messages of 7 bytes.
type older struct {
	hangs  bool
	header string
	open   map[string]bool
	out    []byte
	lines  []string
}

func (o *older) Close() error { return nil }
func (o *older) Read(b []byte) (int, error) {
	n := copy(b, o.out)
	o.out = o.out[n:]
	return n, nil
}
func (o *older) Write(b []byte) (int, error) {
	line := strings.TrimSpace(string(b))
	o.lines = append(o.lines, line)
	say := "NO DATA"
	switch {
	case line == "" || o.hangs && len(line) == 14:
		return len(b), nil
	case strings.HasPrefix(line, "AT"):
		if say = "OK"; strings.HasPrefix(line, "ATSH") {
			o.header = line[4:]
		}
	case o.header == "7DF":
		say = "7E8064100BE3EB81300"
	case o.header == "200" && (line[:2] == "01" || line[:2] == "03"):
		say = "2" + line[:2] + "00D000034" + line[1:2] + "0701"
		o.open["74"+line[1:2]] = true
	case line == "A8":
		delete(o.open, o.header)
	}
	o.out = append(o.out, say+"\r\r>"...)
	return len(b), nil
}

func TestOlderUnits(t *testing.T) {
	t.Parallel()
	for _, hangs := range []bool{false, true} {
		o := &older{hangs: hangs, open: map[string]bool{}}
		rep := &report{}
		olderUnits(rep, &wire{ReadWriteCloser: o, rep: rep})
		contains(t, rep, "TP 2.0: 01, 03")
		if len(o.open) != 0 {
			t.Errorf("left open: %v", o.open)
		}
		for _, l := range o.lines { // only knocking and hanging up
			if !strings.HasPrefix(l, "AT") && l != "" && l != "A8" && l != "0201000000000000" && !strings.HasPrefix(l[2:], "C00010000301") {
				t.Errorf("sent %q", l)
			}
		}
	}
}
