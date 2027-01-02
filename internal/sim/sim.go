// Package sim imitates a car behind a CAN adapter and behind an ELM327. The
// broadcast messages are invented; requests and replies follow the OBD-II and
// UDS standards.
package sim

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"canmon/internal/can"
)

type car struct{ start time.Time }

func (c car) rpm(t time.Time) uint16 { // in 1/4 rpm
	return uint16((1800 + 1000*math.Sin(t.Sub(c.start).Seconds()/3)) * 4)
}

func (c car) speed(t time.Time) byte {
	return byte(60 + 40*math.Sin(t.Sub(c.start).Seconds()/8))
}

// reply returns the messages of an invented engine control unit. Several of the
// simulated cars use it for what their real one did not tell.
func (c car) reply(req []byte) [][]byte {
	now := time.Now()
	ok := func(data ...byte) [][]byte {
		return [][]byte{append(append([]byte{req[0] + 0x40}, req[1:]...), data...)}
	}
	refuse := func(code byte) [][]byte { return [][]byte{{0x7F, req[0], code}} }
	if len(req) == 0 {
		return nil
	}
	n := map[byte]int{0x01: 1, 0x22: 2}[req[0]]
	if n > 0 && len(req) > 1+n && (len(req)-1)%n == 0 {
		// Several questions in one: skip what is not known.
		all := []byte{req[0] + 0x40}
		for i := 1; i < len(req); i += n {
			m := c.reply(append([]byte{req[0]}, req[i:i+n]...))
			if last := m[len(m)-1]; last[0] != 0x7F {
				all = append(all, last[1:]...)
			}
		}
		if len(all) == 1 {
			return refuse(0x31)
		}
		return [][]byte{all}
	}
	switch {
	case req[0] == 0x01 && len(req) == 2:
		rpm := binary.BigEndian.AppendUint16(nil, c.rpm(now))
		v := map[byte][]byte{
			0x04: {90}, 0x05: {130}, 0x06: {130}, 0x07: {125}, 0x0B: {140}, 0x0C: rpm, 0x0D: {c.speed(now)},
			0x0E: {150}, 0x0F: {65}, 0x11: {60}, 0x20: nil, 0x2F: {160}, 0x33: {101}, 0x40: nil, 0x42: {0x37, 0x78}, 0x46: {58}, 0x5C: {135},
		}
		if req[1]%0x20 == 0 && req[1] <= 0x40 {
			var bits [4]byte
			for pid := range v {
				if i := int(pid) - int(req[1]) - 1; i >= 0 && i < 32 {
					bits[i/8] |= 0x80 >> (i % 8)
				}
			}
			return ok(bits[:]...)
		}
		if d := v[req[1]]; d != nil {
			return ok(d...)
		}
		return refuse(0x12)
	case req[0] == 0x03:
		return ok(2, 0x03, 0x00, 0xC1, 0x00) // P0300, U0100
	case req[0] == 0x07:
		return ok(0)
	case req[0] == 0x09 && len(req) == 2 && req[1] == 0x02:
		return ok(append([]byte{1}, "WVWZZZSIMULATED00"...)...)
	case req[0] == 0x09 && len(req) == 2 && req[1] == 0x04:
		return ok(append([]byte{1}, "SIM-CALIBRATION\x00"...)...)
	case req[0] == 0x22 && len(req) == 3:
		switch uint16(req[1])<<8 | uint16(req[2]) {
		case 0xF187:
			return ok([]byte("SIM906018  ")...)
		case 0xF189:
			return ok([]byte("0001")...)
		case 0xF191: // a slow answer: first "please wait"
			return append(refuse(0x78), ok([]byte("SIM907309  ")...)...)
		case 0xF197:
			return ok([]byte("Simulated engine")...)
		case 0x11F0: // follows the engine speed: 100 to 220 kPa
			return ok(binary.BigEndian.AppendUint16(nil, uint16(100+float64(c.rpm(now)/4-800)*0.06)*128)...)
		case 0xF433:
			return ok(101)
		case 0x11BD:
			return ok(0x0E, 0x61) // 95.0 °C
		case 0x10E2:
			return ok(0xFC) // 3 degrees of knock retard
		case 0x1010:
			return ok(0x03, 0xE8) // 100 Nm
		case 0x177D:
			return ok(0xFF, 0xFF, 0xFF) // not plausible
		}
		return refuse(0x31)
	}
	return refuse(0x11)
}

