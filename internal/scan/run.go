package scan

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"canmon/internal/can"
	"canmon/internal/obd"
)

// Options are what the user chose for a round.
type Options struct {
	Parked bool     `json:"parked"`
	Level  string   `json:"level"`
	State  string   `json:"state"`
	Units  []string `json:"units"`  // for Deep: request addresses
	Hybrid bool     `json:"hybrid"` // the engine may stand still while "idling"
}

// Progress is what the window shows while a round runs.
type Progress struct {
	Text    string `json:"text"`
	Percent int    `json:"percent"`
	Left    int    `json:"left"` // seconds, estimated
	Answers int    `json:"answers"`
	Warning string `json:"warning"`
	// Speed of the last seconds; 0 while it is not known yet.
	Requests  float64 `json:"requests"`  // per second
	Addresses float64 `json:"addresses"` // per second; several fit in a request
}

var (
	ErrNotParked = errors.New("confirm first that the car is parked with the handbrake on")
	ErrMoving    = errors.New("the car is moving; a scan only works while it stands still. What was already read is kept")
	ErrRunning   = errors.New("the engine is running; for this round it must be off, with the ignition on")
	ErrStanding  = errors.New("the engine is not running; start it for this round")
	ErrBattery   = errors.New("the battery is below 11.8 V; charge it or start the engine first. What was already read is kept")
	ErrGone      = errors.New("the car does not answer any more; switch on the ignition, then continue")
	ErrOtherCar  = errors.New("this is another car than the one that was being scanned; start a new scan")
	errBusy      = errors.New("the scan is still running")
	errUnstable  = errors.New("the connection is too unstable to continue")
	errDone      = errors.New("this round is already done; do the other round, or start a new scan")
)

const (
	warnBelow = 12.2 // V, with the engine off
	stopBelow = 11.8
	most      = 3 // identifiers per request
)

// watchEvery is how often speed, engine and battery are checked.
var watchEvery = 3 * time.Second

type unit struct {
	obd.Target
	identity map[string][]byte
	faults   map[string][]byte
	group    int    // identifiers per request; 0: not known yet
	unknown  string // what happens with an unknown identifier in a group
	no22     bool   // does not know service 22
	silent   bool   // stopped answering
	notes    []string
}

type span struct {
	from, to uint16
	code     byte
}

// answers are the replies of one control unit in one round.
type answers struct {
	raw     map[string][][]byte // by request; more than one if it changes
	rpm     map[string][]string // engine speed with each of them
	refused []span
	other   map[string]byte // refused requests of other services
	asked   map[uint16]bool
	quiet   int // identifiers in a row without any reply
	n       int
	took    time.Duration
}

type round struct {
	state    string
	started  time.Time
	jobs     []*job
	at       int
	complete bool
	closed   bool
	data     []*answers
}

// Scan is a scan of one car. It continues with another Reader after a lost
// connection.
type Scan struct {
	mu       sync.Mutex // held while something runs
	ctx      context.Context
	reader   *obd.Reader
	progress func(Progress)
	shown    time.Time
	speed    speed

	car      obd.Car
	vin, cal []byte // replies that recognise the car
	network  obd.Network
	adapter  Adapter
	log      []string
	has      map[byte]bool // PIDs of the engine
	units    []*unit
	rounds   []*round
	level    string
	options  Options

	checked time.Time
	missed  int
	errors  int // in a row
	warning string
	battery float64
}

func (s *Scan) begin(ctx context.Context, r *obd.Reader, progress func(Progress)) error {
	if !s.mu.TryLock() {
		return errBusy
	}
	s.ctx, s.progress, s.shown, s.missed, s.errors = ctx, progress, time.Time{}, 0, 0
	s.speed = speed{}
	if s.reader == r && s.units != nil {
		return nil
	}
	if err := s.meet(r); err != nil {
		s.mu.Unlock()
		return err
	}
	return nil
}

