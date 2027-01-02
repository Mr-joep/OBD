package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"canmon/internal/obd"
)

// report collects the conclusions and everything that was said.
type report struct {
	head, result, talk []string
}

func (r *report) line(f string, a ...any) { r.head = append(r.head, fmt.Sprintf(f, a...)) }
func (r *report) say(f string, a ...any)  { r.result = append(r.result, fmt.Sprintf(f, a...)) }
func (r *report) part(name string)        { r.talk = append(r.talk, "", "== "+name) }
func (r *report) summary() string         { return strings.Join(r.result, "\n") + "\n" }
func (r *report) text() string {
	return strings.Join(r.head, "\n") + "\n\n" + r.summary() + "\nEverything that was said (> to the reader, < from the reader; x is hidden)\n" + strings.Join(r.talk, "\n") + "\n"
}

// wire is the port; it writes down all that passes.
type wire struct {
	io.ReadWriteCloser
	rep   *report
	cmd   string
	got   []byte
	sent  time.Time
	first time.Duration
	last  time.Duration
}

func (w *wire) Write(b []byte) (int, error) {
	w.flush()
	w.cmd, w.sent = strings.TrimRight(string(b), "\r"), time.Now()
	return w.ReadWriteCloser.Write(b)
}

func (w *wire) Read(b []byte) (int, error) {
	n, err := w.ReadWriteCloser.Read(b)
	if n > 0 {
		if w.last = time.Since(w.sent); len(w.got) == 0 {
			w.first = w.last
		}
		w.got = append(w.got, b[:n]...)
	}
	return n, err
}

// flush writes down the last question and its answer.
func (w *wire) flush() {
	if w.sent.IsZero() {
		return
	}
	answer := "(nothing)"
	if len(w.got) > 0 {
		answer = fmt.Sprintf("%s   (%d to %d ms)", visible(w.cmd, string(w.got)), w.first.Milliseconds(), w.last.Milliseconds())
	}
	w.rep.talk = append(w.rep.talk, fmt.Sprintf("> %s", visible("", w.cmd)), "< "+answer)
	w.got, w.sent = nil, time.Time{}
}

// visible shows line ends and strange characters, and hides the VIN.
func visible(cmd, s string) string {
	vin := strings.HasPrefix(strings.ReplaceAll(cmd, " ", ""), "0902")
	var b, line strings.Builder
	end := func() {
		if l := line.String(); vin {
			b.WriteString(hide(l))
		} else {
			b.WriteString(l)
		}
		line.Reset()
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\r':
			end()
			b.WriteString(" | ")
		case c == '\n':
			end()
			b.WriteString("\\n")
		case c == '>':
			end()
			b.WriteByte(c)
		case c < 32 || c > 126:
			fmt.Fprintf(&line, "\\x%02X", c)
		default:
			line.WriteByte(c)
		}
	}
	end()
	return b.String()
}

const hexDigits = "0123456789ABCDEFabcdef"

// hide replaces the VIN in one line of a reply by x. What says how the reply
// is built stays: lengths, numbers of parts, and the first three characters,
// which only tell the make.
func hide(line string) string {
	s := strings.ToUpper(strings.ReplaceAll(line, " ", ""))
	keep := 0                   // digits
	frame := func(at int) int { // a CAN message: its first digit is the kind
		switch {
		case len(s) > at && s[at] == '1':
			return at + 16
		case len(s) > at && s[at] == '2':
			return at + 2
		case len(s) > at && s[at] == '0':
			return at + 8
		}
		return at
	}
	switch {
	case len(s) <= 3 || s == "NODATA" || strings.ContainsAny(strings.ReplaceAll(s, ":", ""), "GHIJKLMNOPQRSTUVWYZ?."):
		if !strings.Contains(s, ":") { // a message of the reader
			return line
		}
	case s[1] == ':' && s[0] == '0':
		keep = 13
	case s[1] == ':':
		keep = 1
	case strings.HasPrefix(s, "0902"): // echo
		keep = 5
	case strings.HasPrefix(s, "49"):
		keep = 6
	case strings.HasPrefix(s, "18D"):
		keep = frame(8)
	case s[0] == '7' && s[1] != 'F':
		keep = frame(3)
	case strings.HasPrefix(s, "10") || s[0] == '2':
		keep = frame(0)
	}
	var b strings.Builder
	for _, c := range line {
		if strings.ContainsRune(hexDigits, c) {
			if keep--; keep < 0 {
				c = 'x'
			}
		}
		b.WriteRune(c)
	}
	return b.String()
}

