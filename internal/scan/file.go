package scan

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"canmon/internal/obd"
)

// Format is the version of the file format. Raise it when the format changes.
const Format = 1

// Ending is the end of the name of a scan file.
const Ending = ".obdscan"

// maxFile limits what Read unpacks.
const maxFile = 200 << 20

type File struct {
	Format    int         `json:"format"`
	App       string      `json:"app"`
	Made      time.Time   `json:"made"`
	Level     string      `json:"level"`
	Adapter   Adapter     `json:"adapter"`
	Car       Car         `json:"car"`
	Network   obd.Network `json:"network"`
	Units     []FileUnit  `json:"units"`
	Rounds    []FileRound `json:"rounds"`
	Dashboard Dashboard   `json:"dashboard"`
	Notes     string      `json:"notes"`
	Hidden    []Hidden    `json:"hidden"`
	Log       []string    `json:"log,omitempty"`
}

type Adapter struct {
	Kind        string  `json:"kind"`
	Version     string  `json:"version,omitempty"`
	CountsLines bool    `json:"counts_lines"`
	Bitrate     int     `json:"bitrate,omitempty"` // CAN adapters only
	Battery     float64 `json:"battery,omitempty"` // V, last seen with the engine off
}

type Car struct {
	VINStart string `json:"vin_start"` // the first 11 characters
	Make     string `json:"make"`
	Model    string `json:"model"`
	Year     int    `json:"year"`
	Engine   string `json:"engine"`
	Fuel     string `json:"fuel"`
	Gearbox  string `json:"gearbox"`
}

type FileUnit struct {
	Request  string            `json:"request"`
	Reply    string            `json:"reply"`
	Name     string            `json:"name"`
	Standard bool              `json:"standard"`
	Identity map[string]string `json:"identity"`
	Faults   map[string]string `json:"faults"`
	Groups   int               `json:"groups"` // identifiers per request
	Unknown  string            `json:"unknown_in_group,omitempty"`
	Notes    []string          `json:"notes,omitempty"`
}

// FileRound holds the answers of one control unit in one round.
type FileRound struct {
	State    string              `json:"state"`
	Unit     string              `json:"unit"`
	Started  time.Time           `json:"started"`
	Complete bool                `json:"complete"`
	Answers  map[string][]string `json:"answers"`
	// Speed has the reply about the engine speed right before each answer.
	Speed   map[string][]string `json:"engine_speed,omitempty"`
	Refused [][3]string         `json:"refused"` // from, to, code
	Other   map[string]string   `json:"refused_other,omitempty"`
	MS      int                 `json:"ms"` // per request
}

// Dashboard is what the driver read. Nil means not filled in.
type Dashboard struct {
	Odometer *float64 `json:"odometer_km,omitempty"`
	Coolant  *float64 `json:"coolant_c,omitempty"`
	Fuel     *float64 `json:"fuel_percent,omitempty"`
	Outside  *float64 `json:"outside_c,omitempty"`
	Lights   string   `json:"warning_lights,omitempty"`
	State    string   `json:"state,omitempty"` // the round it belongs to
}

type Hidden struct {
	What   string `json:"what"`
	Places int    `json:"places"`
}

// Details are what the user filled in and what the program knows itself.
type Details struct {
	Car       Car       `json:"car"`
	Dashboard Dashboard `json:"dashboard"`
	Notes     string    `json:"notes"`
	App       string    `json:"-"`
	Kind      string    `json:"-"`
	Bitrate   int       `json:"-"`
}

