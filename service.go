package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"canmon/internal/obd"
)

// Resetting the service goes in two steps, like clearing faults: PrepareService
// reads and saves what is there now, and ResetService needs its permission.

type serviceReset struct {
	token string
	until time.Time
	kind  string // "inspection" or "oil"
	file  string
	old   []obd.Counter
	done  bool // it was reset, so it can be undone
}

var serviceNames = map[string]string{"inspection": "Inspection", "oil": "Oil change"}

// ServicePlan is what the user sees before anything is written.
type ServicePlan struct {
	Token  string      `json:"token"` // "" if it is not possible now
	Why    string      `json:"why"`
	Checks []obd.Check `json:"checks"`
	File   string      `json:"file"` // with the old values
}

// PrepareService changes nothing in the car.
func (a *App) PrepareService(kind string) (out ServicePlan, err error) {
	if serviceNames[kind] == "" {
		return out, errors.New("unknown kind of service")
	}
	err = a.ask(func(c *connection) error {
		a.progress("Reading the service counters…")
		old, err := c.reader.Counters(kind)
		if err != nil {
			return err
		}
		if out.Checks, _, err = c.reader.ClearChecks(true); err != nil {
			return err
		}
		for _, x := range out.Checks {
			if !x.OK {
				out.Why = "The car is not ready yet. Nothing was changed."
				return nil
			}
		}
		if out.File, err = a.backupService(c, kind, old); err != nil {
			return fmt.Errorf("nothing was changed, because the old values could not be saved: %w", err)
		}
		out.Token = rand.Text()
		a.mu.Lock()
		c.service = &serviceReset{token: out.Token, until: time.Now().Add(permission), kind: kind, file: out.File, old: old}
		a.mu.Unlock()
		return nil
	})
	return out, err
}

func counterLines(cs []obd.Counter) string {
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, "  %04X: %X\r\n", c.ID, c.Value)
	}
	return b.String()
}

// backupService writes the old values to a file, without the VIN.
func (a *App) backupService(c *connection, kind string, old []obd.Counter) (string, error) {
	dir, err := a.recordingsDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "Service backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	now := time.Now()
	f, err := create(dir, now.Format(recordingName)+".txt")
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	car := *c.car0()
	a.mu.Unlock()
	_, e1 := fmt.Fprintf(f, "Service counters before the reset: %s\r\n%s\r\nCar: %s\r\n\r\nInstrument cluster 714, old values in hex:\r\n%s  Last change: %s\r\n", serviceNames[kind], now.Format("2006-01-02 15:04:05"),
		strings.TrimSpace(fmt.Sprintf("%s %s %d", car.Maker, car.Model, car.Year)), counterLines(old), c.reader.Signature())
	return f.Name(), errors.Join(e1, f.Sync(), f.Close())
}

// ResetService sets the counters to zero, with the permission of PrepareService.
// shop is the workshop number for a car that asks for one.
func (a *App) ResetService(token string, shop int) error {
	return a.ask(func(c *connection) error {
		a.mu.Lock()
		s := c.service
		if s != nil && !s.done {
			c.service = nil // whatever happens, only once
		}
		a.mu.Unlock()
		if s == nil || token == "" || s.token != token || s.done || time.Now().After(s.until) {
			return errors.New("nothing was changed: this took too long. Start again")
		}
		a.progress("Resetting the service…")
		if err := c.reader.SetCounters(s.old, obd.Zero(s.old), shop); err != nil {
			note(s.file, "Not reset: "+err.Error())
			return err
		}
		note(s.file, fmt.Sprintf("Reset. The counters are 0 now. Workshop number, if the car asked for it: %05d.", shop))
		s.done = true
		a.mu.Lock()
		c.service = s
		a.mu.Unlock()
		a.noteService(c, serviceNames[s.kind]+": service reset with the app")
		return nil
	})
}

// UndoService puts the old values back, as long as the connection lasts.
func (a *App) UndoService(shop int) error {
	return a.ask(func(c *connection) error {
		a.mu.Lock()
		s := c.service
		a.mu.Unlock()
		if s == nil || !s.done {
			return errors.New("there is nothing to put back")
		}
		a.progress("Putting the old values back…")
		now, err := c.reader.Counters(s.kind)
		if err != nil {
			return err
		}
		if err := c.reader.SetCounters(now, s.old, shop); err != nil {
			note(s.file, "Not put back: "+err.Error())
			return err
		}
		note(s.file, "The old values are back.")
		a.mu.Lock()
		c.service = nil
		a.mu.Unlock()
		a.noteService(c, serviceNames[s.kind]+": service reset undone")
		return nil
	})
}

// noteService adds it to the history, if the car is in the Garage.
func (a *App) noteService(c *connection, text string) {
	if id := a.theAccount().Status(c.reader.VIN(), true).Current; id != "" {
		if err := a.theAccount().AddNote(id, -1, text); err != nil {
			a.emit("account", err.Error())
			return
		}
		a.syncSoon()
	}
}
