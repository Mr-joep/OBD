// Package scan reads everything from a car that is needed to add support for
// it later. It only reads; see obd.AllowedInScan.
package scan

import (
	"slices"

	"canmon/internal/obd"
)

const (
	Quick  = "quick"  // standard data, faults and known identifiers
	Normal = "normal" // also the ranges where the make usually has data
	Deep   = "deep"   // also every identifier of chosen control units

	EngineOff = "engine_off"
	Idle      = "idle"
)

// who are the identifiers that tell which control unit this is.
var who = func() []uint16 {
	out := []uint16{0xF187, 0xF190, 0xF18C, 0xF17C, 0xF080, 0xF0FE}
	add := func(from, to uint16) {
		for id := from; id <= to; id++ {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	add(0xF180, 0xF19F)
	add(0xF1A0, 0xF1A5)
	return out
}()

type ids struct{ from, to int }

// usual are the ranges where a make has data: first those of the engine, then
// those of the other control units.
var usual = map[string][2][]ids{
	"vag": {
		{{0x1000, 0x21FF}, {0x2900, 0x29FF}, {0x3900, 0x39FF}, {0x4200, 0x43FF}, {0x4E00, 0x4EFF}, {0x5100, 0x51FF}, {0x5800, 0x58FF}, {0xF100, 0xF1FF}, {0xF400, 0xF4FF}},
		{{0x0200, 0x02FF}, {0x0400, 0x04FF}, {0x0600, 0x06FF}, {0x1000, 0x10FF}, {0x2200, 0x22FF}, {0xF100, 0xF1FF}}},
	"psa": {
		{{0xD400, 0xDDFF}, {0xF000, 0xF1FF}},
		{{0xD400, 0xD8FF}, {0xF000, 0xF1FF}}},
	"honda": {
		{{0x2000, 0x202F}, {0x2300, 0x23FF}, {0x2600, 0x26FF}, {0xE400, 0xE40F}, {0xE500, 0xE50F}, {0xE600, 0xE60F}, {0xE800, 0xE80F}, {0xF100, 0xF1FF}},
		{{0x2000, 0x202F}, {0x2300, 0x23FF}, {0x2600, 0x26FF}, {0xE400, 0xE40F}, {0xE500, 0xE50F}, {0xE600, 0xE60F}, {0xE800, 0xE80F}, {0xF100, 0xF1FF}}},
	"hyundai": {
		{{0x0100, 0x01FF}, {0xB000, 0xB0FF}, {0xC000, 0xC0FF}, {0xE000, 0xE0FF}, {0xF100, 0xF1FF}, {0xF400, 0xF4FF}},
		{{0x0100, 0x01FF}, {0xB000, 0xB0FF}, {0xBC00, 0xBCFF}, {0xC000, 0xC0FF}, {0xF100, 0xF1FF}}},
	"ford": {
		{{0x0300, 0x05FF}, {0x1E00, 0x1EFF}, {0xD000, 0xD1FF}, {0xDD00, 0xDDFF}, {0xF100, 0xF1FF}, {0xF400, 0xF4FF}},
		{{0x2800, 0x28FF}, {0x4000, 0x42FF}, {0x4800, 0x48FF}, {0xD000, 0xD1FF}, {0xDD00, 0xDDFF}, {0xF100, 0xF1FF}}},
	"renault": {
		{{0x2000, 0x24FF}, {0x2800, 0x28FF}, {0x3000, 0x30FF}, {0xF000, 0xF1FF}, {0xF400, 0xF4FF}},
		{{0x0200, 0x02FF}, {0x2000, 0x21FF}, {0x9000, 0x92FF}, {0xF000, 0xF1FF}}},
	"toyota": {
		{{0x0100, 0x01FF}, {0x1000, 0x11FF}, {0x1F00, 0x1FFF}, {0xF100, 0xF1FF}, {0xF400, 0xF4FF}},
		{{0x0100, 0x01FF}, {0x1000, 0x11FF}, {0x1F00, 0x1FFF}, {0xF100, 0xF1FF}}},
	"": {
		{{0x0100, 0x01FF}, {0x0300, 0x04FF}, {0x1000, 0x11FF}, {0x2000, 0x22FF}, {0xD000, 0xD0FF}, {0xDD00, 0xDDFF}, {0xF000, 0xF1FF}, {0xF400, 0xF4FF}},
		{{0x0100, 0x01FF}, {0x1000, 0x10FF}, {0x2000, 0x20FF}, {0xD000, 0xD0FF}, {0xDD00, 0xDDFF}, {0xF100, 0xF1FF}}},
}

// sameAs are makes that number their identifiers like another one.
var sameAs = map[string]string{"kia": "hyundai", "mazda": "ford", "dacia": "renault", "nissan": "renault", "subaru": "toyota", "suzuki": "toyota"}

// perUnit are ranges that only one control unit of a make has: battery, wheels
// and climate. Asking everybody would take too long.
var perUnit = map[string]map[string]ids{
	"vag":  {"710": {0x2A00, 0x2AFF}, "713": {0x1800, 0x18FF}, "712": {0x1800, 0x18FF}, "746": {0x2600, 0x26FF}},
	"ford": {"720": {0x2A00, 0x2AFF}},
}

func ranges(family, request string, engine bool) []uint16 {
	if s := sameAs[family]; s != "" {
		family = s
	}
	list, ok := usual[family]
	if !ok {
		list = usual[""]
	}
	which := 1
	if engine {
		which = 0
	}
	var out []uint16
	for _, r := range list[which] {
		out = append(out, all(r.from, r.to)...)
	}
	if r, ok := perUnit[family][request]; ok {
		out = append(out, all(r.from, r.to)...)
	}
	return out
}

func all(from, to int) []uint16 {
	out := make([]uint16, 0, to-from+1)
	for id := from; id <= to; id++ {
		out = append(out, uint16(id))
	}
	return out
}

// job is a part of a round. at is how far it is, so that it can continue
// after a pause or a lost connection.
type job struct {
	unit int
	text string
	cost func(*job) int // about how many requests are left
	run  func(*job) error
	at   int
	ids  []uint16
	list []string
}

func fixed(n int) func(*job) int { return func(*job) int { return n } }

// plan makes the jobs of a round. Later rounds repeat what answered in the
// first one: what changes between rounds helps to find the meaning.
func (s *Scan) plan(o Options) []*job {
	var js []*job
	later := len(s.rounds) > 1
	for i, u := range s.units {
		add := func(text string, cost func(*job) int, run func(*job) error, list []uint16) {
			js = append(js, &job{unit: i, text: u.Name + ": " + text, cost: cost, run: run, ids: list})
		}
		if u.Standard {
			add("standard values", fixed(45), s.standard, nil)
		}
		if later {
			add("what answered before", s.costList, s.again, nil)
			add("values that change", s.costList, s.repeat, nil)
			continue
		}
		if u.Standard {
			add("faults and test results", fixed(15), s.tests, nil)
		}
		if !u.Shared {
			add("who it is", fixed(len(who)), s.identity, nil)
			add("faults", fixed(3), s.faults, nil)
			if known := s.reader.KnownIdentifiers(u.Target); len(known) > 0 {
				add("known identifiers", s.costSweep, s.sweep, known)
			}
			request, _ := u.Address()
			if o.Level == Normal {
				add("usual identifiers", s.costSweep, s.sweep, ranges(s.car.Family(), request, engineOf(u.Target, i)))
			}
			if o.Level == Deep && slices.Contains(o.Units, request) {
				add("all identifiers", s.costSweep, s.sweep, all(0, 0xFFFF))
			}
			add("older questions", func(*job) int { return 0 }, s.older, nil)
		}
		add("values that change", s.costList, s.repeat, nil)
	}
	return js
}

// engineOf also recognises the engine of the former PSA group, which has a
// second address for its own values.
func engineOf(t obd.Target, i int) bool { return i == 0 || t.Name == "Engine" }
