package obd

import (
	"errors"
	"math"
	"slices"
	"time"
)

// What fits in one request of 7 bytes.
const (
	maxPIDs = 6
	maxDIDs = 3
)

// Reader reads live values, several per request when the car can do that.
type Reader struct {
	link       Link
	pids, dids int // most per request in this car
}

func NewReader(l Link) *Reader { return &Reader{l, 1, 1} }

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
func (r *Reader) request(mode byte, parts []part, complete bool) (map[uint16][]byte, error) {
	req := []byte{mode}
	size := 1
	for _, p := range parts {
		if mode == 0x22 {
			req = append(req, byte(p.id>>8))
		}
		req = append(req, byte(p.id))
		size += idSize(mode) + p.size
	}
	var msg []byte
	var err error
	if s, ok := r.link.(interface {
		RequestSized([]byte, int) ([]byte, error)
	}); ok && complete {
		msg, err = s.RequestSized(req, size)
	} else {
		msg, err = r.link.Request(req)
	}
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
		out[id] = b[n : n+parts[i].size]
		b = b[n+parts[i].size:]
	}
	return out
}

// decode returns NaN if a part is missing.
func (v Value) decode(have map[uint16][]byte) float64 {
	var d []byte
	for _, p := range v.parts {
		if have[p.id] == nil {
			return math.NaN()
		}
		d = append(d, have[p.id]...)
	}
	return v.calc(d)
}

func union(to, add []part) []part {
	to = slices.Clone(to)
	for _, p := range add {
		if !slices.Contains(to, p) {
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
			if u := union(g.parts, v.parts); g.mode == v.mode && len(u) <= most {
				g.parts, g.ids = u, append(g.ids, id)
				continue next
			}
		}
		gs = append(gs, &group{v.mode, v.parts, []string{id}})
	}
	out := [][]string{}
	for _, g := range gs {
		out = append(out, g.ids)
	}
	return out
}

// Read reads one group, as made by Groups.
func (r *Reader) Read(ids []string) ([]Reading, error) {
	var vs []Value
	var parts []part
	for _, id := range ids {
		v, ok := find(id)
		if !ok || len(vs) > 0 && v.mode != vs[0].mode {
			return nil, errors.New("these values cannot be read together")
		}
		vs = append(vs, v)
		parts = union(parts, v.parts)
	}
	if len(vs) == 0 {
		return []Reading{}, nil
	}
	var have map[uint16][]byte
	var err error
	most := map[byte]int{0x01: maxPIDs, 0x22: maxDIDs}[vs[0].mode]
	if len(parts) <= most && (len(parts) == 1 || r.pids > 1 && vs[0].mode == 0x01 || r.dids > 1 && vs[0].mode == 0x22) {
		have, err = r.request(vs[0].mode, parts, true)
	}
	var refused Refused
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
			one, e := r.request(vs[0].mode, []part{p}, true)
			if e != nil && !errors.As(e, &refused) {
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
		if v.Warning == notConfirmed {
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
	for base := 0; base <= 0x60; base += 0x20 {
		got, err := r.request(0x01, []part{{uint16(base), 4}}, true)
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
	have, err := r.supported()
	if err != nil {
		return Car{}, err
	}
	items, err := Identify(r.link)
	if err != nil {
		return Car{}, err
	}
	c := describeCar(items)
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
	if len(test) > 1 {
		if got, err := r.request(0x01, test, false); err == nil && len(got) == len(test) {
			r.pids = maxPIDs
		} else if errors.Is(err, ErrLost) {
			return Car{}, err
		}
	}
	if c.VAG {
		if err := r.detectVAG(&c); err != nil {
			return Car{}, err
		}
	}
	c.Grouping = r.pids > 1
	return c, nil
}

func (r *Reader) detectVAG(c *Car) error {
	var all []part
	for _, v := range vagValues {
		all = union(all, v.parts)
	}
	found := map[uint16][]byte{}
	ask := func(ps []part) error {
		got, err := r.request(0x22, ps, false)
		var refused Refused
		if errors.As(err, &refused) && refused.Code != 0x31 && len(ps) > 1 {
			// This car wants one question at a time.
			for _, p := range ps {
				one, err := r.request(0x22, []part{p}, false)
				if err != nil && !errors.As(err, &refused) && !errors.Is(err, ErrNoAnswer) {
					return err
				}
				for id, d := range one {
					found[id] = d
				}
			}
			return nil
		}
		if err != nil && !errors.As(err, &refused) {
			return err
		}
		if len(got) > 1 {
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
	for _, v := range vagValues {
		if x := v.decode(found); !math.IsNaN(x) && x >= v.low && x <= v.high {
			c.Values = append(c.Values, v)
		}
	}
	return nil
}
