package scan

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"canmon/internal/obd"
)

// What identifies a car or a person never goes into a file. Hidden digits
// become "x", so the length and place of everything else stay the same.

// vinKept is how much of a VIN stays: make, model, year and factory. The last
// 6 characters are the number of the car.
const vinKept = 11

const (
	hideVIN      = "VIN"
	hideSerial   = "serial numbers"
	hideCode     = "injector, key and radio codes"
	hideWorkshop = "workshop and tester numbers"
)

// secret are the requests of which the whole answer is hidden. A VIN keeps its
// start.
var secret = map[string]string{
	"0902": hideVIN, "22F190": hideVIN, "1A90": hideVIN,
	"22F18C": hideSerial, "1A8C": hideSerial, "090D": hideSerial,
	"22F17C": hideSerial, // Volkswagen Group: when, where and as which number it was made
	"22F15A": hideWorkshop, "22F15B": hideWorkshop, "22F183": hideWorkshop, "22F184": hideWorkshop, "22F185": hideWorkshop,
	"22F198": hideWorkshop, "1A98": hideWorkshop,
}

// secretPSA are identifiers that only mean this in the former PSA group.
var secretPSA = map[string]string{"22D500": hideCode}

// pattern is something to look for in every reply, in hex.
type pattern struct {
	what, hex string
	anywhere  bool // also starting halfway a byte
}

type hider struct {
	secret   map[string]string
	patterns []pattern
	vins     []string
	places   map[string]int
}

// vinText is the VIN of the car, or "".
func (s *Scan) vinText() string {
	if t := strings.Trim(string(s.vin), "\x00\x55\xAA\xFF "); len(t) >= 17 {
		return t[len(t)-17:]
	}
	return ""
}

// VIN is the VIN of the scanned car, or "" while a round runs. It is only for
// recognising a saved car.
func (s *Scan) VIN() string {
	if !s.mu.TryLock() {
		return ""
	}
	defer s.mu.Unlock()
	return s.vinText()
}

// collect finds out what has to be hidden in this scan.
func (s *Scan) collect() *hider {
	h := &hider{secret: map[string]string{}, places: map[string]int{}}
	for k, v := range secret {
		h.secret[k] = v
	}
	if s.car.PSA {
		for k, v := range secretPSA {
			h.secret[k] = v
		}
	}
	h.addVIN(s.vinText())
	s.replies(func(req string, msg []byte) {
		if h.secret[req] == hideVIN {
			if t := strings.Trim(string(msg), "\x00\x55\xAA\xFF "); len(t) >= 17 {
				h.addVIN(t[len(t)-17:])
			}
		}
		// Used parts still have the VIN of another car.
		for _, vin := range vinsIn(msg) {
			h.addVIN(vin)
		}
	})
	for _, u := range s.units {
		if msg := u.identity["F18C"]; len(msg) > 3 {
			h.addSerial(msg[3:], u)
		}
	}
	s.replies(func(req string, msg []byte) {
		if req == "1A8C" && len(msg) > 2 {
			h.addSerial(msg[2:], nil)
		}
	})
	return h
}

var maybeVIN = regexp.MustCompile(`[A-HJ-NPR-Z0-9]{17,}`)

func vinsIn(msg []byte) (out []string) {
	for _, run := range maybeVIN.FindAll(msg, -1) {
		for i := 0; i+17 <= len(run); i++ {
			vin := string(run[i : i+17])
			if obd.KnownVIN(vin) || len(run) == 17 && obd.IsVIN(vin) {
				out = append(out, vin)
			}
		}
	}
	return out
}

func different(s string) int {
	seen := map[rune]bool{}
	for _, c := range s {
		seen[c] = true
	}
	return len(seen)
}

func (h *hider) add(what, hex string, anywhere bool) {
	p := pattern{what, strings.ToUpper(hex), anywhere}
	if !slices.Contains(h.patterns, p) {
		h.patterns = append(h.patterns, p)
	}
}

func (h *hider) addVIN(vin string) {
	if vin == "" || slices.Contains(h.vins, vin) {
		return
	}
	h.vins = append(h.vins, vin)
	tail := vin[vinKept:]
	for n := len(tail); n >= 4; n-- { // also when a block holds only a part of it
		for i := 0; i+n <= len(tail); i++ {
			h.add(hideVIN, fmt.Sprintf("%X", tail[i:i+n]), false)
		}
	}
	number := 0
	if _, err := fmt.Sscanf(tail, "%d", &number); err != nil || len(fmt.Sprint(number)) < 5 || different(tail) < 3 {
		return // such as 000000, which would hide all zeros
	}
	h.add(hideVIN, tail, true) // as separate digits
	h.add(hideVIN, fmt.Sprintf("%06X", number), false)
}