// meet finds out which car this is, or whether it is still the same one.
func (s *Scan) meet(r *obd.Reader) error {
	say := func(text string) { s.progress(Progress{Text: text}) }
	who := func(req ...byte) ([]byte, error) {
		msg, err := r.Ask(obd.Unit{}, req)
		if lost(err) {
			return nil, err
		}
		return msg, nil
	}
	if s.units != nil {
		say("Checking whether this is the same car…")
		vin, err := who(0x09, 0x02)
		if err != nil {
			return err
		}
		cal, err := who(0x09, 0x04)
		if err != nil {
			return err
		}
		if vin == nil && cal == nil && (s.vin != nil || s.cal != nil) {
			return ErrGone
		}
		if string(vin) != string(s.vin) || string(cal) != string(s.cal) {
			return ErrOtherCar
		}
		s.reader = r
		return nil
	}
	say("Checking which car this is…")
	car, err := r.Detect()
	if err != nil {
		return err
	}
	s.has = map[byte]bool{}
	for _, v := range car.Values {
		var pid byte
		if n, _ := fmt.Sscanf(v.ID, "01:%02X", &pid); n == 1 {
			s.has[pid] = true
		}
	}
	if s.vin, err = who(0x09, 0x02); err != nil {
		return err
	}
	if s.cal, err = who(0x09, 0x04); err != nil {
		return err
	}
	s.reader = r
	// Nothing more than normal use until it is certain that the car stands still.
	if speed, err := s.pid(0x0D, 1); err != nil {
		return err
	} else if speed > 0 {
		s.reader = nil
		return ErrMoving
	}
	targets, err := r.Targets(say)
	if err != nil {
		return err
	}
	s.car, s.network = car, r.Network()
	s.adapter.Version, s.adapter.CountsLines, s.log, _ = r.Adapter()
	for _, t := range targets {
		s.units = append(s.units, &unit{Target: t, identity: map[string][]byte{}, faults: map[string][]byte{}})
	}
	return nil
}

// Found is what is known before anything is scanned.
type Found struct {
	Car   obd.Car     `json:"car"`
	Units []FoundUnit `json:"units"`
}

type FoundUnit struct {
	Request string `json:"request"`
	Name    string `json:"name"`
	Deep    bool   `json:"deep"` // can be asked for every identifier
}

// Find looks for the control units, so that some can be chosen for Deep.
func (s *Scan) Find(ctx context.Context, r *obd.Reader, progress func(Progress)) (Found, error) {
	if err := s.begin(ctx, r, progress); err != nil {
		return Found{}, err
	}
	defer s.mu.Unlock()
	return s.found(), nil
}

func (s *Scan) found() Found {
	f := Found{Car: s.car, Units: []FoundUnit{}}
	for _, u := range s.units {
		request, _ := u.Address()
		f.Units = append(f.Units, FoundUnit{request, u.Name, !u.Shared && request != ""})
	}
	return f
}

// Run does a round, or continues the one that was interrupted. When it
// returns, everything that was read is kept. A cancelled ctx is a pause.
func (s *Scan) Run(ctx context.Context, r *obd.Reader, o Options, progress func(Progress)) error {
	if !o.Parked {
		return ErrNotParked
	}
	if o.State != EngineOff && o.State != Idle || o.Level != Quick && o.Level != Normal && o.Level != Deep {
		return errors.New("choose how much to scan, and whether the engine is running")
	}
	if err := s.begin(ctx, r, progress); err != nil {
		return err
	}
	defer s.mu.Unlock()
	cur := s.open()
	if cur != nil {
		o = s.options // the choices of the interrupted round
	} else {
		if slices.ContainsFunc(s.rounds, func(r *round) bool { return r.state == o.State }) {
			return errDone
		}
		if len(s.rounds) > 0 {
			o.Level = s.level
		} else if o.Level == Deep && len(o.Units) == 0 {
			return errors.New("choose at least one control unit for a deep scan")
		}
	}
	before := s.options
	s.options = o
	if err := s.watch(true); err != nil {
		if cur == nil {
			s.options = before
		}
		return err
	}
	if cur == nil {
		s.level = o.Level
		cur = &round{state: o.State, started: time.Now()}
		for range s.units {
			cur.data = append(cur.data, &answers{raw: map[string][][]byte{}, rpm: map[string][]string{}, other: map[string]byte{}, asked: map[uint16]bool{}})
		}
		s.rounds = append(s.rounds, cur)
		cur.jobs = s.plan(o)
	}
	for cur.at < len(cur.jobs) {
		j := cur.jobs[cur.at]
		s.show(j)
		if err := j.run(j); err != nil {
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}
		cur.at++
	}
	cur.complete, cur.closed = true, true
	return nil
}