const step = 10 * time.Millisecond

// Bus is the car behind a CAN adapter.
type Bus struct {
	car        car
	net        network
	listenOnly bool
	tick       int
	queue      []can.Frame
	replies    chan can.Frame
	flow       chan struct{} // flow control received
	done       chan struct{}
	once       sync.Once
	Requests   func([]byte) // for tests; sees every request
}

// NewBus is a Volkswagen Golf 7 that drives. When listening only, another tester is busy asking
// for the engine speed.
func NewBus(listenOnly bool) *Bus {
	return newBus(golf, listenOnly)
}

// NewCivicBus is a Honda Civic Hybrid, which uses 29-bit IDs.
func NewCivicBus() *Bus { return newBus(civic, false) }

// NewVivaroBus is an Opel Vivaro 2023 diesel.
func NewVivaroBus() *Bus { return newBus(vivaro, false) }

// NewParkedBus is the car of NewParkedELM behind a CAN adapter.
func NewParkedBus(running bool) *Bus { return newBus(parked(running), false) }

func newBus(kind func(car) network, listenOnly bool) *Bus {
	c := car{time.Now()}
	return &Bus{car: c, net: kind(c), listenOnly: listenOnly, replies: make(chan can.Frame, 256), flow: make(chan struct{}, 1), done: make(chan struct{})}
}

func (b *Bus) Read() (can.Frame, error) {
	for len(b.queue) == 0 {
		due := b.car.start.Add(time.Duration(b.tick) * step)
		select {
		case <-b.done:
			return can.Frame{}, can.ErrClosed
		case f := <-b.replies:
			f.Time = time.Now()
			return f, nil
		case <-time.After(time.Until(due)):
		}
		b.queue = b.broadcast(due)
		b.tick++
	}
	f := b.queue[0]
	b.queue = b.queue[1:]
	return f, nil
}

func (b *Bus) Close() error {
	b.once.Do(func() { close(b.done) })
	return nil
}

func frame(id uint32, data ...byte) can.Frame {
	f := can.Frame{ID: id}
	f.Len = uint8(copy(f.Data[:], data))
	return f
}

// Send accepts single-frame requests and flow control, like a control unit.
func (b *Bus) Send(f can.Frame) error {
	if b.listenOnly {
		return can.ErrListenOnly
	}
	units := b.net.reach(f.ID)
	if f.Len > 0 && f.Data[0]>>4 == 3 {
		units = b.net.units
	}
	if len(units) == 0 || f.Extended != b.net.extended() || f.Len == 0 {
		return nil
	}
	n := int(f.Data[0])
	if n>>4 == 3 {
		select {
		case b.flow <- struct{}{}:
		default:
		}
		return nil
	}
	if n == 0 || n > 7 {
		return nil
	}
	req := append([]byte(nil), f.Data[1:1+n]...)
	if b.Requests != nil {
		b.Requests(req)
	}
	go func() {
		for _, u := range units {
			for _, m := range u.answer(req) {
				if len(units) == 1 || m[0] != 0x7F {
					b.answer(u, m)
				}
			}
		}
	}()
	return nil
}

func (b *Bus) answer(u unit, m []byte) {
	out := func(data ...byte) {
		for len(data) < 8 {
			data = append(data, 0xAA)
		}
		f := frame(u.reply, data...)
		f.Extended = b.net.extended()
		select {
		case b.replies <- f:
		case <-b.done:
		}
	}
	time.Sleep(2 * time.Millisecond)
	if len(m) <= 7 {
		out(append([]byte{byte(len(m))}, m...)...)
		return
	}
	select {
	case <-b.flow:
	default:
	}
	out(append([]byte{0x10 | byte(len(m)>>8), byte(len(m))}, m[:6]...)...)
	select {
	case <-b.flow:
	case <-b.done:
		return
	case <-time.After(time.Second):
		return
	}
	m = m[6:]
	for seq := byte(1); len(m) > 0; seq++ {
		n := min(7, len(m))
		out(append([]byte{0x20 | seq&0x0F}, m[:n]...)...)
		m = m[n:]
	}
}