var errSilent = errors.New("no answer")

// ask sends a line and returns the lines before the prompt.
func (w *wire) ask(cmd string, wait time.Duration) ([]string, error) {
	if _, err := w.Write([]byte(cmd + "\r")); err != nil {
		return nil, err
	}
	b := make([]byte, 512)
	for end := time.Now().Add(wait); time.Now().Before(end); {
		if _, err := w.Read(b); err != nil {
			return nil, err
		}
		if s, _, ok := strings.Cut(string(w.got), ">"); ok {
			s = strings.ReplaceAll(s, "\x00", "")
			lines := strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' })
			if len(lines) > 0 && strings.TrimSpace(lines[0]) == cmd { // echo
				lines = lines[1:]
			}
			return lines, nil
		}
	}
	if _, err := w.Write([]byte(" ")); err != nil { // interrupts a busy one
		return nil, err
	}
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); {
		if _, err := w.Read(b); err != nil {
			return nil, err
		}
	}
	return nil, errSilent
}

// whole tells whether a long reply is complete, in the way a reader that
// combines messages shows it ("014", "0:...", "1:...").
func whole(lines []string) string {
	want, have, next, short := 0, 0, 0, false
	for _, l := range lines {
		s := strings.ReplaceAll(strings.TrimSpace(l), " ", "")
		if n, err := strconv.ParseUint(s, 16, 16); err == nil && len(s) == 3 {
			if want != 0 {
				return "two replies through each other"
			}
			want = int(n)
			continue
		}
		if len(s) > 2 && s[1] == ':' {
			if want == 0 {
				return "the line with the length is missing"
			}
			if i, err := strconv.ParseUint(s[:1], 16, 8); err != nil || int(i) != next%16 {
				return fmt.Sprintf("part %d is missing", next)
			}
			next++
			have += (len(s) - 2) / 2
			continue
		}
		short = short || strings.HasPrefix(s, "4")
	}
	switch {
	case want == 0 && short:
		return "ok, in short lines"
	case want == 0:
		return "no long reply: " + strings.Join(lines, " / ")
	case have < want:
		return fmt.Sprintf("stops after %d of %d bytes", have, want)
	}
	return "ok"
}

// frames does the same for replies with headers, where every message is shown.
func frames(lines []string, header int) string {
	type state struct{ want, have, next int }
	units := map[string]*state{}
	short := false
	for _, l := range lines {
		s := strings.ReplaceAll(strings.TrimSpace(l), " ", "")
		if len(s) < header+4 || strings.Trim(s, hexDigits) != "" {
			continue
		}
		id, d := s[:header], s[header:]
		switch n, _ := strconv.ParseUint(d[:4], 16, 16); d[0] {
		case '1':
			units[id] = &state{int(n & 0xFFF), 6, 1}
		case '2':
			u := units[id]
			if u == nil {
				return "the first part is missing"
			}
			if int(n>>8&15) != u.next%16 {
				return fmt.Sprintf("part %d is missing", u.next)
			}
			u.next++
			u.have += 7
		default:
			short = true
		}
	}
	for _, u := range units {
		if u.have < u.want {
			return fmt.Sprintf("stops after %d of %d bytes", min(u.have, u.want), u.want)
		}
	}
	if len(units) == 0 && !short {
		return "no long reply: " + strings.Join(lines, " / ")
	}
	return "ok"
}

const (
	setting = 2 * time.Second
	reply   = 6 * time.Second
)

