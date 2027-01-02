package obd

import (
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// What fits in one request of 7 bytes.
const (
	maxPIDs = 6
	maxDIDs = 3
)

// Reader reads from a car, several values per request when the car can do that.
type Reader struct {
	link       Link
	pids, dids int // most per request in this car

	detecting atomic.Bool
	single    atomic.Bool // one question at a time, chosen or because the adapter hangs on more
	speed     Speed

	mu    sync.Mutex
	vin   string
	units []namedUnit // empty until they are known

	make     maker
	detected bool
	odometer bool     // knows the standard question about the mileage
	scanned  bool     // modules is complete
	modules  []module // of the maker, that are in this car

	counters []Counter // of the service, as they were before a reset

	silent map[Unit]time.Time // control units that did not answer, and when
}

type namedUnit struct {
	Unit
	name, calibration string
}

// Speed is how many values are asked at once.
type Speed string

const (
	Automatic Speed = "auto" // several, unless the adapter hangs on that
	Slow      Speed = "slow" // one
	Fast      Speed = "fast" // several, if the car can do that
)

var errTooFast = errors.New("this reader does not answer when several values are asked at once; choose Automatic or Slow in Settings, at Reading speed, and connect again")

// SetSpeed must be called before the reader is used. Anything unknown counts as
// Automatic.
func (r *Reader) SetSpeed(s Speed) {
	r.speed = s
	r.single.Store(s == Slow)
}

func NewReader(l Link) *Reader { return &Reader{link: l, pids: 1, dids: 1} }

// VIN is what Detect found, or "". It identifies the car, so do not show it or
// write it down where it is not needed.
func (r *Reader) VIN() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.vin
}

// known returns the control units, or only the engine if they were not found.
func (r *Reader) known() []namedUnit {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.units) == 0 {
		return []namedUnit{{name: "Engine"}}
	}
	return r.units
}

// unit returns the address of a control unit by name.
func (r *Reader) unit(name string) Unit {
	if name == psaEngine {
		return psaEngineUnit
	}
	if u, ok := publicUnits[name]; ok {
		return u
	}
	units := r.known()
	for _, u := range units {
		if u.name == name {
			return u.Unit
		}
	}
	return Unit{}
}

// findUnits asks which control units there are, and what each of them is.
func (r *Reader) findUnits(maker string) error {
	units := []Unit{{}}
	if a, ok := r.link.(addressed); ok {
		var err error
		if units, err = a.Units(); err != nil {
			return err
		}
	}
	var out []namedUnit
	for i, u := range units {
		calibration := ""
		msg, err := requestTo(r.link, u, []byte{0x09, 0x04}, 0)
		if errors.Is(err, ErrLost) {
			return err
		}
		if err == nil && len(msg) > 3 {
			calibration = printable(msg[3:min(len(msg), 19)]) // the first of them
		}
		out = append(out, namedUnit{u, nameUnit(maker, calibration, u, i == 0), calibration})
	}
	r.mu.Lock()
	r.units = out
	r.mu.Unlock()
	return nil
}

// Reading is one measured value.
type Reading struct {
	ID    string  `json:"id"`
	Name  string  `json:"-"`
	Unit  string  `json:"-"`
	Value float64 `json:"value"`
	Error string  `json:"error"`
}

var errNoValue = errors.New("no value in the reply")

func idSize(mode byte) int {
	if mode == 0x22 {
		return 2
	}
	return 1
}

// request asks for parts and returns the data of those that were answered.
func (r *Reader) request(u Unit, mode byte, parts []part, complete bool) (map[uint16][]byte, error) {
	if len(parts) > 1 && r.single.Load() {
		return r.oneByOne(u, mode, parts, complete)
	}
	got, err := r.together(u, mode, parts, complete)
	// Some copies of the ELM327 say nothing at all to a long request. Find out
	// while connecting; later it is only a hitch.
	if len(parts) > 1 && errors.Is(err, errTimeout) && !errors.Is(err, ErrLost) && r.detecting.Load() {
		if r.speed == Fast {
			return nil, errTooFast
		}
		if got, err = r.oneByOne(u, mode, parts, complete); !errors.Is(err, errTimeout) && !errors.Is(err, ErrLost) {
			r.single.Store(true)
		}
	}
	return got, err
}