func (b *Bus) broadcast(t time.Time) []can.Frame {
	var out []can.Frame
	add := func(f can.Frame) {
		f.Time = t.Add(time.Duration(len(out)) * 250 * time.Microsecond)
		out = append(out, f)
	}
	n := b.tick
	r := binary.BigEndian.AppendUint16(nil, b.car.rpm(t))
	add(frame(0x100, byte(n&0x0F), r[0], r[1], 0, 0, 0, 0, 0xFF))
	if n%2 == 0 {
		add(frame(0x1A0, byte(n/2&0x0F), b.car.speed(t), 0, 0x20))
	}
	if n%10 == 0 {
		add(frame(0x320, 0x5A, byte(80+n/6000), 0, 0, 0x01, 0, 0, 0))
	}
	if n%100 == 0 {
		f := frame(0x17330000, 0x01, byte(n/100), 0, 0, 0, 0, 0, 0)
		f.Extended = true
		add(f)
	}
	if b.listenOnly && n%50 == 5 {
		add(frame(0x7E0, 0x02, 0x01, 0x0C, 0x55, 0x55, 0x55, 0x55, 0x55))
	}
	if b.listenOnly && n%50 == 6 {
		add(frame(0x7E8, 0x04, 0x41, 0x0C, r[0], r[1], 0xAA, 0xAA, 0xAA))
	}
	return out
}

// ELM is the car behind an ELM327; it behaves like a serial port.
type ELM struct {
	net      network
	protocol byte   // chosen; 0 searches
	header   string // of requests; empty: to everyone
	headers  bool   // show them in replies
	mu       sync.Mutex
	in       string
	out      []byte
	echo     bool
	closed   bool
	raw      bool          // shows and sends CAN messages as they are
	first    []byte        // of a request in two messages
	Mute     bool          // stop answering, for tests
	Poor     bool          // a cheap copy, see poorly; for tests
	long     int           // replies, when Poor
	stuck    bool          // when Poor
	Delay    time.Duration // per question to the car
	Lines    []string      // everything received, for tests
	BreakAt  string        // the connection breaks after this line, for tests
}

// NewELM is the same Golf behind an ELM327.
func NewELM() *ELM { return &ELM{net: golf(car{time.Now()}), protocol: '0', echo: true} }

// NewCivicELM is a Honda Civic Hybrid behind an ELM327.
func NewCivicELM() *ELM { return &ELM{net: civic(car{time.Now()}), protocol: '0', echo: true} }

// NewVivaroELM is an Opel Vivaro 2023 diesel behind an ELM327.
func NewVivaroELM() *ELM { return &ELM{net: vivaro(car{time.Now()}), protocol: '0', echo: true} }

// NewParkedELM is a parked Golf with several control units, for trying a scan.
// It is the same car with the engine off and with the engine running.
func NewParkedELM(running bool) *ELM {
	return &ELM{net: parked(running)(car{time.Now()}), protocol: '0', echo: true}
}

// NewOldELM is a car from before CAN behind an ELM327.
func NewOldELM() *ELM { return &ELM{net: old(car{time.Now()}), protocol: '0', echo: true} }

func (e *ELM) Read(b []byte) (int, error) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return 0, fmt.Errorf("port closed")
	}
	n := copy(b, e.out)
	e.out = e.out[n:]
	e.mu.Unlock()
	if n == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	return n, nil
}

func (e *ELM) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	return nil
}

