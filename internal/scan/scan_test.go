package scan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"canmon/internal/can"
	"canmon/internal/monitor"
	"canmon/internal/obd"
	"canmon/internal/sim"
)

func TestMain(m *testing.M) {
	pause = 20 * time.Millisecond
	obd.SetShortWaits()
	watchEvery = 50 * time.Millisecond
	// Small ranges, with the places where the simulated cars have data.
	usual = map[string][2][]ids{
		"vag":   {{{0x1000, 0x1020}, {0x11B0, 0x1240}, {0xF15A, 0xF15C}, {0x1300, 0x1302}}, {{0x0280, 0x0288}, {0x04A0, 0x04A3}, {0x0600, 0x0603}, {0x1000, 0x1002}, {0x2200, 0x2208}}},
		"psa":   {{{0xD400, 0xD440}}, {{0xD400, 0xD406}}},
		"honda": {{{0x2000, 0x2003}}, {{0x200E, 0x2014}}},
		"":      {{{0x0100, 0x0106}}, {{0x0100, 0x0106}}},
	}
	os.Exit(m.Run())
}

// cut is an adapter with which something happens after a number of lines.
type cut struct {
	*sim.ELM
	left int
	then func()
}

func (c *cut) Write(b []byte) (int, error) {
	if c.left--; c.left == 0 {
		c.then()
	}
	return c.ELM.Write(b)
}