// unanswered: nothing that can be used came back. One value less, but no reason
// to give up on the car.
func unanswered(err error) bool { return errors.Is(err, ErrNoAnswer) || errors.Is(err, errMissing) }

// oneByOne asks the parts in requests of their own. What is refused or not
// answered is left out, unless that is all of it.
func (r *Reader) oneByOne(u Unit, mode byte, parts []part, complete bool) (map[uint16][]byte, error) {
	out := map[uint16][]byte{}
	var problem error
	for _, p := range parts {
		got, err := r.together(u, mode, []part{p}, complete)
		var refused Refused
		if err != nil && !errors.As(err, &refused) && !unanswered(err) {
			return nil, err
		}
		if err != nil && !errors.As(problem, &refused) {
			problem = err // a refusal says more than silence
		}
		for id, d := range got {
			out[id] = d
		}
	}
	if len(out) == 0 && problem != nil {
		return nil, problem
	}
	return out, nil
}

func (r *Reader) together(u Unit, mode byte, parts []part, complete bool) (map[uint16][]byte, error) {
	req := []byte{mode}
	size := 1
	for _, p := range parts {
		if mode == 0x22 {
			req = append(req, byte(p.id>>8))
		}
		req = append(req, byte(p.id))
		size += idSize(mode) + p.size
	}
	if !complete {
		size = 0
	}
	msg, err := requestTo(r.link, u, req, size)
	if err != nil {
		return nil, err
	}
	return split(mode, msg[1:], parts), nil
}

// split takes a reply apart. It stops at the first thing it does not know,
// because the length of the rest is then unknown.
func split(mode byte, b []byte, parts []part) map[uint16][]byte {
	out := map[uint16][]byte{}
	n := idSize(mode)
	for len(b) > n {
		id := uint16(b[0])
		if n == 2 {
			id = id<<8 | uint16(b[1])
		}
		i := slices.IndexFunc(parts, func(p part) bool { return p.id == id })
		if i < 0 || out[id] != nil || len(b) < n+parts[i].size {
			break
		}
		if parts[i].open {
			out[id] = b[n:]
			break
		}
		out[id] = b[n : n+parts[i].size]
		b = b[n+parts[i].size:]
	}
	return out
}

// decode returns NaN if a part is missing.
func (v Value) decode(have map[uint16][]byte) float64 {
	var d []byte
	for _, p := range v.parts {
		if len(have[p.id]) < p.size || have[p.id] == nil {
			return math.NaN()
		}
		d = append(d, have[p.id]...)
	}
	return v.calc(d)
}

func union(to, add []part) []part {
	to = slices.Clone(to)
	for _, p := range add {
		if !slices.ContainsFunc(to, func(q part) bool { return q == p || p.open && q.open && q.id == p.id }) {
			to = append(to, p)
		}
	}
	return to
}

// Groups divides values over as few requests as possible. The values in one
// group are measured at the same moment.
func (r *Reader) Groups(ids []string) [][]string {
	type group struct {
		mode  byte
		in    string
		parts []part
		ids   []string
	}
	var gs []*group
next:
	for _, id := range ids {
		v, ok := find(id)
		if !ok {
			continue
		}
		most := r.pids
		if v.mode == 0x22 {
			most = r.dids
		}
		for _, g := range gs {
			if v.alone { // only together with what is in the same reply
				if g.mode == v.mode && g.in == v.in && len(v.parts) == 1 && len(g.parts) == 1 && g.parts[0].open && g.parts[0].id == v.parts[0].id {
					g.ids = append(g.ids, id)
					continue next
				}
				continue
			}
			if u := union(g.parts, v.parts); g.mode == v.mode && g.in == v.in && len(u) <= most {
				g.parts, g.ids = u, append(g.ids, id)
				continue next
			}
		}
		gs = append(gs, &group{v.mode, v.in, v.parts, []string{id}})
	}
	out := [][]string{}
	for _, g := range gs {
		out = append(out, g.ids)
	}
	return out
}