// open returns the round that can continue.
func (s *Scan) open() *round {
	if n := len(s.rounds); n > 0 && !s.rounds[n-1].closed {
		return s.rounds[n-1]
	}
	return nil
}

// Close ends an interrupted round; what it read is kept.
func (s *Scan) Close() error {
	if !s.mu.TryLock() {
		return errBusy
	}
	defer s.mu.Unlock()
	if r := s.open(); r != nil {
		r.closed = true
	}
	return nil
}

// Status tells how far the scan is.
type Status struct {
	Rounds []RoundStatus `json:"rounds"`
	Open   bool          `json:"open"` // the last round can continue
	Level  string        `json:"level"`
}

type RoundStatus struct {
	State    string `json:"state"`
	Complete bool   `json:"complete"`
	Answers  int    `json:"answers"`
}

func (s *Scan) Status() (Status, error) {
	if !s.mu.TryLock() {
		return Status{}, errBusy
	}
	defer s.mu.Unlock()
	out := Status{Rounds: []RoundStatus{}, Open: s.open() != nil, Level: s.level}
	for _, r := range s.rounds {
		out.Rounds = append(out.Rounds, RoundStatus{r.state, r.complete, r.count()})
	}
	return out, nil
}

func (r *round) count() (n int) {
	for _, d := range r.data {
		n += len(d.raw)
	}
	return n
}

func lost(err error) bool { return errors.Is(err, obd.ErrLost) || errors.Is(err, can.ErrClosed) }

// speed measures how fast the car is asked, once per second.
type speed struct {
	since               time.Time
	asked, ids          int
	requests, addresses float64 // per second
}

func (v *speed) count(req []byte, now time.Time) {
	if v.since.IsZero() {
		v.since = now
		return
	}
	v.asked++
	if req[0] == 0x22 {
		v.ids += (len(req) - 1) / 2
	} else {
		v.ids++
	}
	t := now.Sub(v.since).Seconds()
	if t < 1 {
		return
	}
	v.requests, v.addresses = float64(v.asked)/t, float64(v.ids)/t
	v.since, v.asked, v.ids = now, 0, 0
}

// show tells the window how far the round is, a few times per second.
func (s *Scan) show(j *job) {
	if time.Since(s.shown) < 250*time.Millisecond {
		return
	}
	s.shown = time.Now()
	r := s.rounds[len(s.rounds)-1]
	left, done := 0, r.at
	for _, x := range r.jobs[r.at:] {
		left += x.cost(x)
	}
	n, took := 0, time.Duration(0)
	for _, d := range r.data {
		n += d.n
		took += d.took
	}
	p := Progress{Text: j.text, Answers: r.count(), Warning: s.warning, Requests: s.speed.requests, Addresses: s.speed.addresses}
	if len(j.ids) > 0 && j.at < len(j.ids) {
		p.Text += fmt.Sprintf(" (%04X)", j.ids[j.at])
	}
	if n > 0 {
		p.Left = int((took / time.Duration(n) * time.Duration(left)).Seconds())
		p.Percent = min(99, 100*n/(n+left))
	} else {
		p.Percent = 100 * done / len(r.jobs)
	}
	s.progress(p)
}

// ---- Asking ----

const (
	answered = -1
	noReply  = -2
)

