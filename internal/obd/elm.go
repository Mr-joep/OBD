package obd

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ELM talks to the control unit through an ELM327. The adapter handles the CAN
// protocol itself and only passes on questions and answers.
type ELM struct {
	patient bool // waits about a second, see ask
	port    io.ReadWriteCloser
	mu      sync.Mutex
	silent  int  // timeouts in a row
	stale   bool // an earlier reply may still arrive
	misses  int  // times that the number of lines did not work
	noCount bool // does not know the number of expected lines
	closed  atomic.Bool
	Version string

	units    []Unit // empty until they are found
	current  Unit   // to which the adapter now sends
	flow     uint32 // where flow control goes; 0: the ELM327 decides
	legacy   bool   // an older protocol than CAN
	searched time.Time

	protocol byte         // the number of the CAN protocol, or of an older one
	lines    int          // in the last reply
	refusal  map[Unit]int // how many lines a control unit needs to refuse
	log      []string     // the first lines with the adapter
	useless  int          // restarts in a row that did not help
	broken   bool         // a reply broke off and the adapter may be stuck: restart it first

	heard   Unit // the control unit that answered a scan last
	quiet   int  // questions in a row that it did not answer
	revived int  // restarts in a row that did not make it answer
}

// maxLog is how many lines of the talk with the adapter are kept. The search for
// control units has to fit in it.
const maxLog = 1000

func (e *ELM) note(direction, line string) {
	if len(e.log) < maxLog {
		e.log = append(e.log, direction+" "+line)
	}
}

// maxSilent is after how many timeouts in a row the adapter counts as gone.
const maxSilent = 3

var (
	errTimeout = errors.New("the ELM327 does not react")
	errMissing = errors.New("part of the reply is missing")
)

// NewELM sets up an ELM327. Which protocol the car uses is found out at the
// first request. The port must return from Read regularly, with no data if there
// is none. The port is closed on failure.
func NewELM(port io.ReadWriteCloser) (*ELM, error) {
	e := &ELM{port: port}
	if err := e.setup(); err != nil {
		e.Close()
		return nil, err
	}
	return e, nil
}

func (e *ELM) setup() error {
	v, err := e.command("ATZ", 3*time.Second)
	if err != nil {
		return err
	}
	for _, line := range v {
		if strings.Contains(strings.ToUpper(line), "ELM") {
			e.Version = line
		}
	}
	for _, c := range []struct {
		cmd      string
		required bool
	}{
		{"ATE0", true},      // no echo
		{"ATL0", false},     // no line feeds
		{"ATS0", false},     // no spaces
		{"ATH0", true},      // no headers
		{"ATCAF1", false},   // let the adapter combine long replies
		{"ATSP6", true},     // CAN, 11-bit IDs, 500 kbit/s; see find
		{"ATSH7E0", true},   // ask the engine control unit
		{"ATCRA7E8", false}, // hear only its replies
		{"ATST64", false},   // wait up to 400 ms
	} {
		r, err := e.command(c.cmd, 2*time.Second)
		if err != nil {
			return err
		}
		if c.required && !strings.Contains(strings.Join(r, " "), "OK") {
			return fmt.Errorf("this device does not behave like an ELM327 (%s gave %q)", c.cmd, r)
		}
	}
	return nil
}

// command sends one line and returns the lines before the prompt.
func (e *ELM) command(cmd string, timeout time.Duration) ([]string, error) {
	if e.stale {
		// Any character interrupts a busy ELM327; then wait until it is quiet.
		if _, err := e.port.Write([]byte(" ")); err != nil {
			return nil, e.lost(err)
		}
		for quiet := time.Now(); time.Since(quiet) < waits.Quiet; {
			b, err := e.read()
			if err != nil {
				return nil, err
			}
			if len(b) > 0 {
				quiet = time.Now()
			}
		}
		e.stale = false
	}
	e.note(">", cmd)
	if _, err := e.port.Write([]byte(cmd + "\r")); err != nil {
		return nil, e.lost(err)
	}
	var text []byte
	for end := time.Now().Add(timeout); ; {
		b, err := e.read()
		if err != nil {
			return nil, err
		}
		text = append(text, b...)
		if i := strings.IndexByte(string(text), '>'); i >= 0 {
			// Some copies send stray zero bytes.
			e.silent = 0
			s := strings.ReplaceAll(string(text[:i]), "\x00", "")
			lines := strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' })
			for _, l := range lines {
				e.note("<", l)
			}
			return lines, nil
		}
		if time.Now().After(end) || len(text) > 64<<10 {
			e.stale = true
			e.note("<", fmt.Sprintf("(no prompt after %v, %d characters)", timeout, len(text)))
			if e.silent++; e.silent >= maxSilent {
				return nil, fmt.Errorf("%w: %v", ErrLost, errTimeout)
			}
			return nil, errTimeout
		}
	}
}