// silentFor is how long a control unit that did not answer is left alone.
const silentFor = 15 * time.Second

var errUnitSilent = errors.New("this control unit does not answer")

func nothing(vs []Value, why error) []Reading {
	out := []Reading{}
	for _, v := range vs {
		out = append(out, Reading{ID: v.ID, Name: v.Name, Unit: v.Unit, Error: why.Error()})
	}
	return out
}

// Read reads one group, as made by Groups.
func (r *Reader) Read(ids []string) ([]Reading, error) {
	var vs []Value
	var parts []part
	for _, id := range ids {
		v, ok := find(id)
		if !ok || len(vs) > 0 && (v.mode != vs[0].mode || v.in != vs[0].in) {
			return nil, errors.New("these values cannot be read together")
		}
		vs = append(vs, v)
		parts = union(parts, v.parts)
	}
	if len(vs) == 0 {
		return []Reading{}, nil
	}
	u := r.unit(vs[0].in)
	if vs[0].in != "" && u == (Unit{}) {
		return nil, errors.New("this car does not have this control unit")
	}
	// A control unit that went silent would slow down all other values.
	r.mu.Lock()
	at, silent := r.silent[u]
	r.mu.Unlock()
	if silent && time.Since(at) < silentFor {
		return nothing(vs, errUnitSilent), nil
	}
	var have map[uint16][]byte
	var err error
	most := map[byte]int{0x01: maxPIDs, 0x21: 1, 0x22: maxDIDs}[vs[0].mode]
	if len(parts) <= most && (len(parts) == 1 || r.pids > 1 && vs[0].mode == 0x01 || r.dids > 1 && vs[0].mode == 0x22) {
		have, err = r.request(u, vs[0].mode, parts, !vs[0].alone)
	}
	var refused Refused
	if errors.Is(err, ErrNoAnswer) && publicUnits[vs[0].in] != (Unit{}) {
		r.mu.Lock()
		if r.silent == nil {
			r.silent = map[Unit]time.Time{}
		}
		r.silent[u] = time.Now()
		r.mu.Unlock()
		return nothing(vs, errUnitSilent), nil
	}
	if err != nil && !errors.As(err, &refused) {
		return nil, err
	}
	// Ask again, one by one, for what is missing.
	if len(parts) > 1 && len(have) < len(parts) {
		if have == nil {
			have = map[uint16][]byte{}
		}
		for _, p := range parts {
			if have[p.id] != nil {
				continue
			}
			one, e := r.request(u, vs[0].mode, []part{p}, true)
			// Some cars stay silent on what they do not know.
			silent := errors.Is(e, ErrNoAnswer) && len(have) > 0
			if e != nil && !errors.As(e, &refused) && !silent {
				return nil, e
			}
			for id, d := range one {
				have[id] = d
			}
		}
		err = nil
	}
	out := []Reading{}
	for _, v := range vs {
		x := Reading{ID: v.ID, Name: v.Name, Unit: v.Unit}
		if strings.HasPrefix(v.Warning, "Not confirmed") {
			x.Name += " (not confirmed)" // for the saved file
		}
		if y := v.decode(have); !math.IsNaN(y) {
			x.Value = y
		} else if err != nil {
			x.Error = err.Error()
		} else {
			x.Error = errNoValue.Error()
		}
		out = append(out, x)
	}
	return out, nil
}