// ask sends one request. The result is answered, noReply or the code of the
// refusal. An error means that the scan cannot go on now.
func (s *Scan) ask(i int, req ...byte) ([]byte, int, error) {
	for try := 0; ; try++ {
		if err := s.ctx.Err(); err != nil {
			return nil, 0, err
		}
		if err := s.watch(false); err != nil {
			return nil, 0, err
		}
		r := s.rounds[len(s.rounds)-1]
		d := r.data[i]
		begin := time.Now()
		msg, err := s.reader.Ask(s.units[i].Unit, req)
		d.n++
		d.took += time.Since(begin)
		s.speed.count(req, time.Now())
		s.show(r.jobs[r.at])
		var refused obd.Refused
		switch {
		case err == nil:
			s.errors = 0
			return msg, answered, nil
		case errors.As(err, &refused):
			s.errors = 0
			if refused.Code == 0x21 && (try < 3 || req[0] == 0x19 && try < 15) { // busy, ask again
				time.Sleep(pause / 4)
				continue
			}
			return nil, int(refused.Code), nil
		case lost(err) || errors.Is(err, obd.ErrNotAllowed):
			return nil, 0, err
		case errors.Is(err, obd.ErrNoAnswer):
			return nil, noReply, nil // watch notices a car that is gone
		}
		if s.errors++; s.errors >= 10 {
			return nil, 0, fmt.Errorf("%w (%v)", errUnstable, err)
		}
		if try >= 1 {
			return nil, noReply, nil
		}
	}
}

