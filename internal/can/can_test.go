package can

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLogRoundTrip(t *testing.T) {
	at := time.Unix(1700000000, 123456000)
	for _, f := range []Frame{
		{Time: at, ID: 0x7E8, Len: 8, Data: [8]byte{4, 0x41, 0x0C, 0x1A, 0xF8}},
		{Time: at, ID: 0x17330000, Extended: true, Len: 1, Data: [8]byte{0xFF}},
		{Time: at, ID: 0x12, Extended: true},
		{Time: at, ID: 0x5, Remote: true, Len: 3},
		{Time: at, ID: 0x7E0, Len: 1, Data: [8]byte{1}, Sent: true},
	} {
		got, err := ParseLog(FormatLog(&f))
		if err != nil || got != f {
			t.Errorf("%q -> %+v, %v", FormatLog(&f), got, err)
		}
	}
	if s := FormatLog(&Frame{Time: at, ID: 0x12, Len: 2, Data: [8]byte{1, 0xAB}}); s != "(1700000000.123456) can0 012#01AB\n" {
		t.Error(s)
	}
	for _, bad := range []string{"", "hello", "(1.5) can0 123#00", "(1.000000) can0 123", "(1.000000) can0 FFF#00",
		"(1.000000) can0 123#0", "(1.000000) can0 123#001122334455667788", "(1.000000) can0 123##100", "(1.000000) can0 123#R9"} {
		if _, err := ParseLog(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestParseSLCAN(t *testing.T) {
	good := map[string]Frame{
		"t7E8304410C":    {ID: 0x7E8, Len: 3, Data: [8]byte{4, 0x41, 0x0C}},
		"T173300002abCD": {ID: 0x17330000, Extended: true, Len: 2, Data: [8]byte{0xAB, 0xCD}},
		"t1000":          {ID: 0x100},
		"r1004":          {ID: 0x100, Remote: true, Len: 4},
		"t1001FF12AB":    {ID: 0x100, Len: 1, Data: [8]byte{0xFF}}, // with timestamp
	}
	for s, want := range good {
		if f, ok := parseSLCAN([]byte(s)); !ok || f != want {
			t.Errorf("%s: %+v %v", s, f, ok)
		}
	}
	for _, s := range []string{"", "t", "t100", "t1009", "t1002FF", "t1001GG", "tFFF0", "TFFFFFFFF0", "V1013", "z"} {
		if f, ok := parseSLCAN([]byte(s)); ok {
			t.Errorf("accepted %q: %+v", s, f)
		}
	}
}

func FuzzParseSLCAN(f *testing.F) {
	f.Add([]byte("t7E8304410C"))
	f.Fuzz(func(t *testing.T, b []byte) { parseSLCAN(b) })
}

type fakePort struct {
	mu     sync.Mutex
	in     []string
	out    bytes.Buffer
	closed bool
	fail   error
}

func (p *fakePort) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.in) == 0 {
		time.Sleep(time.Millisecond)
		return 0, p.fail
	}
	n := copy(b, p.in[0])
	p.in = p.in[1:]
	return n, nil
}
func (p *fakePort) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.Write(b)
}
func (p *fakePort) Close() error { p.closed = true; return nil }

func TestSLCANSession(t *testing.T) {
	p := &fakePort{in: []string{"\r\at10", "02AA", "BB\rgarbage\rt2001", "01\r", strings.Repeat("x", 600), "\rt3000\r"}}
	s, err := NewSLCAN(p, 500000, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint32{0x100, 0x200, 0x300} {
		if f, err := s.Read(); err != nil || f.ID != id {
			t.Fatalf("got %+v %v, want ID %X", f, err, id)
		}
	}
	done := make(chan struct{})
	time.AfterFunc(20*time.Millisecond, func() { s.Close(); close(done) })
	if _, err := s.Read(); err != ErrClosed {
		t.Errorf("after close: %v", err)
	}
	<-done
	// Exactly these commands: in particular nothing that transmits a frame.
	if p.out.String() != "C\rS6\rM1\rO\rC\r" || !p.closed {
		t.Errorf("sent %q", p.out.String())
	}
	s, _ = NewSLCAN(&fakePort{fail: io.ErrUnexpectedEOF}, 500000, true)
	if _, err := s.Read(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("unplugged: %v", err)
	}
}

type fakeUSB struct {
	feature uint32
	sent    []string
	packets [][]byte
	closed  bool
	wrote   [][]byte
}

func (u *fakeUSB) WritePacket(b []byte) error { u.wrote = append(u.wrote, b); return nil }
func (u *fakeUSB) ControlOut(r uint8, v uint16, d []byte) error {
	u.sent = append(u.sent, string(append([]byte{r, byte(v)}, d...)))
	return nil
}
func (u *fakeUSB) ControlIn(r uint8, v uint16, d []byte) (int, error) {
	for i, w := range []uint32{u.feature, 48000000, 1, 16, 1, 8, 4, 1, 1024, 1} {
		binary.LittleEndian.PutUint32(d[i*4:], w)
	}
	return 40, nil
}
func (u *fakeUSB) ReadPacket() ([]byte, error) {
	if len(u.packets) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	b := u.packets[0]
	u.packets = u.packets[1:]
	return b, nil
}
func (u *fakeUSB) Close() error { u.closed = true; return nil }

func gsPacket(echo, id uint32, dlc, flags byte, data ...byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, echo)
	b = binary.LittleEndian.AppendUint32(b, id)
	b = append(b, dlc, 0, flags, 0)
	return append(append(b, data...), make([]byte, 8-len(data))...)
}