// supported returns the standard PIDs that the car offers.
func (r *Reader) supported() (map[uint16]bool, error) {
	have := map[uint16]bool{}
	for base := 0; base <= 0xC0; base += 0x20 {
		got, err := r.request(Unit{}, 0x01, []part{{id: uint16(base), size: 4}}, true)
		var refused Refused
		if base > 0 && errors.As(err, &refused) {
			break
		}
		if err != nil {
			return nil, err
		}
		bits := got[uint16(base)]
		if bits == nil {
			return nil, errors.New("unexpected reply to the question what the car supports")
		}
		for i := 0; i < 32; i++ {
			if bits[i/8]&(0x80>>(i%8)) != 0 {
				have[uint16(base+i+1)] = true
			}
		}
		if !have[uint16(base+0x20)] {
			break // the next group does not exist
		}
	}
	return have, nil
}

// Detect finds out which car this is and which values it offers.
func (r *Reader) Detect() (Car, error) {
	r.detecting.Store(true)
	defer r.detecting.Store(false)
	have, err := r.supported()
	if err != nil {
		return Car{}, err
	}
	items, err := Identify(r.link)
	if err != nil {
		return Car{}, err
	}
	c := describeCar(items)
	r.mu.Lock()
	if r.vin = items[0].Text; r.vin == notAvailable {
		r.vin = ""
	}
	r.make = maker{c.Maker, c.VAG, c.PSA}
	r.detected = true
	r.odometer = have[0xA6]
	r.mu.Unlock()
	if err := r.findUnits(c.Maker); err != nil {
		return Car{}, err
	}
	units := r.known()
	for _, u := range units {
		c.Units = append(c.Units, u.name)
	}
	if c.ECU == "" {
		c.ECU = units[0].calibration
	}
	c.Values = []Value{}
	var test []part
	for _, v := range values {
		ok := true
		for _, p := range v.parts {
			ok = ok && have[p.id]
		}
		if !ok {
			continue
		}
		c.Values = append(c.Values, v)
		if u := union(test, v.parts); len(u) <= maxPIDs {
			test = u
		}
	}
	r.pids, r.dids = 1, 1
	if len(test) > 1 && !r.single.Load() {
		if got, err := r.request(Unit{}, 0x01, test, false); err == nil && len(got) == len(test) && !r.single.Load() {
			r.pids = maxPIDs
		} else if errors.Is(err, ErrLost) || errors.Is(err, errTooFast) {
			return Car{}, err
		}
	}
	if list := map[bool][]Value{c.VAG: vagValues, c.PSA: psaValues}[true]; list != nil {
		if err := r.detectList(&c, list); err != nil {
			return Car{}, err
		}
	}
	if c.Maker == "Honda" {
		if err := r.detectHonda(&c); err != nil {
			return Car{}, err
		}
	}
	if err := r.detectPublic(&c, publicValues(r.make)); err != nil {
		return Car{}, err
	}
	c.Grouping = r.pids > 1
	c.Note = c.note(units)
	return c, nil
}

// detectHonda offers what is in the blocks of the hybrid battery.
func (r *Reader) detectHonda(c *Car) error {
	u := r.unit(hybridUnit)
	if u == (Unit{}) {
		return nil
	}
	found := map[uint16][]byte{}
	for _, v := range hondaValues {
		p := v.parts[0]
		if _, asked := found[p.id]; !asked {
			got, err := r.request(u, 0x22, v.parts, false)
			var refused Refused
			if err != nil && !errors.As(err, &refused) && !unanswered(err) {
				return err
			}
			found[p.id] = got[p.id]
		}
		if x := v.decode(found); !math.IsNaN(x) && x >= v.low && x <= v.high {
			c.Values = append(c.Values, v)
		}
	}
	return nil
}