// pid reads a standard value of the engine; -1 if the car does not have it.
func (s *Scan) pid(pid byte, size int) (int, error) {
	if !s.has[pid] {
		return -1, nil
	}
	msg, err := s.reader.Ask(obd.Unit{}, []byte{0x01, pid})
	var refused obd.Refused
	if errors.As(err, &refused) || err == nil && len(msg) < 2+size {
		return -1, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, b := range msg[2 : 2+size] {
		n = n<<8 | int(b)
	}
	return n, nil
}

// watch checks speed, engine and battery.
func (s *Scan) watch(force bool) error {
	if !force && time.Since(s.checked) < watchEvery {
		return nil
	}
	values := [3]int{}
	for i, v := range []struct {
		pid  byte
		size int
	}{{0x0D, 1}, {0x0C, 2}, {0x42, 2}} {
		n, err := s.pid(v.pid, v.size)
		if err != nil {
			if lost(err) {
				return err
			}
			if s.missed++; force || s.missed >= 3 {
				return ErrGone
			}
			return nil // try again at the next request
		}
		values[i] = n
	}
	if len(s.has) == 0 { // nothing to look at, so at least check that it is there
		if _, err := s.reader.Ask(obd.Unit{}, []byte{0x01, 0x00}); lost(err) {
			return err
		} else if errors.Is(err, obd.ErrNoAnswer) {
			return ErrGone
		}
	}
	s.missed, s.checked = 0, time.Now()
	speed, rpm := values[0], values[1]
	switch {
	case speed > 0:
		return ErrMoving
	case s.options.State == EngineOff && rpm > 0:
		return ErrRunning
	case s.options.State == Idle && rpm == 0 && !s.options.Hybrid:
		return ErrStanding
	}
	s.warning = ""
	if rpm > 0 || rpm < 0 && s.options.State == Idle {
		return nil
	}
	volts, ok := float64(values[2])/1000, values[2] > 0
	if !ok {
		volts, ok = s.reader.AdapterVoltage()
	}
	if !ok {
		return nil
	}
	s.battery = volts
	if volts < stopBelow {
		return ErrBattery
	}
	if volts < warnBelow {
		s.warning = fmt.Sprintf("The battery is at %.1f V. The scan stops below %.1f V.", volts, stopBelow)
	}
	return nil
}

// ---- Jobs ----

func (s *Scan) data(j *job) *answers { return s.rounds[len(s.rounds)-1].data[j.unit] }

func (d *answers) keep(req, msg []byte) { d.raw[obd.Hex(req)] = [][]byte{msg} }

// get asks and stores the reply.
func (s *Scan) get(j *job, req ...byte) ([]byte, int, error) {
	msg, code, err := s.ask(j.unit, req...)
	if err != nil {
		return nil, 0, err
	}
	d := s.data(j)
	switch {
	case code == answered:
		d.keep(req, msg)
	case code >= 0 && req[0] == 0x22:
		d.refuse(uint16(req[1])<<8|uint16(req[2]), byte(code))
	case code >= 0:
		d.other[obd.Hex(req)] = byte(code)
	}
	return msg, code, nil
}

func (d *answers) refuse(id uint16, code byte) {
	if n := len(d.refused); n > 0 {
		if l := &d.refused[n-1]; l.code == code && l.to != 0xFFFF && l.to+1 == id {
			l.to = id
			return
		}
	}
	d.refused = append(d.refused, span{id, id, code})
}

// offered asks which numbers a service has and then for each of them. after
// are the bytes that follow the number.
func (s *Scan) offered(j *job, service byte, after ...byte) (any bool, err error) {
	for base := 0; base <= 0xE0; base += 0x20 {
		msg, code, err := s.get(j, append([]byte{service, byte(base)}, after...)...)
		if err != nil {
			return any, err
		}
		if code != answered || len(msg) < 6 {
			return any, nil
		}
		any = true
		list, more := obd.Supported(byte(base), msg[len(msg)-4:])
		for _, n := range list {
			if _, _, err := s.get(j, append([]byte{service, n}, after...)...); err != nil {
				return any, err
			}
		}
		if !more {
			break
		}
	}
	return any, nil
}

func (s *Scan) standard(j *job) error {
	_, err := s.offered(j, 0x01)
	return err
}

func (s *Scan) tests(j *job) error {
	if any, err := s.offered(j, 0x09); err != nil {
		return err
	} else if !any {
		for _, n := range []byte{0x02, 0x04} {
			if _, _, err := s.get(j, 0x09, n); err != nil {
				return err
			}
		}
	}
	stored := false
	for _, service := range []byte{0x03, 0x07, 0x0A} {
		msg, code, err := s.ask(j.unit, service)
		if err != nil {
			return err
		}
		if code == answered {
			s.units[j.unit].faults[obd.Hex([]byte{service})] = msg
			stored = stored || service == 0x03 && len(msg) > 2 && msg[1] > 0
		}
	}
	if stored { // the values at the moment of the fault
		if _, err := s.offered(j, 0x02, 0x00); err != nil {
			return err
		}
	}
	_, err := s.offered(j, 0x06)
	return err
}

func (s *Scan) identity(j *job) error {
	u, d := s.units[j.unit], s.data(j)
	known, unknown := []uint16{}, []uint16{}
	silent := 0
	for _, id := range who {
		msg, code, err := s.ask(j.unit, 0x22, byte(id>>8), byte(id))
		if err != nil {
			return err
		}
		switch code {
		case answered:
			u.identity[fmt.Sprintf("%04X", id)] = msg
			known = append(known, id)
		case noReply:
			silent++
		case 0x11, 0x7F: // the service itself is unknown
			if len(known) == 0 {
				u.no22 = true
				return nil
			}
			unknown = append(unknown, id)
		default:
			d.refuse(id, byte(code))
			unknown = append(unknown, id)
		}
		d.asked[id] = true
		if silent >= 4 && len(known)+len(unknown) == 0 {
			u.no22 = true // maybe it knows the older questions
			return nil
		}
	}
	// Find out what a group of questions does here. Only when an unknown one
	// is left out can a refusal be trusted for the whole group.
	u.group = 1
	if len(known) == 0 || len(unknown) < 2 {
		u.unknown = "not_tested"
		return nil
	}
	req := []byte{0x22}
	for _, id := range []uint16{known[0], unknown[0], unknown[1]} {
		req = append(req, byte(id>>8), byte(id))
	}
	msg, code, err := s.ask(j.unit, req...)
	if err != nil {
		return err
	}
	single := u.identity[fmt.Sprintf("%04X", known[0])]
	switch {
	case code == answered && strings.HasPrefix(string(msg), string(single)):
		u.group, u.unknown = most, "left_out"
	case code == answered:
		u.unknown = "unclear"
	case code == noReply:
		u.unknown = "silent"
	default:
		u.unknown = "refused"
	}
	return nil
}

var pause = time.Second // shorter in tests

// awake waits for a control unit that went silent after a question, such as
// the brakes of a Caddy, which then did not answer anything any more.
func (s *Scan) awake(j *job, after string) error {
	u := s.units[j.unit]
	for try := 1; try <= 5; try++ {
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-time.After(pause):
		}
		_, code, err := s.ask(j.unit, 0x3E, 0x00)
		if err != nil {
			return err
		}
		if code != noReply {
			u.notes = append(u.notes, fmt.Sprintf("silent after %s, back after %d s", after, try))
			return nil
		}
	}
	u.notes = append(u.notes, "silent after "+after+", and stayed silent")
	return nil
}

