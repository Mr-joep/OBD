package account

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"canmon/internal/obd"
)

// item is what everything that is synchronised has.
type item struct {
	ID       string    `json:"id"`
	Updated  time.Time `json:"updated_at"`
	Deleted  bool      `json:"deleted"`
	Revision int64     `json:"revision,omitempty"`
}

type car struct {
	item
	Name    string  `json:"name"`
	Make    string  `json:"make"`
	Model   string  `json:"model"`
	Year    int     `json:"year"`
	Engine  string  `json:"engine"`
	Fuel    string  `json:"fuel"`
	VIN     *string `json:"vin"`
	Mileage *int    `json:"mileage"`
}

type event struct {
	item
	Car      string      `json:"car"`
	Happened time.Time   `json:"happened_at"`
	Mileage  *int        `json:"mileage"`
	Faults   []obd.Fault `json:"faults"`
	Units    []string    `json:"units"`
	Note     string      `json:"note"`
}

type settings struct {
	item
	Data json.RawMessage `json:"data"`
}

type items struct {
	Cars     []car      `json:"cars"`
	Events   []event    `json:"events"`
	Settings []settings `json:"settings"`
}

func (i items) count() int { return len(i.Cars) + len(i.Events) + len(i.Settings) }

// state is what is kept on this PC, encrypted.
type state struct {
	Email    string               `json:"email"`
	Token    string               `json:"token"`
	Revision int64                `json:"revision"`
	Cars     map[string]car       `json:"cars"`
	Settings map[string]settings  `json:"settings"`
	Events   map[string]event     `json:"events"` // the history of the cars
	Whole    bool                 `json:"whole"`  // Events has what was on the website before
	Last     map[string]string    `json:"last"` // per car: the faults that were saved last
	LastAt   map[string]time.Time `json:"last_at"`
	Waiting  items                `json:"waiting"` // not on the website yet
	Synced   time.Time            `json:"synced"`
}

func (s *state) fill() {
	if s.Cars == nil {
		s.Cars = map[string]car{}
	}
	if s.Settings == nil {
		s.Settings = map[string]settings{}
	}
	if s.Events == nil {
		s.Events = map[string]event{}
	}
	if s.Last == nil {
		s.Last = map[string]string{}
	}
	if s.LastAt == nil {
		s.LastAt = map[string]time.Time{}
	}
}

// Account is the account on this PC.
type Account struct {
	path string
	api  *client

	syncing sync.Mutex // one conversation with the website at a time
	mu      sync.Mutex // guards what follows; never held while waiting
	s       state
	stop    context.CancelFunc // of a login that waits
}

// Open reads what is kept. A file that cannot be read, such as one of another
// user, counts as not logged in.
func Open(path, server string) *Account {
	a := &Account{path: path, api: newClient(server)}
	if b, err := os.ReadFile(path); err == nil {
		if b, err = unprotect(b); err == nil {
			if json.Unmarshal(b, &a.s) != nil {
				a.s = state{}
			}
		}
	}
	a.s.fill()
	return a
}

// save is called with mu held.
func (a *Account) save() error {
	b, err := json.Marshal(a.s)
	if err == nil {
		b, err = protect(b)
	}
	if err == nil {
		err = write(a.path, b)
	}
	if err != nil {
		return fmt.Errorf("the account could not be saved on this PC: %w", err)
	}
	return nil
}

func (a *Account) token() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.s.Token == "" {
		return "", ErrLogin
	}
	return a.s.Token, nil
}

// failed forgets a token that the website no longer accepts. The cars and what
// still has to be sent stay until somebody logs in.
func (a *Account) failed(token string, err error) error {
	if errors.Is(err, ErrLogin) {
		a.mu.Lock()
		if a.s.Token == token {
			a.s.Token = ""
			a.save()
		}
		a.mu.Unlock()
	}
	return err
}

// Code is what the user compares on the website.
type Code struct {
	Code string `json:"code"`
	URL  string `json:"url"`
}