func (h *hider) addSerial(b []byte, u *unit) {
	b = bytes.Trim(b, "\x00\xFF\x20\x55\xAA-")
	text := fmt.Sprintf("%X", b)
	if len(b) < 4 || different(text) < 3 {
		return
	}
	if u != nil { // some give their part number here, and that is needed
		for _, id := range []string{"F187", "F191"} {
			if bytes.Contains(u.identity[id], b) {
				return
			}
		}
	}
	h.add(hideSerial, text, false)
	if digits := string(b); len(digits) >= 8 && strings.Trim(digits, "0123456789") == "" {
		h.add(hideSerial, digits[len(digits)%2:], true)
	}
}

// reply returns a reply in hex, with what must be hidden as "x".
func (h *hider) reply(request string, msg []byte) string {
	text := obd.Hex(msg)
	start := len(request) // the reply repeats the request
	what := h.secret[request]
	switch {
	case what == hideVIN:
		if i := bytes.LastIndex(msg, []byte(strings.Trim(string(msg), "\x00\x55\xAA\xFF "))); i >= 0 {
			end := i + len(strings.Trim(string(msg), "\x00\x55\xAA\xFF "))
			if from := 2 * (end - 17 + vinKept); end >= 17 && from > start {
				start = from
			}
		}
	case what == "":
		out, found := h.mask(text)
		for w := range found {
			h.places[w]++
		}
		return out
	}
	if start < len(text) {
		h.places[what]++
		text = text[:start] + strings.Repeat("x", len(text)-start)
	}
	return text
}

// mask replaces every pattern in a line of hex.
func (h *hider) mask(text string) (string, map[string]bool) {
	out := []byte(text)
	found := map[string]bool{}
	for _, p := range h.patterns {
		for from := 0; ; {
			i := strings.Index(text[from:], p.hex)
			if i < 0 {
				break
			}
			i += from
			from = i + 1
			if !p.anywhere && i%2 == 1 {
				continue
			}
			found[p.what] = true
			for k := range p.hex {
				out[i+k] = 'x'
			}
		}
	}
	return string(out), found
}

var word17 = regexp.MustCompile(`(?i)\b[A-HJ-NPR-Z0-9]{17}\b`)

// text hides a VIN in something that was typed.
func (h *hider) text(s string) string {
	was := s
	s = word17.ReplaceAllStringFunc(s, func(w string) string {
		if !obd.IsVIN(strings.ToUpper(w)) && !slices.Contains(h.vins, strings.ToUpper(w)) {
			return w
		}
		return w[:vinKept] + "xxxxxx"
	})
	for _, vin := range h.vins {
		if tail := vin[vinKept:]; different(tail) >= 3 {
			s = regexp.MustCompile("(?i)"+regexp.QuoteMeta(tail)).ReplaceAllString(s, "xxxxxx")
		}
	}
	if s != was {
		h.places[hideVIN]++
	}
	return s
}

// log hides the data of long replies and of secret questions. The shape of the
// lines stays, because that is what shows problems with an adapter.
func (h *hider) log(lines []string) []string {
	var out []string
	digits := func(s string) string {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune("0123456789ABCDEFabcdef", r) {
				return 'x'
			}
			return r
		}, s)
	}
	question, adapter := "", true
	for _, line := range lines {
		if strings.HasPrefix(line, "> ") {
			question = line[2:]
			adapter = strings.HasPrefix(question, "AT")
			out = append(out, line)
			continue
		}
		isSecret := strings.HasPrefix(question, "09")
		for req := range h.secret {
			isSecret = isSecret || strings.HasPrefix(question, req)
		}
		text := strings.TrimPrefix(line, "< ")
		head, data, long := strings.Cut(text, ":")
		switch {
		case adapter || strings.HasPrefix(text, "("):
		case long:
			line = "< " + head + ":" + digits(data)
		case isSecret && len(strings.TrimSpace(text)) > 3 && !strings.Contains(text, "NO DATA") && !strings.HasPrefix(text, "7F"):
			line = "< " + digits(text)
		default:
			if _, err := hex.DecodeString(text); err == nil {
				masked, _ := h.mask(text)
				line = "< " + masked
			}
		}
		out = append(out, line)
	}
	return out
}

func (h *hider) found() []Hidden {
	out := []Hidden{}
	for _, what := range []string{hideVIN, hideSerial, hideCode, hideWorkshop} {
		if n := h.places[what]; n > 0 {
			out = append(out, Hidden{what, n})
		}
	}
	return out
}

// check looks once more at the finished file, in another way than the rest.
func (h *hider) check(f *File) error {
	text, err := f.Text()
	if err != nil {
		return err
	}
	for _, vin := range h.vins {
		look := []string{vin, fmt.Sprintf("%X", vin)}
		if tail := vin[vinKept:]; different(tail) >= 3 { // 000000 is also in the part that stays
			look = append(look, fmt.Sprintf("%X", tail))
		}
		for _, x := range look {
			for from := 0; ; {
				i := bytes.Index(text[from:], []byte(x))
				if i < 0 {
					break
				}
				// Halfway a byte it is something else, such as a row of zeros.
				i += from
				start := bytes.LastIndexByte(text[:i], '"')
				if x == vin || (i-start-1)%2 == 0 {
					return errors.New("the VIN is still in the file, so it was not saved; please report this")
				}
				from = i + 1
			}
		}
	}
	return nil
}