// detectList offers the values of a list that the car really gives.
func (r *Reader) detectList(c *Car, list []Value) error {
	u := r.unit(list[0].in)
	var all []part
	for _, v := range list {
		all = union(all, v.parts)
	}
	found := map[uint16][]byte{}
	ask := func(ps []part) error {
		got, err := r.request(u, 0x22, ps, false)
		var refused Refused
		if errors.As(err, &refused) && refused.Code != 0x31 && len(ps) > 1 {
			// This car wants one question at a time.
			for _, p := range ps {
				one, err := r.request(u, 0x22, []part{p}, false)
				if err != nil && !errors.As(err, &refused) && !unanswered(err) {
					return err
				}
				for id, d := range one {
					found[id] = d
				}
			}
			return nil
		}
		if err != nil && !errors.As(err, &refused) && !errors.Is(err, errMissing) {
			return err
		}
		if len(got) > 1 && !r.single.Load() {
			r.dids = maxDIDs
		}
		for id, d := range got {
			found[id] = d
		}
		return nil
	}
	for ps := range slices.Chunk(all, maxDIDs) {
		err := ask(ps)
		if errors.Is(err, ErrNoAnswer) {
			time.Sleep(50 * time.Millisecond)
			err = ask(ps)
		}
		if errors.Is(err, ErrNoAnswer) {
			break // no maker values; the standard ones still work
		}
		if err != nil {
			return err
		}
	}
	rail, known := 0., false
	if c.VAG {
		rail, known = r.railPressure(c.Values)
	}
	for _, v := range list {
		if c.VAG && len(v.parts) == 1 && (v.parts[0].id == 0x159F || v.parts[0].id == 0x11D7) {
			if x := v.decode(found); !known || math.IsNaN(x) || x < rail*0.6 || x > rail*1.6 {
				continue // another scale, or nothing to compare with
			}
		}
		if c.VAG && strings.HasPrefix(c.Engine, "R3") && perCylinder(v) {
			continue
		}
		if x := v.decode(found); !math.IsNaN(x) && x >= v.low && x <= v.high {
			c.Values = append(c.Values, v)
		}
	}
	return nil
}

// railPressure reads the standard value for the fuel high pressure, in bar. The
// makers use several scales for their own value.
func (r *Reader) railPressure(offered []Value) (float64, bool) {
	for _, id := range []string{"01:6D", "01:23"} {
		if slices.ContainsFunc(offered, func(v Value) bool { return v.ID == id }) {
			if got, err := r.Read([]string{id}); err == nil && got[0].Error == "" && got[0].Value > 10 {
				return got[0].Value, true
			}
		}
	}
	return 0, false
}

// service reads when the car wants its inspection and oil change.
func (r *Reader) service(modules []module) (map[string]int, error) {
	out := map[string]int{}
	if !slices.ContainsFunc(modules, func(m module) bool { return m.unit == publicUnits[vagDash] }) {
		return out, nil
	}
	for _, v := range vagUnitValues {
		if v.Group != service {
			continue
		}
		got, err := r.Read([]string{v.ID})
		if errors.Is(err, ErrLost) {
			return out, err
		}
		if err == nil && got[0].Error == "" && got[0].Value >= v.low && got[0].Value <= v.high {
			out[strings.TrimPrefix(v.ID, "vag:")] = int(math.Round(got[0].Value))
		}
	}
	return out, nil
}

// perCylinder are values of which the cylinder is only known for engines with
// four. A Skoda Fabia with three also answers for "cylinder 4".
func perCylinder(v Value) bool {
	return v.Group == fire || strings.HasPrefix(v.Name, "Knock sensor level") || strings.HasSuffix(v.Name, "cylinder 4")
}