func TestGSUSBSession(t *testing.T) {
	u := &fakeUSB{feature: 1, packets: [][]byte{
		nil, {1, 2}, gsPacket(0, 0x111, 0, 0), gsPacket(gsRxEcho, gsError|4, 8, 0),
		gsPacket(gsRxEcho, 0x7E8, 2, 0, 1, 2), gsPacket(gsRxEcho, gsExtended|0x17330000, 1, gsOverflow, 9),
	}}
	s, err := newGSUSB(u, 500000, true)
	if err != nil {
		t.Fatal(err)
	}
	last := u.sent[len(u.sent)-1]
	if last != string([]byte{gsMode, 0, 1, 0, 0, 0, 1, 0, 0, 0}) {
		t.Errorf("not started in listen-only mode: % X", last)
	}
	f, err := s.Read()
	if err != nil || f.ID != 0x7E8 || f.Len != 2 || f.Data != [8]byte{1, 2} || f.Extended {
		t.Errorf("%+v %v", f, err)
	}
	f, err = s.Read()
	if err != nil || f.ID != 0x17330000 || !f.Extended || !f.Overflow {
		t.Errorf("%+v %v", f, err)
	}
	if _, err := s.Read(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("unplugged: %v", err)
	}
	s.Close()
	if _, err := s.Read(); err != ErrClosed || !u.closed {
		t.Errorf("after close: %v", err)
	}
	u = &fakeUSB{}
	if _, err := newGSUSB(u, 500000, true); err == nil || !u.closed {
		t.Error("accepted an adapter without listen-only mode")
	}
}

func TestSending(t *testing.T) {
	req := Frame{ID: 0x7E0, Len: 8, Data: [8]byte{2, 1, 0x0C, 0x55, 0x55, 0x55, 0x55, 0x55}}

	p := &fakePort{}
	s, _ := NewSLCAN(p, 500000, false)
	if err := s.Send(req); err != nil || p.out.String() != "C\rS6\rM0\rO\rt7E0802010C5555555555\r" {
		t.Errorf("%v %q", err, p.out.String())
	}
	p = &fakePort{}
	s, _ = NewSLCAN(p, 500000, true)
	before := p.out.Len()
	if err := s.Send(req); err != ErrListenOnly || p.out.Len() != before {
		t.Error("slcan sent in listen-only mode", err)
	}

	u := &fakeUSB{feature: 1}
	s, _ = newGSUSB(u, 500000, true)
	if err := s.Send(req); err != ErrListenOnly || len(u.wrote) != 0 {
		t.Error("gs_usb sent in listen-only mode", err)
	}
	u = &fakeUSB{}
	s, err := newGSUSB(u, 500000, false)
	if err != nil {
		t.Fatal(err)
	}
	if last := u.sent[len(u.sent)-1]; last != string([]byte{gsMode, 0, 1, 0, 0, 0, 0, 0, 0, 0}) {
		t.Errorf("mode % X", last)
	}
	want := gsPacket(gsTxEcho, 0x7E0, 8, 0, req.Data[:]...)
	if err := s.Send(req); err != nil || len(u.wrote) != 1 || !bytes.Equal(u.wrote[0], want) {
		t.Errorf("%v % X", err, u.wrote)
	}
	if err := s.Send(req); err != ErrNotSent {
		t.Errorf("queued behind an unsent frame: %v", err)
	}
	u.packets = [][]byte{want, gsPacket(gsRxEcho, 0x7E8, 1, 0, 1)}
	if f, err := s.Read(); err != nil || f.ID != 0x7E8 {
		t.Errorf("%+v %v", f, err)
	}
	if err := s.Send(req); err != nil {
		t.Errorf("after the echo: %v", err)
	}
}

func TestCalcTiming(t *testing.T) {
	for _, l := range []btLimits{
		{48000000, 1, 16, 1, 8, 4, 1, 1024, 1},      // STM32F072
		{160000000, 1, 256, 1, 128, 128, 1, 512, 1}, // STM32G4
		{170000000, 1, 256, 1, 128, 128, 1, 512, 1}, // STM32G4 at full speed
	} {
		for _, rate := range []uint32{100000, 125000, 250000, 500000, 1000000} {
			b, err := calcTiming(l, rate)
			if err != nil {
				t.Errorf("%d at %d: %v", l.clock, rate, err)
				continue
			}
			tq := 1 + b.tseg1 + b.tseg2
			if l.clock/(b.brp*tq) != rate || l.clock%(b.brp*tq) != 0 {
				t.Errorf("%d at %d: wrong rate %+v", l.clock, rate, b)
			}
			if sp := float64(1+b.tseg1) / float64(tq); sp < 0.74 || sp > 0.86 {
				t.Errorf("%d at %d: sample point %.2f", l.clock, rate, sp)
			}
			if b.tseg1 < 2 || b.tseg1 > l.tseg1Max || b.tseg2 > l.tseg2Max || b.sjw > l.sjwMax || b.sjw < 1 {
				t.Errorf("%d at %d: out of range %+v", l.clock, rate, b)
			}
		}
	}
	if _, err := calcTiming(btLimits{48000000, 1, 16, 1, 8, 4, 1, 1024, 1}, 7); err == nil {
		t.Error("accepted 7 bit/s")
	}
}

func TestPlayback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	os.WriteFile(path, []byte("(10.000000) can0 100#01\n\n(10.200000) can0 101#02\n(99.000000) can0 102#03\n"), 0o600)
	s, err := OpenLog(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	s.Read()
	if f, err := s.Read(); err != nil || f.ID != 0x101 {
		t.Fatal(f, err)
	}
	if d := time.Since(begin); d < 90*time.Millisecond || d > 400*time.Millisecond {
		t.Errorf("0.2 s at 2x took %v", d)
	}
	time.AfterFunc(20*time.Millisecond, func() { s.Close() })
	if _, err := s.Read(); err != ErrClosed {
		t.Errorf("close during a long gap: %v", err)
	}
}