func (e *ELM) Write(b []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, fmt.Errorf("port closed")
	}
	e.in += string(b)
	for {
		line, rest, ok := strings.Cut(e.in, "\r")
		if !ok {
			return len(b), nil
		}
		e.in = rest
		line = strings.ToUpper(strings.ReplaceAll(line, " ", ""))
		e.Lines = append(e.Lines, line)
		if e.BreakAt != "" && line == e.BreakAt {
			e.closed = true
			return len(b), nil
		}
		if e.Mute {
			continue
		}
		if e.echo {
			e.out = append(e.out, line+"\r"...)
		}
		if !strings.HasPrefix(line, "AT") {
			time.Sleep(e.Delay)
		}
		reply := e.handle(line)
		if e.Poor {
			var ok bool
			if reply, ok = e.poorly(line, reply); !ok {
				continue
			}
		}
		e.out = append(e.out, reply+"\r\r>"...)
	}
}

// poorly does what a real old copy did, one that calls itself v1.5: it hangs on
// a request of 7 bytes, and breaks off every third long reply and all very long
// ones. After that it finds no long replies any more, and nothing of service 22,
// until it is restarted.
func (e *ELM) poorly(line, reply string) (string, bool) {
	if line == "ATZ" {
		e.stuck = false
	}
	if strings.HasPrefix(line, "AT") {
		return reply, true
	}
	if len(line) >= 14 {
		return "", false
	}
	i := strings.Index(reply, "\r1:")
	if e.stuck && (i >= 0 || strings.HasPrefix(line, "22")) {
		return "NO DATA", true
	}
	if i >= 0 {
		if e.long++; e.long%3 == 0 || strings.Contains(reply, "\r5:") {
			e.stuck = true
			return reply[:i], true
		}
	}
	return reply, true
}

func (e *ELM) handle(line string) string {
	cmd, isAT := strings.CutPrefix(line, "AT")
	switch {
	case cmd == "Z" && isAT:
		e.echo, e.headers, e.header, e.protocol = true, false, "", '0'
		return "\r\rELM327 v1.5"
	case cmd == "RV" && isAT:
		return "12.4V"
	case cmd == "DPN" && isAT:
		return "A" + string(e.net.protocol)
	case isAT:
		switch {
		case cmd == "E0":
			e.echo = false
		case cmd == "CAF0" || cmd == "CAF1":
			e.raw = cmd == "CAF0"
		case cmd == "H0" || cmd == "H1":
			e.headers = cmd == "H1"
		case strings.HasPrefix(cmd, "SP") && len(cmd) == 3:
			e.protocol = cmd[2]
		case strings.HasPrefix(cmd, "SH"):
			e.header = cmd[2:]
		}
		return "OK"
	}
	if e.raw {
		return e.frame(line)
	}
	count := 0
	if len(line)%2 == 1 { // the last digit is the number of lines to wait for
		count = int(line[len(line)-1] - '0')
		line = line[:len(line)-1]
	}
	switch e.protocol {
	case '0':
		return "SEARCHING...\r" + e.net.request(line, "", e.headers)
	case e.net.protocol:
		return firstLines(e.net.request(line, e.header, e.headers), count)
	}
	return "NO DATA"
}

// frame handles a CAN message of 8 bytes, of a request that takes two.
func (e *ELM) frame(line string) string {
	var b []byte
	if fmt.Sscanf(line, "%X", &b); len(b) != 8 {
		return "?"
	}
	switch b[0] >> 4 {
	case 1:
		e.first = append([]byte(nil), b...)
		return "300F055555555555"
	case 2:
		if e.first == nil {
			return "NO DATA"
		}
		req := append(append([]byte(nil), e.first[2:]...), b[1:]...)[:e.first[1]]
		e.first = nil
		var out []string
		for _, l := range strings.Split(e.net.request(fmt.Sprintf("%X", req), e.header, false), "\r") {
			if m := len(l) / 2; l != "NO DATA" {
				l = (fmt.Sprintf("%02X", m) + l + "55555555555555")[:16]
			}
			out = append(out, l)
		}
		return strings.Join(out, "\r")
	}
	return "NO DATA"
}

// firstLines cuts a reply off after count messages, like an ELM327 that is
// told how many to expect. The line with the length does not count.
func firstLines(reply string, count int) string {
	lines := strings.Split(reply, "\r")
	for i, l := range lines {
		if len(l) == 3 {
			continue
		}
		if count--; count == 0 {
			return strings.Join(lines[:i+1], "\r")
		}
	}
	return reply
}