// Login asks the website for a code, shows it, and waits until the user has
// approved this device there. The program never sees the password.
func (a *Account) Login(ctx context.Context, device string, show func(Code)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	a.mu.Lock()
	if a.stop != nil {
		a.stop() // a newer attempt replaces the older one
	}
	a.stop = stop
	a.mu.Unlock()
	var start struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		Expires    int    `json:"expires_in"`
		Interval   int    `json:"interval"`
	}
	if err := a.api.call(ctx, "POST", "/device/start", "", map[string]string{"name": device}, &start); err != nil {
		return err
	}
	show(Code{start.UserCode, a.api.server + "/device" + query("code", start.UserCode)})
	end := time.Now().Add(time.Duration(start.Expires) * time.Second)
	for time.Now().Before(end) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(max(1, start.Interval)) * pause):
		}
		var got struct{ Token, Email string }
		err := a.api.call(ctx, "POST", "/device/token", "", map[string]string{"device_code": start.DeviceCode}, &got)
		if errors.Is(err, errPending) || errors.Is(err, ErrOffline) {
			continue
		}
		if err != nil {
			return err
		}
		a.syncing.Lock()
		defer a.syncing.Unlock()
		a.mu.Lock()
		defer a.mu.Unlock()
		// Somebody else: nothing of the old account may mix in. Cars that were
		// saved without an account do go along.
		if a.s.Email != "" && a.s.Email != got.Email {
			a.s = state{}
			a.s.fill()
		}
		a.s.Email, a.s.Token = got.Email, got.Token
		return a.save()
	}
	return ErrExpired
}

var pause = time.Second // shorter in tests

// CancelLogin stops waiting for approval.
func (a *Account) CancelLogin() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stop != nil {
		a.stop()
	}
}

// Logout ends the login and removes everything of the account from this PC.
func (a *Account) Logout(ctx context.Context) error {
	a.syncing.Lock()
	defer a.syncing.Unlock()
	a.mu.Lock()
	token := a.s.Token
	a.s = state{}
	a.s.fill()
	err := os.Remove(a.path)
	a.mu.Unlock()
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if token != "" {
		a.api.call(ctx, "DELETE", "/device", token, nil, nil) // offline: the website still lists it
	}
	return err
}

const perRequest = 400 // the website takes 500