// test does everything and writes it in the report.
func test(rep *report, bauds []int, open func(baud int) (io.ReadWriteCloser, error), progress func(string)) {
	progress("Who is it?")
	w, baud := connect(rep, bauds, open)
	if w == nil {
		return
	}
	done := false
	defer func() {
		if !done {
			w.flush()
			w.Close()
		}
	}()

	progress("Which commands does it know?")
	rep.part("Commands")
	var unknown []string
	for _, c := range []string{"ATE0", "ATL0", "ATS0", "ATH1", "ATH0", "ATCAF1", "ATAT0", "ATAT1", "ATST64", "ATSP7", "ATCP18", "ATSHDB33F1", "ATCF18DAF100", "ATCM1FFFFF00",
		"ATSP6", "ATSH7E0", "ATCRA7E8", "ATCF7E8", "ATCM7F8", "ATFCSH7E0", "ATFCSD300000", "ATFCSM1", "ATFCSM0"} {
		r, err := w.ask(c, setting)
		if err != nil && !errors.Is(err, errSilent) {
			rep.say("Connection: lost during the test (%v)", err)
			return
		}
		if !strings.Contains(strings.Join(r, " "), "OK") {
			unknown = append(unknown, c)
		}
	}
	if len(unknown) == 0 {
		rep.say("Commands: knows all commands that the app uses")
	} else {
		rep.say("Commands: does NOT know %s", strings.Join(unknown, ", "))
	}

	progress("Looking for the car")
	header, ok := findCar(rep, w)
	if ok {
		progress("Short replies")
		shortReplies(rep, w)
		if header > 0 {
			progress("Long replies")
			longReplies(rep, w, header)
		}
		if header == 3 {
			progress("Other control units")
			otherUnits(rep, w)
			olderUnits(rep, w)
		}
	}
	w.flush()
	w.Close()
	done = true

	progress("The same as the app does")
	rep.part("The app itself")
	time.Sleep(pause) // Bluetooth needs a moment before it can be opened again
	port, err := open(baud)
	if err != nil {
		rep.say("App: cannot open the port again (%v)", err)
		return
	}
	app := &wire{ReadWriteCloser: port, rep: rep}
	asApp(rep, app)
	app.flush()
}

// pause is shorter in tests.
var pause = 2 * time.Second

// connect finds the speed at which the reader answers.
func connect(rep *report, bauds []int, open func(int) (io.ReadWriteCloser, error)) (*wire, int) {
	rep.part("Who is it")
	for _, baud := range bauds {
		port, err := open(baud)
		if err != nil {
			rep.say("Connection: cannot open the port (%v). Is it in use by another program, or is the reader off?", err)
			return nil, 0
		}
		rep.talk = append(rep.talk, fmt.Sprintf("-- speed %d", baud))
		w := &wire{ReadWriteCloser: port, rep: rep}
		r, err := w.ask("ATZ", 4*time.Second)
		if err != nil {
			r, err = w.ask("ATI", setting)
		}
		if err == nil {
			rep.say("Connection: answers at speed %d, as %q", baud, strings.TrimSpace(strings.Join(r, " ")))
			for _, x := range []struct{ cmd, name string }{{"ATI", "Version"}, {"AT@1", "Description"}, {"STI", "STN chip (better than an ELM327)"}, {"ATRV", "Battery voltage"}} {
				if r, err := w.ask(x.cmd, setting); err == nil && !strings.Contains(strings.Join(r, ""), "?") {
					rep.say("%s: %s", x.name, strings.TrimSpace(strings.Join(r, " ")))
				}
			}
			return w, baud
		}
		w.ask("V", time.Second) // a CAN adapter with slcan would tell its version
		w.flush()
		w.Close()
	}
	rep.say("Connection: the port opens, but it does not answer like an ELM327")
	return nil, 0
}

// findCar returns how long a header is, or 0 for a car from before CAN.
func findCar(rep *report, w *wire) (int, bool) {
	rep.part("Looking for the car")
	try := func(cmds ...string) bool {
		var r []string
		for i, c := range cmds {
			wait := setting
			if i == len(cmds)-1 {
				wait = 30 * time.Second
			}
			r, _ = w.ask(c, wait)
		}
		return strings.Contains(strings.ReplaceAll(strings.Join(r, " "), " ", ""), "4100")
	}
	w.ask("ATZ", 4*time.Second)
	for _, c := range []string{"ATE0", "ATL0", "ATS0", "ATH1", "ATCAF1", "ATST64"} {
		w.ask(c, setting)
	}
	if try("ATSP6", "ATSH7DF", "0100") {
		rep.say("Car: found, CAN with short addresses (11-bit, 500 kbit/s)")
		return 3, true
	}
	if try("ATSP7", "ATCP18", "ATSHDB33F1", "0100") {
		rep.say("Car: found, CAN with long addresses (29-bit, 500 kbit/s)")
		return 8, true
	}
	if try("ATSP0", "0100") {
		r, _ := w.ask("ATDPN", setting)
		n := strings.TrimPrefix(strings.TrimSpace(strings.Join(r, "")), "A")
		rep.say("Car: found, protocol %s of the ELM327", n)
		switch n {
		case "6", "8":
			return 3, true
		case "7", "9":
			return 8, true
		}
		return 0, true
	}
	rep.say("Car: does not answer. Was the ignition on?")
	return 0, false
}