func elm(t *testing.T, port io.ReadWriteCloser) *obd.Reader {
	l, err := obd.NewELM(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return obd.NewReader(l)
}

func bus(t *testing.T, b *sim.Bus) *obd.Reader {
	var m *monitor.Monitor
	l := obd.NewCANLink(func(f can.Frame) error { return m.Send(f) })
	m = monitor.Start(b, nil, l.Deliver, func(monitor.Batch) {}, func(error) {})
	t.Cleanup(func() { l.Close(); m.Stop() })
	return obd.NewReader(l)
}

func quiet(Progress) {}

func options(level, state string) Options { return Options{Parked: true, Level: level, State: state} }

func run(t *testing.T, s *Scan, r *obd.Reader, o Options) {
	t.Helper()
	if err := s.Run(context.Background(), r, o, quiet); err != nil {
		t.Fatal(err)
	}
}

func build(t *testing.T, s *Scan) (*File, string) {
	t.Helper()
	f, err := s.Build(Details{Car: Car{Make: s.car.Maker, Model: s.car.Model, Year: s.car.Year}, Notes: "My VIN is " + strings.ToLower(sim.ParkedVIN) + ", number 274913."})
	if err != nil {
		t.Fatal(err)
	}
	text, err := f.Text()
	if err != nil {
		t.Fatal(err)
	}
	return f, string(text)
}

func (f *File) of(state, unit string) *FileRound {
	for i := range f.Rounds {
		if f.Rounds[i].State == state && f.Rounds[i].Unit == unit {
			return &f.Rounds[i]
		}
	}
	return &FileRound{}
}

// checkPrivate looks for everything that identifies the parked car.
func checkPrivate(t *testing.T, text string) {
	t.Helper()
	tail := sim.ParkedVIN[11:]
	for what, x := range map[string]string{
		"VIN": sim.ParkedVIN, "end of VIN": tail, "VIN in hex": fmt.Sprintf("%X", tail), "part of VIN": fmt.Sprintf("%X", tail[1:5]), "VIN as number": "0431E1",
		"VIN of a used part": "308652", "same in hex": fmt.Sprintf("%X", "308652"),
		"serial": sim.ParkedSerial, "serial in hex": fmt.Sprintf("%X", sim.ParkedSerial), "serial of ABS": "1803279351",
	} {
		if strings.Contains(strings.ToUpper(text), x) {
			t.Errorf("the file contains the %s (%s)", what, x)
		}
	}
}

func TestParkedCar(t *testing.T) {
	for name, open := range map[string]func(*testing.T, bool) *obd.Reader{
		"elm": func(t *testing.T, on bool) *obd.Reader { return elm(t, sim.NewParkedELM(on)) },
		"can": func(t *testing.T, on bool) *obd.Reader { return bus(t, sim.NewParkedBus(on)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &Scan{}
			run(t, s, open(t, false), options(Normal, EngineOff))
			run(t, s, open(t, true), options(Normal, Idle)) // connected again
			f, text := build(t, s)
			checkPrivate(t, text)
			if f.Car.VINStart != sim.ParkedVIN[:11] || !strings.HasPrefix(f.Name(), "volkswagen-golf-7-2018-") {
				t.Errorf("%+v %s", f.Car, f.Name())
			}
			if len(f.Units) != 5 || f.Units[0].Groups != 3 || f.Units[0].Unknown != "left_out" {
				t.Errorf("%+v", f.Units)
			}
			off, idle := f.of(EngineOff, "7E0"), f.of(Idle, "7E0")
			if !off.Complete || !idle.Complete || len(f.Rounds) != 9 { // the airbag had nothing to repeat
				t.Errorf("%d rounds", len(f.Rounds))
			}
			for req, want := range map[string]string{"2211BD": "6211BD0E61", "0105": "410582", "0601": "4601810A0BB80000FFFF", "020C00": "420C000C80", "010C": "410C0000",
				"0902": "490201" + fmt.Sprintf("%X", sim.ParkedVIN[:11]) + "xxxxxxxxxxxx", "221234": "6212340102" + fmt.Sprintf("%X", sim.ParkedVIN[:11]) + "xxxxxxxxxxxx0304"} {
				if a := off.Answers[req]; len(a) != 1 || a[0] != want {
					t.Errorf("%s = %q, want %s", req, a, want)
				}
			}
			if n := len(idle.Answers["010C"]); n < 2 || n > readings || len(idle.Speed["010C"]) != n {
				t.Errorf("engine speed: %q with %q", idle.Answers["010C"], idle.Speed["010C"])
			}
			if len(idle.Answers["2211BD"]) != 1 || len(idle.Refused) != 0 {
				t.Errorf("second round: %+v", idle)
			}
			// Every identifier of the ranges has an answer or a refusal.
			for id := 0x1000; id <= 0x1020; id++ {
				x := fmt.Sprintf("%04X", id)
				refused := slices.ContainsFunc(off.Refused, func(r [3]string) bool { return r[0] <= x && x <= r[1] && r[2] == "31" })
				if answered := off.Answers["22"+x] != nil; answered == refused {
					t.Errorf("%s: answered %v, refused %v", x, answered, refused)
				}
			}
			abs := f.Units[2]
			if abs.Request != "713" || abs.Reply != "77D" || abs.Faults["190209"] != "5902FF40351309" || abs.Faults["1904403513FF"] == "" || abs.Identity["F18C"] != "62F18Cxxxxxxxxxx" {
				t.Errorf("%+v", abs)
			}
			if x := f.of(EngineOff, "714").Answers; x["222203"][0] != "62220301E240" || x["220601"][0] != "62060100xxxxxxFF" {
				t.Errorf("%v", x)
			}
			if len(f.Hidden) != 3 || (name == "elm") != (len(f.Log) > 100) {
				t.Errorf("%+v, %d log lines", f.Hidden, len(f.Log))
			}
			var file bytes.Buffer
			if err := f.Write(&file); err != nil {
				t.Fatal(err)
			}
			back, err := Read(&file)
			if err != nil {
				t.Fatal(err)
			}
			if again, _ := back.Text(); string(again) != text {
				t.Error("reading the file gives something else")
			}
			if err := s.Run(context.Background(), s.reader, options(Normal, Idle), quiet); err != errDone {
				t.Errorf("same round again: %v", err)
			}
		})
	}
}

func TestOtherCars(t *testing.T) {
	for name, c := range map[string]struct {
		port  func() *sim.ELM
		vin   string
		check func(*testing.T, *File)
	}{
		"civic": {sim.NewCivicELM, "JHMFD30008S", func(t *testing.T, f *File) {
			r := f.of(Idle, "18DA01F1")
			if len(f.Units) != 4 || !f.Network.Extended || f.Network.Protocol != 7 || len(r.Answers["222010"]) != 1 || r.Answers["222013"] != nil {
				t.Errorf("%+v %+v", f.Units, r)
			}
		}},
		"vivaro": {sim.NewVivaroELM, "VXEVJYHV700", func(t *testing.T, f *File) {
			if !f.Network.BroadcastOnly || f.Units[0].Request != "7DF" || len(f.of(Idle, "7DF").Refused) != 0 {
				t.Errorf("%+v", f.Units[0])
			}
			if a := f.of(Idle, "6A8").Answers; a["22D415"][0] != "62D4150C84" || len(a) < 50 {
				t.Errorf("%d answers", len(a))
			}
			if u := f.Units[slices.IndexFunc(f.Units, func(u FileUnit) bool { return u.Request == "752" })]; u.Faults["17FF00"] != "5701923460" {
				t.Errorf("%+v", u)
			}
			// Why a control unit gives no faults.
			if o := f.of(Idle, "744").Other; o["190209"] != "31" || o["190208"] != "31" || o["1902FF"] != "31" || o["1802FF00"] != "31" || o["17FF00"] != "31" {
				t.Errorf("airbag: %+v", o)
			}
		}},
		"old": {sim.NewOldELM, "JTD00000000", func(t *testing.T, f *File) {
			if !f.Network.Older || f.Network.Protocol != 3 || len(f.Units) != 1 || len(f.Rounds) != 1 || len(f.Rounds[0].Answers) < 15 || f.Units[0].Faults["03"] != "4304030001710420"+"0442" {
				t.Errorf("%+v %+v", f.Network, f.Units)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			port := c.port()
			s := &Scan{}
			o := options(Normal, Idle)
			err := s.Run(context.Background(), elm(t, port), o, quiet)
			if err != nil {
				t.Fatal(err)
			}
			f, _ := build(t, s)
			if f.Car.VINStart != c.vin {
				t.Errorf("VIN start %q", f.Car.VINStart)
			}
			c.check(t, f)
			checkSent(t, port)
		})
	}
}

// checkSent checks everything that the adapter was told to send.
func checkSent(t *testing.T, port *sim.ELM) {
	t.Helper()
	for _, line := range port.Lines {
		if strings.HasPrefix(line, "AT") {
			continue
		}
		req := bytesOf(line[:len(line)/2*2])
		if !obd.AllowedInScan(req) {
			t.Errorf("sent %s", line)
		}
	}
}

func TestDeep(t *testing.T) {
	t.Parallel()
	port := sim.NewParkedELM(false)
	ctx, stop := context.WithCancel(context.Background())
	r := elm(t, &cut{port, 3000, stop}) // all of it is not needed here
	s := &Scan{}
	found, err := s.Find(context.Background(), r, quiet)
	if err != nil || len(found.Units) != 5 || !found.Units[4].Deep {
		t.Fatalf("%+v %v", found, err)
	}
	if err := s.Run(context.Background(), r, options(Deep, EngineOff), quiet); err == nil {
		t.Error("deep without a control unit")
	}
	o := options(Deep, EngineOff)
	o.Units = []string{"715"}
	if err := s.Run(ctx, r, o, quiet); err != nil {
		t.Fatal(err)
	}
	st, err := s.Status()
	if err != nil || !st.Open || st.Rounds[0].Complete {
		t.Errorf("%+v %v", st, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	f, text := build(t, s)
	checkPrivate(t, text)
	if x := f.of(EngineOff, "715"); x.Complete || len(x.Refused) == 0 || x.Refused[0][0] != "0000" {
		t.Errorf("%+v", x)
	}
	checkSent(t, port)
}

// A pause and a lost connection must not lose or repeat anything.
func TestContinue(t *testing.T) {
	t.Parallel()
	whole, parts := &Scan{}, &Scan{}
	run(t, whole, elm(t, sim.NewParkedELM(false)), options(Normal, EngineOff))
	o := options(Normal, EngineOff)
	pauses := 0
	for {
		ctx, stop := context.WithCancel(context.Background())
		port := &cut{sim.NewParkedELM(false), 97, stop}
		lost := pauses%2 == 1
		if lost {
			port.then = func() { port.Close() }
		}
		err := parts.Run(ctx, elm(t, port), o, quiet)
		stop()
		if st, _ := parts.Status(); len(st.Rounds) > 0 && !st.Open {
			break
		}
		if errors.Is(err, obd.ErrLost) != lost || !lost && err != nil {
			t.Fatalf("interruption %d: %v", pauses, err)
		}
		if pauses++; pauses > 100 {
			t.Fatal("does not get any further")
		}
	}
	if pauses < 3 {
		t.Errorf("only %d interruptions", pauses)
	}
	a, _ := build(t, whole)
	b, _ := build(t, parts)
	for _, u := range a.Units {
		x, y := a.of(EngineOff, u.Request), b.of(EngineOff, u.Request)
		if fmt.Sprint(x.Answers, x.Refused) != fmt.Sprint(y.Answers, y.Refused) {
			t.Errorf("%s differs after interruptions:\n%v %v\n%v %v", u.Name, x.Answers, x.Refused, y.Answers, y.Refused)
		}
	}
	other := &Scan{}
	ctx, stop := context.WithCancel(context.Background())
	if err := other.Run(ctx, elm(t, &cut{sim.NewParkedELM(false), 200, stop}), o, quiet); err != nil {
		t.Fatal(err)
	}
	if err := other.Run(context.Background(), elm(t, sim.NewVivaroELM()), o, quiet); err != ErrOtherCar {
		t.Errorf("another car: %v", err)
	}
}

func TestRefusesToStart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		port *sim.ELM
		o    Options
		want error
	}{
		"not parked":   {sim.NewParkedELM(false), Options{Level: Quick, State: EngineOff}, ErrNotParked},
		"moving":       {sim.NewELM(), options(Quick, Idle), ErrMoving},
		"engine runs":  {sim.NewParkedELM(true), options(Quick, EngineOff), ErrRunning},
		"engine stops": {sim.NewParkedELM(false), options(Quick, Idle), ErrStanding},
	} {
		s := &Scan{}
		if err := s.Run(context.Background(), elm(t, c.port), c.o, quiet); err != c.want || len(s.rounds) != 0 {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := s.Build(Details{}); err == nil {
			t.Errorf("%s: made a file of nothing", name)
		}
		checkSent(t, c.port)
	}
}

// changing is a car of which the standard values can be set.
type changing struct {
	mu                 sync.Mutex
	speed, rpm, millis int
}

func (c *changing) set(speed, rpm, millis int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.speed, c.rpm, c.millis = speed, rpm, millis
}

func TestWatch(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		speed, rpm, millis int
		state              string
		want               error
		warning            bool
	}{
		"fine":        {0, 0, 12500, EngineOff, nil, false},
		"weak":        {0, 0, 12100, EngineOff, nil, true},
		"empty":       {0, 0, 11700, EngineOff, ErrBattery, false},
		"drives off":  {1, 3200, 14000, Idle, ErrMoving, false},
		"started":     {0, 3200, 14000, EngineOff, ErrRunning, false},
		"stalled":     {0, 0, 12500, Idle, ErrStanding, false},
		"idles, weak": {0, 3200, 11000, Idle, nil, false},
	} {
		car := &changing{}
		car.set(c.speed, c.rpm, c.millis)
		s := &Scan{ctx: context.Background(), has: map[byte]bool{0x0D: true, 0x0C: true, 0x42: true}, options: Options{State: c.state}}
		s.reader = obd.NewReader(car)
		if err := s.watch(true); err != c.want || (s.warning != "") != c.warning {
			t.Errorf("%s: %v, warning %q", name, err, s.warning)
		}
	}
}

func (c *changing) Request(req []byte) ([]byte, error) { return c.ScanTo(obd.Unit{}, req) }
func (c *changing) Close() error                       { return nil }
func (c *changing) Network() obd.Network               { return obd.Network{} }
func (c *changing) ScanTo(_ obd.Unit, req []byte) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch req[1] {
	case 0x0D:
		return []byte{0x41, 0x0D, byte(c.speed)}, nil
	case 0x0C:
		return []byte{0x41, 0x0C, byte(c.rpm >> 8), byte(c.rpm)}, nil
	}
	return []byte{0x41, 0x42, byte(c.millis >> 8), byte(c.millis)}, nil
}

func TestHide(t *testing.T) {
	h := &hider{secret: secret, places: map[string]int{}}
	h.addVIN("WVWZZZAUZJW274913")
	h.addSerial([]byte("0012345678  "), nil)
	h.addSerial([]byte{0, 0, 0, 0, 0, 0}, nil)
	for _, c := range []struct{ request, reply, want string }{
		{"22F190", "62F190" + fmt.Sprintf("%X", "WVWZZZAUZJW274913"), "62F190" + fmt.Sprintf("%X", "WVWZZZAUZJW") + "xxxxxxxxxxxx"},
		{"22F190", "62F190FFFFFF", "62F190xxxxxx"},             // too short to know what it is
		{"220100", "6201000274913FFF", "6201000xxxxxxFFF"},     // digits, halfway a byte
		{"220100", "6201000431E1", "620100xxxxxx"},             // as a number
		{"220100", "620100003237343900", "62010000xxxxxxxx00"}, // four characters of it
		{"220100", "6201000012345678", "620100xxxxxxxxxx"},
		{"220100", "620100000000000000", "620100000000000000"},
		{"22F18C", "62F18C41", "62F18Cxx"},
	} {
		if got := h.reply(c.request, bytesOf(c.reply)); got != c.want {
			t.Errorf("%s: %s, want %s", c.reply, got, c.want)
		}
	}
	// A VIN that ends in zeros must not hide every zero.
	z := &hider{secret: secret, places: map[string]int{}}
	z.addVIN("JHMFD30008S000000")
	if got := z.reply("220100", bytesOf("620100000000000000")); got != "620100000000000000" {
		t.Error(got)
	}
	log := h.log([]string{"> 0902", "< 014", "< 0:490201575657", "> 010C1", "< 410C0BB8", "> ATZ", "< ELM327 v1.4", "> 22F18C", "< 62F18C41", "> 09021", "< 7F0912"})
	if want := []string{"> 0902", "< 014", "< 0:xxxxxxxxxxxx", "> 010C1", "< 410C0BB8", "> ATZ", "< ELM327 v1.4", "> 22F18C", "< xxxxxxxx", "> 09021", "< 7F0912"}; !slices.Equal(log, want) {
		t.Errorf("%q", log)
	}
	if got := h.text("vin wvwzzzauzjw274913, 05E906018AB"); got != "vin wvwzzzauzjwxxxxxx, 05E906018AB" {
		t.Error(got)
	}
	if h.check(&File{Notes: "WVWZZZAUZJW274913"}) == nil || h.check(&File{Log: []string{"323734393133"}}) == nil {
		t.Error("the last check missed a VIN")
	}
}

func TestRead(t *testing.T) {
	for _, text := range []string{"", "hello", "\x1f\x8b"} {
		if _, err := Read(strings.NewReader(text)); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
	for _, f := range []*File{{Format: 0}, {Format: 2}} {
		var b bytes.Buffer
		f.Write(&b)
		if _, err := Read(&b); err == nil {
			t.Errorf("format %d was accepted", f.Format)
		}
	}
}

func TestSpeed(t *testing.T) {
	var v speed
	now := time.Now()
	for i := 0; i <= 20; i++ { // a group of three every 100 ms
		v.count([]byte{0x22, 1, 2, 3, 4, 5, 6}, now.Add(time.Duration(i)*100*time.Millisecond))
	}
	if v.requests != 10 || v.addresses != 30 {
		t.Errorf("%v requests and %v addresses per second", v.requests, v.addresses)
	}
}

// A scan through a cheap copy that gets stuck finds the same as through a good
// one, except for the one reply that it can never handle.
func TestPoorAdapter(t *testing.T) {
	t.Parallel()
	good, poor := &Scan{}, &Scan{}
	port := sim.NewParkedELM(false)
	port.Poor = true
	o := options(Normal, EngineOff)
	run(t, good, elm(t, sim.NewParkedELM(false)), o)
	run(t, poor, elm(t, port), o)
	a, _ := build(t, good)
	b, text := build(t, poor)
	checkPrivate(t, text)
	if len(b.Units) != len(a.Units) || len(a.Units) < 5 {
		t.Fatalf("%d control units, want %d", len(b.Units), len(a.Units))
	}
	compared := 0
	for i, u := range a.Units {
		if !reflect.DeepEqual(b.Units[i].Faults, u.Faults) || !reflect.DeepEqual(b.Units[i].Identity, u.Identity) {
			t.Errorf("%s: %+v, want %+v", u.Request, b.Units[i], u)
		}
		x, y := a.of(EngineOff, u.Request).Answers, b.of(EngineOff, u.Request).Answers
		compared += len(x)
		for req := range x {
			if _, ok := y[req]; ok == (req == "22F15B") {
				t.Errorf("%s %s: answered %v", u.Request, req, ok)
			}
		}
	}
	if compared < 50 {
		t.Errorf("only %d answers to compare", compared)
	}
}