// Sync gets what changed on the website and sends what waits here.
func (a *Account) Sync(ctx context.Context) error {
	a.syncing.Lock()
	defer a.syncing.Unlock()
	token, err := a.token()
	if err != nil {
		return err
	}
	a.mu.Lock()
	whole := a.s.Whole
	if !whole { // older versions did not keep the history
		a.s.Revision = 0
	}
	a.mu.Unlock()
	if err := a.pull(ctx, token); err != nil {
		return a.failed(token, err)
	}
	if !whole {
		a.mu.Lock()
		a.s.Whole = true
		a.mu.Unlock()
	}
	sent := false
	var refused error
	for {
		a.mu.Lock()
		w := a.s.Waiting
		// Cars go first: the rest belongs to them.
		send := items{Cars: slices.Clone(w.Cars[:min(perRequest, len(w.Cars))])}
		if len(w.Cars) == 0 {
			send.Events = slices.Clone(w.Events[:min(100, len(w.Events))])
			send.Settings = slices.Clone(w.Settings[:min(perRequest-100, len(w.Settings))])
		}
		a.mu.Unlock()
		if send.count() == 0 {
			break
		}
		var got struct {
			Results map[string]string `json:"results"`
		}
		if err := a.api.call(ctx, "POST", "/sync", token, send, &got); err != nil {
			return a.failed(token, err)
		}
		// Whatever the website thought of an item (older, exists, unknown
		// car), sending it again would give the same answer.
		a.mu.Lock()
		a.s.Waiting.Cars = without(a.s.Waiting.Cars, send.Cars, func(c car) string { return c.ID + c.Updated.String() })
		a.s.Waiting.Events = without(a.s.Waiting.Events, send.Events, func(e event) string { return e.ID })
		a.s.Waiting.Settings = without(a.s.Waiting.Settings, send.Settings, func(s settings) string { return s.ID + s.Updated.String() })
		for _, c := range send.Cars {
			if r := got.Results[c.ID]; r == "full" || r == "invalid" {
				a.forget(c.ID) // it is not in the account, so do not pretend
				refused = fmt.Errorf("the website did not accept the car %q (%s)", strings.TrimSpace(c.Make+" "+c.Model), r)
			}
		}
		err := a.save()
		a.mu.Unlock()
		if err != nil {
			return err
		}
		sent = true
	}
	if sent { // the website decides; take over what it made of it
		if err := a.pull(ctx, token); err != nil {
			return a.failed(token, err)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.s.Synced = time.Now()
	return errors.Join(refused, a.save())
}

func without[T any](list, gone []T, key func(T) string) []T {
	keys := map[string]bool{}
	for _, x := range gone {
		keys[key(x)] = true
	}
	return slices.DeleteFunc(slices.Clone(list), func(x T) bool { return keys[key(x)] })
}

func (a *Account) pull(ctx context.Context, token string) error {
	for more := true; more; {
		a.mu.Lock()
		since := a.s.Revision
		a.mu.Unlock()
		var got struct {
			items
			Revision int64 `json:"revision"`
			More     bool  `json:"more"`
		}
		if err := a.api.call(ctx, "GET", "/sync"+query("since", fmt.Sprint(since)), token, nil, &got); err != nil {
			return err
		}
		if got.More && got.Revision <= since {
			return errors.New("the website gave an answer that the app does not understand")
		}
		a.mu.Lock()
		for _, c := range got.Cars {
			if c.Deleted {
				a.forget(c.ID)
				continue
			}
			a.s.Cars[c.ID] = c
			a.merge(c)
		}
		for _, s := range got.Settings {
			if s.Deleted {
				delete(a.s.Settings, s.ID)
			} else if old, ok := a.s.Settings[s.ID]; !ok || !old.Updated.After(s.Updated) {
				a.s.Settings[s.ID] = s
			}
		}
		for _, e := range got.Events {
			if e.Deleted {
				delete(a.s.Events, e.ID)
			} else if !slices.ContainsFunc(a.s.Waiting.Events, func(w event) bool { return w.ID == e.ID && w.Deleted }) {
				a.s.Events[e.ID] = e
			}
		}
		if !got.More {
			a.prune()
		}
		a.s.Revision, more = got.Revision, got.More
		err := a.save()
		a.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// mostEvents is how much history of one car is kept on this PC. The website
// keeps more.
const mostEvents = 300

// history returns the events of a car, the newest first.
func (a *Account) history(id string) []event {
	var out []event
	for _, e := range a.s.Events {
		if e.Car == id {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(x, y event) int {
		return cmp.Or(y.Happened.Compare(x.Happened), y.Updated.Compare(x.Updated), strings.Compare(x.ID, y.ID))
	})
	return out
}

// prune removes history without a car, and the oldest of what is too much.
func (a *Account) prune() {
	maps.DeleteFunc(a.s.Events, func(_ string, e event) bool { _, ok := a.s.Cars[e.Car]; return !ok })
	if len(a.s.Events) <= mostEvents {
		return
	}
	for id := range a.s.Cars {
		if h := a.history(id); len(h) > mostEvents {
			for _, e := range h[mostEvents:] {
				delete(a.s.Events, e.ID)
			}
		}
	}
}

// forget removes a car with everything that belongs to it.
func (a *Account) forget(id string) {
	delete(a.s.Cars, id)
	delete(a.s.Settings, id)
	delete(a.s.Last, id)
	delete(a.s.LastAt, id)
	maps.DeleteFunc(a.s.Events, func(_ string, e event) bool { return e.Car == id })
	w := &a.s.Waiting
	w.Cars = slices.DeleteFunc(w.Cars, func(c car) bool { return c.ID == id })
	w.Events = slices.DeleteFunc(w.Events, func(e event) bool { return e.Car == id })
	w.Settings = slices.DeleteFunc(w.Settings, func(s settings) bool { return s.ID == id })
}

// merge joins a car that was saved here without internet with the same car
// that another laptop saved in the meantime.
func (a *Account) merge(c car) {
	if c.VIN == nil {
		return
	}
	for _, w := range slices.Clone(a.s.Waiting.Cars) {
		if w.ID == c.ID || w.VIN == nil || *w.VIN != *c.VIN {
			continue
		}
		a.s.Waiting.Cars = slices.DeleteFunc(a.s.Waiting.Cars, func(x car) bool { return x.ID == w.ID })
		for i := range a.s.Waiting.Events {
			if a.s.Waiting.Events[i].Car == w.ID {
				a.s.Waiting.Events[i].Car = c.ID
			}
		}
		for id, e := range a.s.Events {
			if e.Car == w.ID {
				e.Car = c.ID
				a.s.Events[id] = e
			}
		}
		for i := range a.s.Waiting.Settings {
			if a.s.Waiting.Settings[i].ID == w.ID {
				a.s.Waiting.Settings[i].ID = c.ID
			}
		}
		if s, ok := a.s.Settings[w.ID]; ok {
			s.ID = c.ID
			a.s.Settings[c.ID] = s
			delete(a.s.Settings, w.ID)
		}
		if l, ok := a.s.Last[w.ID]; ok {
			a.s.Last[c.ID], a.s.LastAt[c.ID] = l, a.s.LastAt[w.ID]
			delete(a.s.Last, w.ID)
			delete(a.s.LastAt, w.ID)
		}
		delete(a.s.Cars, w.ID)
	}
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0F|0x40, b[8]&0x3F|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// now has the precision of the website.
func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (a *Account) byVIN(vin string) (car, bool) {
	if vin != "" {
		for _, c := range a.s.Cars {
			if c.VIN != nil && *c.VIN == vin {
				return c, true
			}
		}
	}
	return car{}, false
}

var (
	errNoVIN = errors.New("this car does not tell its VIN, so the app cannot recognise it next time and cannot save it")
	errNoCar = errors.New("this car is not in the Garage")
)

// putCar stores a car and plans to send it.
func (a *Account) putCar(c car) error {
	t := now()
	if !t.After(c.Updated) { // the clock may be behind
		t = c.Updated.Add(time.Millisecond)
	}
	c.Updated = t
	a.s.Cars[c.ID] = c
	c.Revision = 0
	a.s.Waiting.Cars = append(slices.DeleteFunc(a.s.Waiting.Cars, func(x car) bool { return x.ID == c.ID }), c)
	return a.save()
}

// RenameCar changes the name; "" is the make and model.
func (a *Account) RenameCar(id, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.s.Cars[id]
	if !ok {
		return errNoCar
	}
	c.Name = cut(strings.TrimSpace(name), 80)
	return a.putCar(c)
}

// DeleteCar removes a car with its history, also on the website.
func (a *Account) DeleteCar(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.s.Cars[id]
	if !ok {
		return errNoCar
	}
	a.forget(id)
	if a.s.Email != "" { // otherwise it never was on the website
		t := now()
		if !t.After(c.Updated) {
			t = c.Updated.Add(time.Millisecond)
		}
		a.s.Waiting.Cars = append(a.s.Waiting.Cars, car{item: item{ID: id, Updated: t, Deleted: true}})
	}
	return a.save()
}

func (a *Account) putEvent(e event) error {
	a.s.Events[e.ID] = e
	a.s.Waiting.Events = append(a.s.Waiting.Events, e)
	a.prune()
	return a.save()
}

// AddNote adds the mileage or a note to the history. km is negative when it
// is not filled in.
func (a *Account) AddNote(id string, km int, note string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.s.Cars[id]
	if !ok {
		return errNoCar
	}
	note = strings.TrimSpace(note)
	switch {
	case km < 0 && note == "":
		return errors.New("fill in the mileage or a note")
	case km > 5_000_000:
		return errors.New("this mileage is not possible")
	case len([]rune(note)) > 2000:
		return errors.New("this note is too long")
	}
	e := event{item: item{ID: newID(), Updated: now()}, Car: id, Happened: now().Truncate(time.Second), Faults: []obd.Fault{}, Units: []string{}, Note: note}
	if km >= 0 {
		e.Mileage, c.Mileage = &km, &km
		if err := a.putCar(c); err != nil {
			return err
		}
	}
	return a.putEvent(e)
}

// RemoveEvent takes one line out of the history.
func (a *Account) RemoveEvent(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, ok := a.s.Events[id]
	if !ok {
		return nil
	}
	delete(a.s.Events, id)
	a.s.Waiting.Events = slices.DeleteFunc(a.s.Waiting.Events, func(w event) bool { return w.ID == id })
	if a.s.Email != "" {
		a.s.Waiting.Events = append(a.s.Waiting.Events, event{item: item{ID: id, Updated: now(), Deleted: true}, Car: e.Car})
	}
	if e.Mileage != nil { // go back to the mileage before this one
		if c, ok := a.s.Cars[e.Car]; ok && c.Mileage != nil && *c.Mileage == *e.Mileage {
			c.Mileage = nil
			for _, x := range a.history(e.Car) {
				if x.Mileage != nil {
					c.Mileage = x.Mileage
					break
				}
			}
			return a.putCar(c)
		}
	}
	return a.save()
}

// SaveCar adds the connected car to the Garage. That works without an account.
func (a *Account) SaveCar(vin, name string, c obd.Car) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !obd.IsVIN(vin) {
		return errNoVIN
	}
	if _, ok := a.byVIN(vin); ok {
		return nil
	}
	return a.putCar(car{item: item{ID: newID()}, Name: cut(strings.TrimSpace(name), 80), Make: cut(c.Maker, 60), Model: cut(c.Model, 60), Year: c.Year, Engine: cut(c.Engine, 60), VIN: &vin})
}

// again is how long the same faults are not saved a second time.
const again = 12 * time.Hour

// AddFaults adds the result of reading the faults to the history of a car. It
// returns false if the car is not saved, or nothing changed. With a note it is
// always added.
func (a *Account) AddFaults(vin string, r obd.FaultReport, note string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.byVIN(vin)
	if !ok {
		return false, nil
	}
	e := event{item: item{ID: newID(), Updated: now()}, Car: c.ID, Happened: now().Truncate(time.Second), Faults: []obd.Fault{}, Units: append([]string{}, r.Clean...), Note: cut(note, 2000)}
	if r.KM > 0 { // the car knows it best
		e.Mileage = &r.KM
		if c.Mileage == nil || *c.Mileage != r.KM {
			c.Mileage = &r.KM
			if err := a.putCar(c); err != nil {
				return false, err
			}
		}
	}
	for _, f := range r.Faults {
		if !slices.Contains(e.Units, f.Unit) {
			e.Units = append(e.Units, f.Unit)
		}
		if len(e.Faults) < 200 {
			f.Text = cut(f.Text, 150)
			e.Faults = append(e.Faults, f)
		}
	}
	if len(e.Units) > 100 {
		e.Units = e.Units[:100]
	}
	// A description that was looked up in the meantime is not another fault.
	bare := slices.Clone(e.Faults)
	for i := range bare {
		bare[i].Text, bare[i].When, bare[i].KM = "", "", 0
	}
	same, _ := json.Marshal([]any{bare, e.Units})
	if note == "" && a.s.Last[c.ID] == string(same) && time.Since(a.s.LastAt[c.ID]) < again {
		return false, nil
	}
	a.s.Last[c.ID], a.s.LastAt[c.ID] = string(same), time.Now()
	return true, a.putEvent(e)
}

// Settings returns what was chosen for a car, or nil.
func (a *Account) Settings(vin string) json.RawMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, ok := a.byVIN(vin); ok {
		return a.s.Settings[c.ID].Data
	}
	return nil
}

// SetSettings remembers what is chosen for a car.
func (a *Account) SetSettings(vin string, data json.RawMessage) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.byVIN(vin)
	if !ok {
		return errNoCar
	}
	if string(a.s.Settings[c.ID].Data) == string(data) {
		return nil
	}
	s := settings{item{ID: c.ID, Updated: now()}, data}
	a.s.Settings[c.ID] = s
	a.s.Waiting.Settings = append(slices.DeleteFunc(a.s.Waiting.Settings, func(x settings) bool { return x.ID == c.ID }), s)
	return a.save()
}

// Scan is a scan on the website.
type Scan struct {
	ID       string    `json:"id"`
	Status   string    `json:"status"`
	Make     string    `json:"make"`
	Model    string    `json:"model"`
	Year     int       `json:"year"`
	Created  time.Time `json:"created_at"`
	URL      string    `json:"url"`
	Messages int       `json:"messages"`
}

// SendScan sends a scan file.
func (a *Account) SendScan(ctx context.Context, vin string, file []byte) (Scan, error) {
	token, err := a.token()
	if err != nil {
		return Scan{}, err
	}
	a.mu.Lock()
	path := "/scans"
	c, ok := a.byVIN(vin)
	if ok && c.Revision > 0 { // the website knows it
		path += query("car", c.ID)
	}
	a.mu.Unlock()
	var out Scan
	err = a.api.call(ctx, "POST", path, token, file, &out)
	var p *Problem
	if errors.As(err, &p) && p.Code == "unknown_car" { // deleted there in the meantime
		err = a.api.call(ctx, "POST", "/scans", token, file, &out)
	}
	return out, a.failed(token, err)
}

// Scans lists the scans that were sent.
func (a *Account) Scans(ctx context.Context) ([]Scan, error) {
	token, err := a.token()
	if err != nil {
		return nil, err
	}
	out := struct {
		Scans []Scan `json:"scans"`
	}{Scans: []Scan{}}
	err = a.api.call(ctx, "GET", "/scans", token, nil, &out)
	return out.Scans, a.failed(token, err)
}

// CarInfo is a car as the window shows it, without its VIN.
type CarInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	About   string `json:"about"`
	Waiting bool   `json:"waiting"` // not on the website yet
	URL     string `json:"url"`     // on the website; "" if it is not there
	Mileage int    `json:"mileage"` // -1 if unknown
}

// Event is a line of the history as the window shows it.
type Event struct {
	ID      string      `json:"id"`
	Time    int64       `json:"time"` // ms
	Mileage int         `json:"mileage"`
	Faults  []obd.Fault `json:"faults"`
	Units   []string    `json:"units"`
	Note    string      `json:"note"`
}

// Page is everything about one car, without its VIN.
type Page struct {
	CarInfo
	Make    string  `json:"make"`
	Model   string  `json:"model"`
	Year    int     `json:"year"`
	Engine  string  `json:"engine"`
	History []Event `json:"history"` // newest first
}

func kilometres(m *int) int {
	if m == nil {
		return -1
	}
	return *m
}

// Page describes one car.
func (a *Account) Page(id string) (Page, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, ok := a.s.Cars[id]
	if !ok {
		return Page{}, errNoCar
	}
	out := Page{CarInfo: a.info(c), Make: c.Make, Model: c.Model, Year: c.Year, Engine: c.Engine, History: []Event{}}
	for _, e := range a.history(id) {
		out.History = append(out.History, Event{e.ID, e.Happened.UnixMilli(), kilometres(e.Mileage), append([]obd.Fault{}, e.Faults...), append([]string{}, e.Units...), e.Note})
	}
	return out, nil
}

func (a *Account) info(c car) CarInfo {
	about := strings.TrimSpace(c.Make + " " + c.Model)
	name := c.Name
	if name == "" {
		name = about
	}
	if name == "" {
		name = "Car without a name"
	}
	if c.Year > 0 {
		about = strings.TrimSpace(fmt.Sprintf("%s %d", about, c.Year))
	}
	out := CarInfo{ID: c.ID, Name: name, About: about, Mileage: kilometres(c.Mileage)}
	out.Waiting = slices.ContainsFunc(a.s.Waiting.Cars, func(w car) bool { return w.ID == c.ID })
	if a.s.Token != "" && c.Revision > 0 {
		out.URL = a.api.server + "/cars/" + c.ID
	}
	return out
}

// Status is what the window shows.
type Status struct {
	LoggedIn bool      `json:"loggedIn"`
	Email    string    `json:"email"`
	Website  string    `json:"website"`
	Cars     []CarInfo `json:"cars"`
	Waiting  int       `json:"waiting"` // changes that still have to be sent
	Synced   int64     `json:"synced"`  // ms; 0: never
	Current  string    `json:"current"` // ID of the connected car, if it is saved
	CanSave  bool      `json:"canSave"` // the connected car can be saved
	NoVIN    bool      `json:"noVIN"`   // the connected car cannot be recognised
}

// Status describes the account; vin is of the connected car, connected tells
// whether there is one.
func (a *Account) Status(vin string, connected bool) Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := Status{LoggedIn: a.s.Token != "", Email: a.s.Email, Website: a.api.server, Cars: []CarInfo{}, Waiting: a.s.Waiting.count()}
	if !a.s.Synced.IsZero() {
		out.Synced = a.s.Synced.UnixMilli()
	}
	for _, id := range slices.Sorted(maps.Keys(a.s.Cars)) {
		out.Cars = append(out.Cars, a.info(a.s.Cars[id]))
	}
	slices.SortStableFunc(out.Cars, func(x, y CarInfo) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	if connected {
		c, ok := a.byVIN(vin)
		out.Current = c.ID
		out.NoVIN = !obd.IsVIN(vin)
		out.CanSave = !ok && !out.NoVIN
	}
	return out
}