func shortReplies(rep *report, w *wire) {
	rep.part("Short replies")
	w.ask("ATH0", setting)
	const times = 10
	for _, x := range []struct{ cmd, name string }{{"010C", "Short replies"}, {"010C1", "Short replies, when told to expect one line (faster)"}} {
		good, begin := 0, time.Now()
		for range times {
			r, _ := w.ask(x.cmd, reply)
			if strings.Contains(strings.ReplaceAll(strings.Join(r, " "), " ", ""), "410C") {
				good++
			}
		}
		rep.say("%s: %d of %d good, %d ms each", x.name, good, times, time.Since(begin).Milliseconds()/times)
	}
}

// longReplies asks for the VIN, which never fits in one message, in several
// ways. That shows whether another way would work better.
func longReplies(rep *report, w *wire, header int) {
	engine := []string{"ATSH7E0", "ATCRA7E8"}
	if header == 8 {
		engine = []string{"ATSHDA10F1", "ATCRA18DAF110"}
	}
	flow := []string{"ATFCSH7E0", "ATFCSD300000", "ATFCSM1"}
	slowly := []string{"ATFCSH7E0", "ATFCSD300014", "ATFCSM1"}
	if header == 8 {
		flow[0], slowly[0] = "ATFCSH18DA10F1", "ATFCSH18DA10F1"
	}
	const times = 4
	for _, x := range []struct {
		name, cmd string
		setup     []string
		headers   bool
	}{
		{"to everyone", "0902", nil, false},
		{"to the engine, as the app does", "0902", engine, false},
		{"with every message shown", "0902", []string{"ATH1"}, true},
		{"with a longer wait", "0902", []string{"ATH0", "ATAT0", "ATSTFF"}, false},
		{"with our own flow control", "0902", flow, false},
		{"with flow control that asks the car to go slower", "0902", slowly, false},
		{"several values at once", "010C0D05040B0F", []string{"ATFCSM0", "ATAT1", "ATST64"}, false},
		{"several values at once, when told how many lines to expect", "010C0D05040B0F3", nil, false},
	} {
		rep.part("Long replies, " + x.name)
		for _, c := range x.setup {
			w.ask(c, setting)
		}
		good, problems := 0, []string{}
		for range times {
			r, err := w.ask(x.cmd, reply)
			s := whole(r)
			if x.headers {
				s = frames(r, header)
			}
			if err != nil {
				s = err.Error()
			}
			if strings.HasPrefix(s, "ok") {
				good++
			} else if s = strings.ReplaceAll(s, "\x00", ""); len(problems) == 0 || problems[len(problems)-1] != s {
				problems = append(problems, s)
			}
		}
		text := ""
		if len(problems) > 0 {
			// The reply itself is in the list below, without the VIN.
			for i, p := range problems {
				if strings.HasPrefix(p, "no long reply") && strings.ContainsAny(p, "0123456789") {
					problems[i] = "another kind of reply, see below"
				}
			}
			text = " (" + strings.Join(problems, "; ") + ")"
		}
		rep.say("Long replies, %s: %d of %d good%s", x.name, good, times, text)
	}
}

// otherUnits looks for control units of the Volkswagen Group besides the
// engine, without the commands for filters and flow control that the app uses.
func otherUnits(rep *report, w *wire) {
	rep.part("Other control units, UDS")
	w.ask("ATZ", 4*time.Second)
	// Some copies only wait properly after something has answered.
	for _, c := range []string{"ATE0", "ATL0", "ATS0", "ATH1", "ATCAF1", "ATSP6", "ATST64", "ATSH7DF", "0100", "ATCF000", "ATCM000"} {
		w.ask(c, reply)
	}
	var found []string
	for _, u := range []struct{ name, request, reply string }{{"dashboard", "714", "77E"}, {"brakes", "713", "77D"}, {"airbag", "715", "77F"},
		{"steering", "712", "77C"}, {"gateway", "710", "77A"}, {"central electrics", "70E", "778"}, {"air conditioning", "746", "7B0"}} {
		w.ask("ATSH"+u.request, setting)
		r, _ := w.ask("3E00", reply)
		for _, l := range r {
			if strings.HasPrefix(strings.ReplaceAll(l, " ", ""), u.reply) {
				found = append(found, u.name)
				break
			}
		}
	}
	if len(found) == 0 {
		found = []string{"none"}
	}
	rep.say("Other control units (Volkswagen Group), UDS: %s", strings.Join(found, ", "))
}