func (e *ELM) read() ([]byte, error) {
	b := make([]byte, 512)
	n, err := e.port.Read(b)
	if err != nil || e.closed.Load() {
		return nil, e.lost(err)
	}
	return b[:n], nil
}

func (e *ELM) lost(err error) error {
	if e.closed.Load() {
		return fmt.Errorf("%w: closed", ErrLost)
	}
	return fmt.Errorf("%w: %v", ErrLost, err)
}

func (e *ELM) Request(req []byte) ([]byte, error) { return e.RequestTo(Unit{}, req, 0) }

func (e *ELM) Units() ([]Unit, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.find(); err != nil {
		return nil, err
	}
	return e.units, nil
}

func (e *ELM) RequestTo(u Unit, req []byte, size int) ([]byte, error) {
	if !Allowed(req) {
		return nil, ErrNotAllowed
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.reach(u); err != nil {
		return nil, err
	}
	// When the length of the reply is known, the ELM327 can stop waiting as
	// soon as it has everything. That is about twice as fast.
	frames := 1
	if size > 7 {
		frames += size / 7
	}
	if size > 0 && !e.noCount && !e.legacy && frames <= 9 {
		m, err := e.ask(req, fmt.Sprint(frames))
		var refused Refused
		if err == nil || errors.As(err, &refused) || errors.Is(err, ErrLost) || errors.Is(err, errTimeout) {
			return m, err
		}
		// "Please wait" also counts as a line, and some copies do not know
		// the number at all. Then ask the slow way.
		if m, err = e.askWhole(req, err); err == nil {
			if e.misses++; e.misses >= 5 {
				e.noCount = true
			}
		}
		return m, err
	}
	return e.ask(req, "")
}

// reach finds the car if needed and makes the adapter talk to u.
func (e *ELM) reach(u Unit) error {
	if err := e.find(); err != nil {
		return err
	}
	if e.broken {
		e.broken = false
		if err := e.restart(); err != nil {
			return err
		}
	}
	if u == (Unit{}) {
		u = e.units[0]
	}
	return e.use(u)
}

// ScanTo is RequestTo with the longer list of the scan. Most questions of a
// scan are refused, so it learns how many lines a refusal takes: the ELM327
// then does not have to wait for more.
func (e *ELM) ScanTo(u Unit, req []byte) ([]byte, error) {
	if !AllowedInScan(req) {
		return nil, ErrNotAllowed
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	m, err := e.scanOnce(u, req)
	var refused Refused
	switch {
	case err == nil || errors.As(err, &refused):
		e.heard, e.quiet = u, 0
	case errors.Is(err, ErrNoAnswer) && u == e.heard:
		// Did the control unit stop, or did the adapter get stuck?
		if e.quiet++; e.quiet != tooQuiet || e.revived >= maxUseless {
			break
		}
		e.broken = true
		if m, err = e.scanOnce(u, req); err == nil || errors.As(err, &refused) {
			e.quiet, e.revived = 0, 0
		} else {
			e.revived++
		}
	}
	return m, err
}

// tooQuiet is after how many unanswered questions a scan restarts the adapter.
const tooQuiet = 3

func (e *ELM) scanOnce(u Unit, req []byte) ([]byte, error) {
	var before error
	if err := e.reach(u); err != nil {
		return nil, err
	}
	var refused Refused
	if n := e.refusal[u]; n > 0 && !e.noCount && !e.legacy {
		m, err := e.ask(req, fmt.Sprint(n))
		if err == nil || errors.As(err, &refused) || errors.Is(err, ErrLost) || errors.Is(err, errTimeout) {
			return m, err
		}
		// A longer reply was cut off; ask again and wait for all of it.
		before = err
	}
	m, err := e.askWhole(req, before)
	if errors.Is(err, errMissing) { // the rest of a reply that was cut off
		m, err = e.ask(req, "")
	}
	if errors.As(err, &refused) && e.lines <= 9 {
		if e.refusal == nil {
			e.refusal = map[Unit]int{}
		}
		e.refusal[u] = e.lines
	}
	return m, err
}

// Log returns the first lines of the talk with the adapter.
func (e *ELM) Log() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.log...)
}

