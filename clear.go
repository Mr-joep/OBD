package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"canmon/internal/obd"
)

// Clearing fault codes goes in two steps. PrepareClear reads everything, saves
// it and gives a permission. ClearFaults needs that permission, once and within
// a few minutes, on the same connection.

type clearing struct {
	token  string
	until  time.Time
	file   string
	before obd.FaultReport
	units  []string // the ones that were agreed on
}

const permission = 5 * time.Minute

// ClearPlan is what the user sees before anything is cleared.
type ClearPlan struct {
	Token  string          `json:"token"` // "" if it is not possible now
	Why    string          `json:"why"`   // not possible, because
	Checks []obd.Check     `json:"checks"`
	Report obd.FaultReport `json:"report"`
	Clears []obd.Fault     `json:"clears"` // those that can go away
	File   string          `json:"file"`   // the backup
}

// clearable returns the faults of these control units that can be cleared. Permanent ones
// only go away by themselves, after the car has tested the repair.
func clearable(r obd.FaultReport, units []string) []obd.Fault {
	out := []obd.Fault{}
	for _, f := range r.Faults {
		if f.Code != "" && f.Kind != "Permanent" && slices.Contains(units, f.Unit) {
			out = append(out, f)
		}
	}
	return out
}

// PrepareClear changes nothing in the car.
func (a *App) PrepareClear() (out ClearPlan, err error) {
	err = a.ask(func(c *connection) error {
		a.mu.Lock()
		c.clear = nil
		a.mu.Unlock()
		out.Report, err = c.reader.Faults(a.progress)
		if err != nil {
			return err
		}
		a.explain(out.Report)
		a.keepFaults(c.reader.VIN(), out.Report, "")
		out.Clears = clearable(out.Report, c.reader.ClearUnits())
		others := clearable(out.Report, c.reader.ClearModules())
		a.progress("Checking whether the car is ready…")
		var off bool
		if out.Checks, off, err = c.reader.ClearChecks(len(others) > 0); err != nil {
			return err
		}
		if len(others) > 0 {
			if !off { // the codes of the engine need an engine that is off
				out.Clears = []obd.Fault{}
			}
			out.Clears = append(out.Clears, others...)
		}
		if len(out.Clears) == 0 {
			out.Why = "There is nothing that the app can clear."
			return nil
		}
		for _, x := range out.Checks {
			if !x.OK {
				out.Why = "The car is not ready yet. Nothing was changed."
				return nil
			}
		}
		a.progress("Saving a backup…")
		freeze, err := c.reader.FreezeFrame()
		if err != nil {
			return err
		}
		if out.File, err = a.backupFaults(c, out, freeze); err != nil {
			return fmt.Errorf("nothing was cleared, because the backup could not be saved: %w", err)
		}
		out.Token = rand.Text()
		a.mu.Lock()
		var units []string
		for _, f := range out.Clears {
			units = append(units, f.Unit)
		}
		c.clear = &clearing{out.Token, time.Now().Add(permission), out.File, out.Report, units}
		a.mu.Unlock()
		return nil
	})
	return out, err
}

func faultLines(fs []obd.Fault) string {
	if len(fs) == 0 {
		return "  none\r\n"
	}
	var b strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&b, "  %s\r\n", strings.Join(slices.DeleteFunc([]string{f.Unit, f.Code, f.Kind, moment(f), f.Text}, func(s string) bool { return s == "" }), " | "))
	}
	return b.String()
}

// moment is when a fault happened, or "".
func moment(f obd.Fault) string {
	switch {
	case f.KM == 0:
		return ""
	case f.When == "":
		return fmt.Sprintf("at %d km", f.KM)
	}
	return fmt.Sprintf("%s at %d km", f.When, f.KM)
}