// Build makes the file, without what identifies the car or its parts.
func (s *Scan) Build(d Details) (*File, error) {
	if !s.mu.TryLock() {
		return nil, errBusy
	}
	defer s.mu.Unlock()
	if len(s.rounds) == 0 {
		return nil, errors.New("nothing has been scanned yet")
	}
	h := s.collect()
	f := &File{Format: Format, App: d.App, Made: time.Now().UTC().Truncate(time.Second), Level: s.level, Adapter: s.adapter, Car: d.Car, Network: s.network, Dashboard: d.Dashboard, Notes: h.text(d.Notes)}
	f.Adapter.Kind, f.Adapter.Bitrate, f.Adapter.Battery = d.Kind, d.Bitrate, s.battery
	if d.Bitrate == 250000 {
		f.Network.Protocol += 2 // the same with half the bit rate
	}
	if s.vinText() != "" {
		f.Car.VINStart = s.vinText()[:vinKept]
	}
	for _, t := range []*string{&f.Car.Make, &f.Car.Model, &f.Car.Engine, &f.Car.Fuel, &f.Car.Gearbox, &f.Dashboard.Lights} {
		*t = h.text(strings.TrimSpace(*t))
	}
	for i, u := range s.units {
		request, reply := u.Address()
		x := FileUnit{Request: request, Reply: reply, Name: h.text(u.Name), Standard: u.Standard, Identity: map[string]string{}, Faults: map[string]string{}, Groups: max(1, u.group), Unknown: u.unknown, Notes: u.notes}
		for id, msg := range u.identity {
			x.Identity[id] = h.reply("22"+id, msg)
		}
		for req, msg := range u.faults {
			x.Faults[req] = h.reply(req, msg)
		}
		f.Units = append(f.Units, x)
		for _, r := range s.rounds {
			a := r.data[i]
			if a.n == 0 {
				continue
			}
			y := FileRound{State: r.state, Unit: request, Started: r.started.UTC().Truncate(time.Second), Complete: r.complete, Answers: map[string][]string{}, Speed: a.rpm, Refused: [][3]string{}, Other: map[string]string{}, MS: int(a.took.Milliseconds()) / a.n}
			for req, msgs := range a.raw {
				for _, m := range msgs {
					y.Answers[req] = append(y.Answers[req], h.reply(req, m))
				}
			}
			for _, x := range merged(a.refused) {
				y.Refused = append(y.Refused, [3]string{fmt.Sprintf("%04X", x.from), fmt.Sprintf("%04X", x.to), fmt.Sprintf("%02X", x.code)})
			}
			for req, code := range a.other {
				y.Other[req] = fmt.Sprintf("%02X", code)
			}
			f.Rounds = append(f.Rounds, y)
		}
	}
	f.Log = h.log(s.log)
	f.Hidden = h.found()
	return f, h.check(f)
}

// merged sorts refusals and joins neighbours.
func merged(in []span) []span {
	in = slices.Clone(in)
	slices.SortFunc(in, func(a, b span) int { return cmp.Compare(a.from, b.from) })
	var out []span
	for _, x := range in {
		if n := len(out); n > 0 && out[n-1].code == x.code && int(out[n-1].to)+1 >= int(x.from) {
			out[n-1].to = max(out[n-1].to, x.to)
			continue
		}
		out = append(out, x)
	}
	return out
}

// Name is the file name without its ending.
func (f *File) Name() string {
	var parts []string
	year := ""
	if f.Car.Year > 0 {
		year = fmt.Sprint(f.Car.Year)
	}
	for _, p := range []string{f.Car.Make, f.Car.Model, year, f.Made.Local().Format("2006-01-02")} {
		p = strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
				return r
			case r == ' ' || r == '/' || r == '_' || r == '.':
				return '-'
			case r == 'ë' || r == 'é':
				return 'e'
			}
			return -1
		}, strings.ToLower(p))
		if p = strings.Trim(p, "-"); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 1 {
		parts = append([]string{"unknown-car"}, parts...)
	}
	name := strings.Join(parts, "-")
	for strings.Contains(name, "--") {
		name = strings.ReplaceAll(name, "--", "-")
	}
	return name
}

// Text is the readable form of the file.
func (f *File) Text() ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	err := e.Encode(f)
	return b.Bytes(), err
}

func (f *File) Write(w io.Writer) error {
	text, err := f.Text()
	if err != nil {
		return err
	}
	z := gzip.NewWriter(w)
	if _, err := z.Write(text); err != nil {
		return err
	}
	return z.Close()
}

// Read reads a scan file.
func Read(r io.Reader) (*File, error) {
	z, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("this is not a scan file: %w", err)
	}
	defer z.Close()
	text, err := io.ReadAll(io.LimitReader(z, maxFile+1))
	if err != nil {
		return nil, fmt.Errorf("the scan file is damaged: %w", err)
	}
	if len(text) > maxFile {
		return nil, errors.New("the scan file is too large")
	}
	f := &File{}
	if err := json.Unmarshal(text, f); err != nil {
		return nil, fmt.Errorf("the scan file is damaged: %w", err)
	}
	if f.Format < 1 || f.Format > Format {
		return nil, fmt.Errorf("this scan has format %d; this version of the app knows up to %d", f.Format, Format)
	}
	return f, nil
}

// replies calls do for every raw reply.
func (s *Scan) replies(do func(request string, msg []byte)) {
	if s.vin != nil {
		do("0902", s.vin)
	}
	for i, u := range s.units {
		for _, id := range slices.Sorted(maps.Keys(u.identity)) {
			do("22"+id, u.identity[id])
		}
		for req, msg := range u.faults {
			do(req, msg)
		}
		for _, r := range s.rounds {
			for req, msgs := range r.data[i].raw {
				for _, m := range msgs {
					do(req, m)
				}
			}
		}
	}
}