// CountsLines tells whether the adapter knows the number of expected lines.
func (e *ELM) CountsLines() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.noCount && !e.legacy
}

// Voltage is the battery voltage that the adapter measures itself.
func (e *ELM) Voltage() (float64, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.command("ATRV", 2*time.Second)
	if err != nil || len(r) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimRight(strings.TrimSpace(r[0]), "Vv"), 64)
	return v, err == nil && v > 5
}

func (e *ELM) Network() Network {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := Network{Older: e.legacy}
	if p, err := strconv.ParseUint(string(e.protocol), 16, 8); err == nil {
		n.Protocol = int(p)
	}
	if len(e.units) > 0 {
		n.Extended = e.units[0].Extended
		n.BroadcastOnly = !e.legacy && e.units[0].isBroadcast()
	}
	return n
}

// use makes the adapter talk to one control unit.
func (e *ELM) use(u Unit) error {
	if e.legacy || u == e.current {
		return nil
	}
	e.current = Unit{}
	header, filter := fmt.Sprintf("ATSH%03X", u.Request), fmt.Sprintf("ATCRA%03X", u.Reply)
	if u.Extended {
		header, filter = fmt.Sprintf("ATSH%06X", u.Request&0xFFFFFF), fmt.Sprintf("ATCRA%08X", u.Reply)
	}
	// The ELM327 only knows by itself where flow control goes if the reply
	// comes 8 higher than the request.
	flow := uint32(0) // by itself
	if !u.Extended && u.Reply != u.flow()+8 {
		flow = u.flow()
	}
	if flow != e.flow {
		cmds := []string{"ATFCSM0"}
		if flow != 0 {
			cmds = []string{fmt.Sprintf("ATFCSH%03X", flow)}
			if e.flow == 0 {
				cmds = append(cmds, "ATFCSD300000", "ATFCSM1")
			}
		}
		for _, c := range cmds {
			if err := e.must(c); err != nil {
				return err
			}
		}
		e.flow = flow
	}
	if err := e.must(header); err != nil {
		return err
	}
	if _, err := e.command(filter, 2*time.Second); err != nil {
		return err
	}
	e.current = u
	return nil
}

// Present returns the control units that react to "is anyone there?".
func (e *ELM) Present(units []Unit) ([]Unit, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.find(); err != nil {
		return nil, err
	}
	if e.legacy {
		return nil, nil
	}
	if err := e.setPatient(false); err != nil {
		return nil, err
	}
	// Whoever is there answers within 50 ms, so do not wait long.
	if _, err := e.command("ATST20", 2*time.Second); err != nil {
		return nil, err
	}
	var out []Unit
	for _, u := range units {
		if err := e.use(u); err != nil {
			return nil, err
		}
		lines, err := e.command("3E00", 2*time.Second)
		if err != nil {
			return nil, err
		}
		if msgs, _ := parseELM(lines); len(msgs) > 0 && len(msgs[0]) > 1 && (msgs[0][0] == 0x7E || msgs[0][0] == 0x7F) {
			out = append(out, u)
		}
	}
	_, err := e.command("ATST64", 2*time.Second)
	return out, err
}