// channel reads the reply to a question for a TP 2.0 channel, such as
// 20100D00003400701. to is where the control unit then
// listens; 0 if it is there but does not want to.
func channel(line string, unit int) (to int, ok bool) {
	s := strings.ReplaceAll(strings.TrimSpace(line), " ", "")
	if len(s) != 3+14 && len(s) != 3+16 || strings.Trim(s, hexDigits) != "" || !strings.EqualFold(s[:3], fmt.Sprintf("%03X", 0x200+unit)) {
		return 0, false
	}
	b, err := hex.DecodeString(s[3:17])
	switch {
	case err != nil || b[1] < 0xD0 || b[1] > 0xD8:
		return 0, false
	case b[1] != 0xD0:
		return 0, true
	}
	return int(b[5]&0x07)<<8 | int(b[4]), true
}

// olderUnits looks for control units that use TP 2.0, from before UDS. It only
// asks each of them to open a channel, and closes it again. Nothing is asked
// through the channel.
func olderUnits(rep *report, w *wire) {
	rep.part("Other control units, TP 2.0")
	w.ask("ATZ", 4*time.Second)
	for _, c := range []string{"ATE0", "ATL0", "ATS0", "ATH1", "ATCAF0", "ATSP6", "ATST64", "ATSH7DF"} {
		w.ask(c, setting)
	}
	r, _ := w.ask("0201000000000000", reply)
	if !strings.Contains(strings.ReplaceAll(strings.Join(r, " "), " ", ""), "4100") {
		rep.say("Other control units (Volkswagen Group), TP 2.0: not tested, the reader cannot send messages as they are")
		return
	}
	for _, c := range []string{"ATSH200", "ATCF200", "ATCM700", "ATST32"} {
		w.ask(c, setting)
	}
	// A message of 7 bytes, or of 8 for readers that hang on 7.
	fill := ""
	if _, err := w.ask("01C00010000301", reply); err != nil {
		fill = "00"
		if _, err := w.ask("01C0001000030100", reply); err != nil {
			rep.say("Other control units (Volkswagen Group), TP 2.0: not possible, the reader hangs on the question")
			return
		}
	}
	var found []string
	hangs := 0
	for unit := 1; unit <= 0x30 && hangs < 3; unit++ {
		r, err := w.ask(fmt.Sprintf("%02XC00010000301%s", unit, fill), reply)
		if err != nil {
			hangs++
			continue
		}
		for _, l := range r {
			to, ok := channel(l, unit)
			if !ok {
				continue
			}
			found = append(found, fmt.Sprintf("%02X", unit))
			if to != 0 { // hang up
				w.ask(fmt.Sprintf("ATSH%03X", to), setting)
				w.ask("A8", reply)
				w.ask("ATSH200", setting)
			}
			break
		}
	}
	if len(found) == 0 {
		found = []string{"none"}
	}
	rep.say("Other control units (Volkswagen Group), TP 2.0: %s", strings.Join(found, ", "))
	if hangs > 0 {
		rep.say("TP 2.0: the reader hung %d times", hangs)
	}
}

// asApp does what the app does when it connects, in slow mode, and then reads
// every value and the faults.
func asApp(rep *report, port io.ReadWriteCloser) {
	l, err := obd.NewELM(port)
	if err != nil {
		rep.say("App: cannot connect (%v)", err)
		return
	}
	defer l.Close()
	r := obd.NewReader(l)
	r.SetSpeed(obd.Slow)
	car, err := r.Detect()
	if err != nil {
		rep.say("App: cannot read the car (%v)", err)
		// See whether single values do work.
		for _, id := range []string{"01:0C", "01:0D", "01:05"} {
			if x, err := r.Read([]string{id}); err != nil {
				rep.say("App: value %s: %v", id, err)
			} else if x[0].Error != "" {
				rep.say("App: value %s: %s", id, x[0].Error)
			} else {
				rep.say("App: value %s: works", id)
			}
		}
		return
	}
	var ids []string
	for _, v := range car.Values {
		ids = append(ids, v.ID)
	}
	good, bad := 0, map[string]int{}
	groups := r.Groups(ids)
	for _, g := range groups {
		if _, err := r.Read(g); err != nil {
			bad[err.Error()]++
		} else {
			good++
		}
	}
	rep.say("App: reads the car (%s), %d values in %d questions", strings.TrimSpace(car.Maker+" "+car.Model), len(ids), len(groups))
	rep.say("App: %d of %d questions good", good, len(groups))
	if f, err := r.Faults(func(string) {}); err != nil {
		rep.say("App: faults: %v", err)
	} else {
		rep.say("App: control units without faults: %s; %d faults", strings.Join(f.Clean, ", "), len(f.Faults))
	}
	for e, n := range bad {
		rep.say("App: %d times: %s", n, e)
	}
}