// faultReply asks about faults. Why there is no answer is kept as well.
func (s *Scan) faultReply(j *job, req ...byte) ([]byte, bool, error) {
	msg, code, err := s.ask(j.unit, req...)
	if err != nil {
		return nil, false, err
	}
	u, name := s.units[j.unit], obd.Hex(req)
	switch {
	case code == answered:
		u.faults[name] = msg
	case code == noReply:
		if text := "no reply to " + name; !slices.Contains(u.notes, text) {
			u.notes = append(u.notes, text)
		}
	default:
		s.data(j).other[name] = byte(code)
	}
	return msg, code == answered, nil
}

func (s *Scan) faults(j *job) error {
	// Some control units do not know every selection of faults: 09 is active or
	// stored, 08 only stored, FF all.
	for _, which := range []byte{0x09, 0x08, 0xFF} {
		msg, ok, err := s.faultReply(j, 0x19, 0x02, which)
		if err != nil {
			return err
		}
		if !ok {
			if text := fmt.Sprintf("1902%02X", which); which == 0x09 && slices.Contains(s.units[j.unit].notes, "no reply to "+text) {
				if err := s.awake(j, text); err != nil {
					return err
				}
			}
			continue
		}
		n := 0
		for d := msg[min(3, len(msg)):]; len(d) >= 4 && n < 20; d, n = d[4:], n+1 {
			for _, what := range []byte{0x04, 0x06} { // values and counters stored with it
				if _, _, err := s.faultReply(j, 0x19, what, d[0], d[1], d[2], 0xFF); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, req := range [][]byte{{0x18, 0x02, 0xFF, 0x00}, {0x17, 0xFF, 0x00}} {
		if _, ok, err := s.faultReply(j, req...); err != nil || ok {
			return err
		}
	}
	return nil
}

func (s *Scan) costSweep(j *job) int {
	u := s.units[j.unit]
	if u.no22 || u.silent {
		return 0
	}
	n := u.group
	if n == 0 {
		n = most // expected
	}
	return (len(j.ids) - j.at) / n
}

// sweep asks for the identifiers in j.ids that were not asked yet.
func (s *Scan) sweep(j *job) error {
	u, d := s.units[j.unit], s.data(j)
	for j.at < len(j.ids) && !u.no22 && !u.silent {
		var ids []uint16
		next := j.at
		for ; next < len(j.ids) && len(ids) < max(1, u.group); next++ {
			if !d.asked[j.ids[next]] {
				ids = append(ids, j.ids[next])
			}
		}
		if len(ids) > 1 {
			req := []byte{0x22}
			for _, id := range ids {
				req = append(req, byte(id>>8), byte(id))
			}
			_, code, err := s.ask(j.unit, req...)
			if err != nil {
				return err
			}
			if code == 0x31 { // none of them exists
				for _, id := range ids {
					d.asked[id] = true
					d.refuse(id, 0x31)
				}
				d.quiet = 0
				ids = nil
			}
		}
		for _, id := range ids {
			_, code, err := s.get(j, 0x22, byte(id>>8), byte(id))
			if err != nil {
				return err
			}
			d.asked[id] = true
			if code != noReply {
				d.quiet = 0
				continue
			}
			if d.quiet++; d.quiet >= 40 {
				u.silent = true
				u.notes = append(u.notes, fmt.Sprintf("no reply to 40 identifiers in a row, up to %04X", id))
				break
			}
		}
		j.at = next
	}
	return nil
}

// older uses the forerunners of service 22, for units that do not know it.
func (s *Scan) older(j *job) error {
	u := s.units[j.unit]
	if !u.no22 {
		return nil
	}
	var reqs [][]byte
	for id := 0x80; id <= 0x9F; id++ {
		reqs = append(reqs, []byte{0x1A, byte(id)})
	}
	if s.level != Quick {
		for id := 0x01; id <= 0xFF; id++ {
			reqs = append(reqs, []byte{0x21, byte(id)})
		}
	}
	quiet, unknown := 0, map[byte]bool{}
	for ; j.at < len(reqs); j.at++ {
		req := reqs[j.at]
		if unknown[req[0]] {
			continue
		}
		_, code, err := s.get(j, req...)
		if err != nil {
			return err
		}
		switch code {
		case 0x11, 0x7F:
			unknown[req[0]] = true
		case noReply:
			if quiet++; quiet >= 8 {
				unknown[req[0]], quiet = true, 0
			}
		default:
			quiet = 0
		}
	}
	return nil
}

func (s *Scan) costList(j *job) int {
	if j.list != nil {
		return len(j.list) - j.at
	}
	if len(s.rounds) > 1 {
		return len(s.rounds[0].data[j.unit].raw)
	}
	return len(s.data(j).raw)
}

// again asks what answered in the first round, or was refused then because of
// the circumstances.
func (s *Scan) again(j *job) error {
	if j.list == nil {
		first := s.rounds[0].data[j.unit]
		j.list = []string{}
		for _, req := range slices.Sorted(maps.Keys(first.raw)) {
			if strings.HasPrefix(req, "22") || strings.HasPrefix(req, "21") {
				j.list = append(j.list, req)
			}
		}
		for _, r := range first.refused {
			for id := int(r.from); r.code == 0x22 && id <= int(r.to); id++ {
				j.list = append(j.list, fmt.Sprintf("22%04X", id))
			}
		}
	}
	for ; j.at < len(j.list); j.at++ {
		if _, _, err := s.get(j, bytesOf(j.list[j.at])...); err != nil {
			return err
		}
	}
	return nil
}

func bytesOf(s string) []byte {
	b, _ := hex.DecodeString(s) // written by obd.Hex
	return b
}

const readings = 5 // of something that changes

// repeat reads everything a second time, and what changed a few times more
// together with the engine speed.
func (s *Scan) repeat(j *job) error {
	d := s.data(j)
	if j.list == nil {
		j.list = []string{}
		for _, req := range slices.Sorted(maps.Keys(d.raw)) {
			b := bytesOf(req)
			if (b[0] == 0x01 && b[1]%0x20 != 0) || b[0] == 0x21 || (b[0] == 0x22 && b[1] != 0xF1 && b[1] != 0xF0) {
				j.list = append(j.list, req)
			}
		}
	}
	for ; j.at < len(j.list); j.at++ {
		req := j.list[j.at]
		first := d.raw[req][0]
		all, rpm := [][]byte{first}, []string{""}
		for len(all) < readings {
			speed := ""
			if len(all) > 1 && s.has[0x0C] {
				if msg, err := s.reader.Ask(obd.Unit{}, []byte{0x01, 0x0C}); lost(err) {
					return err
				} else if err == nil {
					speed = obd.Hex(msg)
				}
			}
			msg, code, err := s.ask(j.unit, bytesOf(req)...)
			if err != nil {
				return err
			}
			if code != answered || len(all) == 1 && string(msg) == string(first) {
				break
			}
			all, rpm = append(all, msg), append(rpm, speed)
		}
		if len(all) > 1 {
			d.raw[req], d.rpm[req] = all, rpm
		}
	}
	return nil
}