func (e *ELM) must(cmd string) error {
	r, err := e.command(cmd, 2*time.Second)
	if err == nil && !strings.Contains(strings.Join(r, " "), "OK") {
		err = fmt.Errorf("the ELM327 does not accept %s (%q)", cmd, r)
	}
	return err
}

// searchAgain limits how often the slow search over all protocols is done.
const searchAgain = 30 * time.Second

// find finds the protocol and the control units, if that is still needed. It
// tries the usual ones first and then leaves the search to the ELM327.
func (e *ELM) find() error {
	if len(e.units) > 0 {
		return nil
	}
	for _, protocol := range []byte{'6', '7'} {
		if ok, err := e.hello(protocol); ok || err != nil {
			return err
		}
	}
	defer func() { e.current = Unit{} }()
	if time.Since(e.searched) < searchAgain {
		return ErrNoAnswer
	}
	defer func() { e.searched = time.Now() }()
	if err := e.must("ATSP0"); err != nil {
		return err
	}
	e.current = Unit{}
	lines, err := e.command("0100", 30*time.Second)
	if err != nil {
		return err
	}
	msgs, _ := parseELM(lines)
	if len(msgs) == 0 {
		return ErrNoAnswer
	}
	r, err := e.command("ATDPN", 2*time.Second)
	if err != nil {
		return err
	}
	n := strings.TrimPrefix(strings.TrimSpace(strings.Join(r, "")), "A")
	if len(n) != 1 {
		return fmt.Errorf("the ELM327 reports an unknown protocol %q", n)
	}
	if n[0] >= '6' && n[0] <= '9' {
		if ok, err := e.hello(n[0]); ok || err != nil {
			return err
		}
		return ErrNoAnswer
	}
	// Older than CAN: the ELM327 knows the addresses, all units answer at once.
	if err := e.must("ATSP" + n); err != nil {
		return err
	}
	e.legacy, e.units, e.protocol = true, []Unit{{}}, n[0]
	return nil
}

// hello asks everyone on a CAN protocol of the ELM327 which values they have.
func (e *ELM) hello(protocol byte) (bool, error) {
	extended := protocol == '7' || protocol == '9'
	e.current = Unit{}
	setup := []string{"ATSP" + string(protocol)}
	if extended {
		setup = append(setup, "ATCP18", "ATSHDB33F1", "ATCF18DAF100", "ATCM1FFFFF00")
	} else {
		setup = append(setup, "ATSH7DF", "ATCF7E8", "ATCM7F8")
	}
	for i, c := range append(setup, "ATH1") {
		r, err := e.command(c, 2*time.Second)
		if err != nil {
			return false, err
		}
		if i == 0 && !strings.Contains(strings.Join(r, " "), "OK") {
			return false, nil // an adapter without this protocol
		}
	}
	lines, err := e.command("0100", 3*time.Second)
	if err != nil {
		return false, err
	}
	if err := e.must("ATH0"); err != nil {
		return false, err
	}
	var fs []found
	for _, line := range lines {
		if f, ok := parseHello(line, extended); ok {
			fs = append(fs, f)
		}
	}
	if len(fs) == 0 && !extended {
		// Some engines only listen to their own address.
		if err := e.use(defaultEngine); err != nil {
			return false, err
		}
		lines, err := e.command("0100", 3*time.Second)
		if err != nil {
			return false, err
		}
		msgs, _ := parseELM(lines)
		for _, m := range msgs {
			if f, ok := newFound(defaultEngine, m); ok {
				fs = append(fs, f)
			}
		}
	}
	units := engineFirst(fs)
	if len(units) == 0 {
		return false, nil
	}
	// Some cars only react to questions for everyone.
	if err := e.use(units[0]); err != nil {
		return false, err
	}
	if lines, err = e.command("0100", 3*time.Second); err != nil {
		return false, err
	}
	if msgs, _ := parseELM(lines); len(msgs) == 0 {
		for i := range units {
			units[i] = units[i].broadcast()
		}
	}
	e.units, e.protocol = units, protocol
	return true, nil
}