// backupFaults writes a file that people can read. It has no VIN.
func (a *App) backupFaults(c *connection, p ClearPlan, freeze []obd.Item) (string, error) {
	dir, err := a.recordingsDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "Fault backups")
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
	var b strings.Builder
	fmt.Fprintf(&b, "Fault codes before clearing\r\n%s\r\nCar: %s\r\nEngine control unit: %s\r\n\r\n", now.Format("2006-01-02 15:04:05"),
		strings.TrimSpace(fmt.Sprintf("%s %s %d", car.Maker, car.Model, car.Year)), strings.TrimSpace(car.ECU+" "+car.Software))
	if p.Report.KM > 0 {
		fmt.Fprintf(&b, "Mileage: %d km\r\n\r\n", p.Report.KM)
	}
	b.WriteString("Faults:\r\n" + faultLines(p.Report.Faults))
	fmt.Fprintf(&b, "\r\nControl units without faults: %s\r\n", strings.Join(p.Report.Clean, ", "))
	if len(freeze) > 0 {
		b.WriteString("\r\nValues at the moment of the fault:\r\n")
		for _, i := range freeze {
			fmt.Fprintf(&b, "  %s: %s\r\n", i.Name, i.Text)
		}
	}
	_, e1 := f.WriteString(b.String())
	return f.Name(), errors.Join(e1, f.Sync(), f.Close())
}

// car0 is the car, or an empty one if it is not known.
func (c *connection) car0() *obd.Car {
	if c.car == nil {
		return &obd.Car{}
	}
	return c.car
}

// ClearResult is what happened, according to the car itself.
type ClearResult struct {
	Report   obd.FaultReport `json:"report"` // read again
	Gone     []obd.Fault     `json:"gone"`
	Problems []string        `json:"problems"`
	File     string          `json:"file"`
}

// ClearFaults clears the fault codes for which PrepareClear gave permission.
func (a *App) ClearFaults(token string) (out ClearResult, err error) {
	err = a.ask(func(c *connection) error {
		a.mu.Lock()
		p := c.clear
		c.clear = nil // whatever happens, only once
		a.mu.Unlock()
		if p == nil || token == "" || p.token != token || time.Now().After(p.until) {
			return errors.New("nothing was cleared: this took too long. Start again")
		}
		out.File = p.file
		a.progress("Clearing the fault codes…")
		problems, err := c.reader.Clear(p.units)
		out.Problems = append([]string{}, problems...)
		if errors.Is(err, obd.ErrNotReady) {
			note(p.file, "Not cleared: "+err.Error())
			return err
		}
		if err != nil {
			note(p.file, "It is unknown whether the faults were cleared: "+err.Error())
			return fmt.Errorf("it is unknown whether the faults were cleared, read them again: %w", err)
		}
		if out.Report, err = c.reader.Faults(a.progress); err != nil {
			note(p.file, "The command was sent, but reading the faults again failed: "+err.Error())
			return fmt.Errorf("the command was sent, but the faults could not be read again: %w", err)
		}
		a.explain(out.Report)
		out.Gone = []obd.Fault{}
		for _, f := range p.before.Faults {
			if f.Code != "" && !slices.ContainsFunc(out.Report.Faults, f.Same) {
				out.Gone = append(out.Gone, f)
			}
		}
		text := "Cleared:\r\n" + faultLines(out.Gone) + "\r\nFaults afterwards:\r\n" + faultLines(out.Report.Faults)
		if len(problems) > 0 {
			text += "\r\nProblems: " + strings.Join(problems, "; ") + "\r\n"
		}
		note(p.file, text)
		var codes []string
		for _, f := range out.Gone {
			if !slices.Contains(codes, f.Code) {
				codes = append(codes, f.Code)
			}
		}
		if len(codes) > 0 {
			a.keepFaults(c.reader.VIN(), out.Report, "Fault codes cleared with the app: "+strings.Join(codes, ", "))
		} else {
			a.keepFaults(c.reader.VIN(), out.Report, "")
		}
		return nil
	})
	return out, err
}

// note adds what happened to a backup.
func note(file, text string) {
	if f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "\r\n---- %s ----\r\n%s\r\n", time.Now().Format("2006-01-02 15:04:05"), text)
		f.Close()
	}
}