// Faults reads the faults of every control unit: the standard ones, and those
// that the maker added. progress tells what is happening.
func (r *Reader) Faults(progress func(string)) (FaultReport, error) {
	out := FaultReport{Faults: []Fault{}, Clean: []string{}}
	r.mu.Lock()
	detected := r.detected
	r.mu.Unlock()
	if _, ok := r.link.(addressed); ok && !detected {
		if _, err := r.Detect(); err != nil {
			return out, err
		}
	}
	r.mu.Lock()
	m := r.make
	r.mu.Unlock()
	units := r.known()
	seen := map[string]bool{} // control unit and code
	asked := map[string]bool{}
	bad := map[string]bool{}
	var order []string
	add := func(name string, fs []Fault, err error) {
		if !asked[name] {
			asked[name] = true
			order = append(order, name)
		}
		if err != nil { // silence must not look like "no faults"
			if errors.Is(err, ErrNoAnswer) {
				err = errUnitSilent
			}
			fs = []Fault{{Code: "", Kind: "Not read", Text: err.Error()}}
		}
		for _, f := range fs {
			f.Unit = name
			bad[name] = true
			if key := name + f.Code + f.Kind; !seen[key] {
				seen[key] = true
				out.Faults = append(out.Faults, f)
			}
		}
	}
	permanent := true
	for i, u := range units {
		progress("Reading faults: " + u.name)
		fs, err := faultsOf(r.link, u.Unit, &permanent)
		if err != nil && (i == 0 || errors.Is(err, ErrLost)) {
			return out, err
		}
		add(u.name, fs, err)
	}
	modules, err := r.scan(progress)
	if err != nil {
		return out, err
	}
	for _, x := range modules {
		name, standard := sameUnit(x.unit, units)
		if !standard {
			name = x.name
		}
		progress("Reading faults: " + name)
		fs, err := moduleFaults(r.link, x.unit, m.vag)
		if err == nil && m.vag {
			err = stored(r.link, x.unit, fs)
		}
		if errors.Is(err, ErrLost) {
			return out, err
		}
		if standard && (err != nil || m.vag && bad[name]) {
			continue // already read in the standard way, with codes that say more
		}
		add(name, fs, err)
	}
	for _, name := range order {
		if !bad[name] {
			out.Clean = append(out.Clean, name)
		}
	}
	if out.KM, err = r.mileage(modules); err != nil {
		return out, err
	}
	if out.Service, err = r.service(modules); err != nil {
		return out, err
	}
	for i := range out.Faults {
		if f := &out.Faults[i]; out.KM > 0 && f.KM > out.KM+100 { // not in the future
			f.When, f.KM = "", 0
		}
	}
	switch {
	case modulesOf(m) == nil && m.name == "":
		out.Note = "The make of this car is unknown, so only the standard control units were read."
	case modulesOf(m) == nil:
		out.Note = "For " + m.name + " the app does not know yet how to reach ABS, airbag and other control units."
	}
	return out, nil
}

// sameUnit tells whether a control unit of the maker also answered in the
// standard way, and under which name.
func sameUnit(u Unit, units []namedUnit) (string, bool) {
	if u == psaEngineUnit {
		return units[0].name, true
	}
	for _, x := range units {
		if x.flow() == u.Request && x.Extended == u.Extended {
			return x.name, true
		}
	}
	return "", false
}

// Identify reads who the engine control unit is, and which others there are.
func (r *Reader) Identify(progress func(string)) ([]Item, error) {
	out, err := Identify(r.link)
	if err != nil {
		return nil, err
	}
	units := r.known()
	if len(units) > 1 {
		for _, u := range units {
			text := u.calibration
			if text == "" {
				text = notAvailable
			}
			out = append(out, Item{"Control unit: " + u.name, text})
		}
	}
	modules, err := r.scan(progress)
	if err != nil {
		return nil, err
	}
	for _, m := range modules {
		if _, known := sameUnit(m.unit, units); known && len(units) > 1 {
			continue // already in the list
		}
		progress("Reading who this is: " + m.name)
		text := r.partNumber(m.unit)
		if text == "" {
			text = "present, does not give its number"
		}
		out = append(out, Item{"Control unit: " + m.name, text})
	}
	return out, nil
}