// parseHello reads a line with header, such as 7E8064100BE3FA813.
func parseHello(line string, extended bool) (found, bool) {
	s := strings.ReplaceAll(line, " ", "")
	n := 3
	if extended {
		n = 8
	}
	if len(s) < n+2 {
		return found{}, false
	}
	id, err1 := strconv.ParseUint(s[:n], 16, 32)
	b, err2 := hex.DecodeString(s[n:])
	u, ok := unitOf(uint32(id), extended)
	if err1 != nil || err2 != nil || !ok {
		return found{}, false
	}
	return newFound(u, b[1:])
}

func (e *ELM) ask(req []byte, count string) ([]byte, error) {
	// Faults take long: first "please wait", and the answer up to a second
	// later. The ELM327 shortens its wait after quick answers and would hang up
	// in between. Asking again while the control unit still works on it is worse:
	// the brakes of a Caddy then stay silent until the ignition is switched off.
	// So be patient from the first time.
	changes := req[0] == 0x04 || req[0] == 0x14 || req[0] == 0x10 || req[0] == 0x2E
	faults := (req[0] == 0x19 || changes && req[0] != 0x04) && !e.legacy
	if faults {
		count = ""
	}
	if err := e.setPatient(faults); err != nil {
		return nil, err
	}
	m, err := e.askOnce(req, count)
	if errors.Is(err, errMissing) && count == "" && !changes {
		m, err = e.askAgain(req)
	}
	if err != errPleaseWait {
		return m, err
	}
	if changes {
		return nil, ErrNoAnswer // what changes something is never sent twice
	}
	time.Sleep(8 * waits.Present) // let it finish
	if err := e.setPatient(true); err != nil {
		return nil, err
	}
	if m, err = e.askOnce(req, ""); err == errPleaseWait {
		err = ErrNoAnswer
	}
	return m, err
}

// askWhole asks without a number of lines, after that gave the error before. If
// there was a reply then and now there is none, the adapter is stuck.
func (e *ELM) askWhole(req []byte, before error) ([]byte, error) {
	m, err := e.ask(req, "")
	if errors.Is(before, errMissing) && errors.Is(err, ErrNoAnswer) {
		if m, err = e.askAgain(req); err == errPleaseWait {
			err = ErrNoAnswer
		}
	}
	return m, err
}

// maxUseless is after how many restarts that did not help we stop trying.
const maxUseless = 2

// askAgain repeats a question of which the reply broke off. Some copies of the
// ELM327 then find nothing any more until they are restarted.
func (e *ELM) askAgain(req []byte) ([]byte, error) {
	m, err := e.askOnce(req, "")
	if !errors.Is(err, errMissing) && !errors.Is(err, ErrNoAnswer) {
		return m, err
	}
	if e.useless >= maxUseless {
		e.broken = true
		return nil, errMissing
	}
	if err := e.restart(); err != nil {
		return nil, err
	}
	m, err = e.askOnce(req, "")
	if errors.Is(err, errMissing) || errors.Is(err, ErrNoAnswer) {
		e.useless++
		e.broken = true
		return nil, errMissing
	}
	e.useless = 0
	return m, err
}

// restart sets up the adapter again, for the same car and control unit.
func (e *ELM) restart() error {
	u, patient := e.current, e.patient
	e.current, e.flow, e.patient = Unit{}, 0, false
	if err := e.setup(); err != nil {
		return err
	}
	if e.protocol != 0 && e.protocol != '6' {
		if err := e.must("ATSP" + string(e.protocol)); err != nil {
			return err
		}
	}
	if u.Extended {
		if _, err := e.command("ATCP18", 2*time.Second); err != nil {
			return err
		}
	}
	if u != (Unit{}) {
		if err := e.use(u); err != nil {
			return err
		}
	}
	return e.setPatient(patient)
}

// setPatient chooses between about a second, and the normal wait.
func (e *ELM) setPatient(on bool) error {
	if on == e.patient {
		return nil
	}
	cmds := []string{"ATAT1", "ATST64"}
	if on {
		cmds = []string{"ATAT0", "ATSTFF"}
	}
	for _, c := range cmds {
		if _, err := e.command(c, 2*time.Second); err != nil {
			return err
		}
	}
	e.patient = on
	return nil
}

// errPleaseWait means that only "please wait" came.
var errPleaseWait = errors.New("the control unit asked to wait, and then said nothing")

func (e *ELM) askOnce(req []byte, count string) ([]byte, error) {
	lines, err := e.command(fmt.Sprintf("%X", req)+count, waits.Longest)
	if err != nil {
		return nil, err
	}
	e.lines = len(lines)
	msgs, err := parseELM(lines)
	if e.legacy {
		msgs = likeCAN(req, msgs)
	}
	for _, m := range msgs {
		if final, err := match(req, m); final {
			return m, err
		}
	}
	if err != nil {
		return nil, err
	}
	if n := len(msgs); n > 0 && count == "" && len(msgs[n-1]) > 2 && msgs[n-1][0] == 0x7F && msgs[n-1][1] == req[0] && msgs[n-1][2] == 0x78 {
		return nil, errPleaseWait
	}
	return nil, ErrNoAnswer
}

// likeCAN rewrites replies of older protocols. Those split long replies in
// numbered messages, and do not say how many fault codes there are.
func likeCAN(req []byte, msgs [][]byte) [][]byte {
	switch req[0] {
	case 0x03, 0x07, 0x0A:
		out, any := []byte{req[0] + 0x40, 0}, false
		for _, m := range msgs {
			if m[0] != req[0]+0x40 {
				continue
			}
			any = true
			for i := 1; i+1 < len(m); i += 2 {
				if m[i] != 0 || m[i+1] != 0 { // zeros fill up the message
					out = append(out, m[i], m[i+1])
					out[1]++
				}
			}
		}
		if any {
			return [][]byte{out}
		}
	case 0x09:
		out := []byte{0x49, req[1], 1}
		for _, m := range msgs {
			if len(m) > 3 && m[0] == 0x49 && m[1] == req[1] {
				out = append(out, m[3:]...)
			}
		}
		if len(out) > 3 {
			return [][]byte{out}
		}
	}
	return msgs
}

func (e *ELM) Close() error {
	if e.closed.Swap(true) {
		return nil
	}
	return e.port.Close()
}

// parseELM turns reply lines into messages. Long replies look like
// "014", "0:490201575657", "1:5A5A5A...".
func parseELM(lines []string) (msgs [][]byte, err error) {
	var long []byte
	want, next := 0, 0
	for _, line := range lines {
		s := strings.ReplaceAll(strings.TrimSpace(line), " ", "")
		switch {
		case s == "" || strings.HasPrefix(s, "SEARCHING"):
			continue
		case s == "NODATA":
			err = ErrNoAnswer
			continue
		case strings.Contains(s, "UNABLETOCONNECT") || strings.Contains(s, "ERROR") || strings.HasPrefix(s, "BUS"):
			err = fmt.Errorf("the ELM327 reports %q; check the plug and switch on the ignition", strings.TrimSpace(line))
			continue
		case s == "?" || s == "STOPPED" || strings.Contains(s, "BUFFERFULL"):
			err = fmt.Errorf("the ELM327 reports %q", strings.TrimSpace(line))
			continue
		}
		if len(s) == 3 {
			if n, e := strconv.ParseUint(s, 16, 16); e == nil {
				want, next, long = int(n), 0, nil
				continue
			}
		}
		if len(s) > 2 && s[1] == ':' {
			i, e1 := strconv.ParseUint(s[:1], 16, 8)
			b, e2 := hex.DecodeString(s[2:])
			if e1 != nil || e2 != nil || want == 0 || int(i) != next%16 {
				return msgs, errMissing
			}
			next++
			long = append(long, b...)
			if len(long) >= want {
				msgs = append(msgs, long[:want])
				want = 0
			}
			continue
		}
		b, e := hex.DecodeString(s)
		if e != nil {
			err = fmt.Errorf("unexpected reply %q", line)
			continue
		}
		msgs = append(msgs, b)
	}
	if want != 0 {
		return msgs, errMissing
	}
	return msgs, err
}
