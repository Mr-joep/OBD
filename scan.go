package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"canmon/internal/about"
	"canmon/internal/can"
	"canmon/internal/scan"
)

// theScan returns the scan that is being made. It survives a lost connection.
func (a *App) theScan() *scan.Scan {
	a.scanMu.Lock()
	defer a.scanMu.Unlock()
	if a.scan == nil {
		a.scan = &scan.Scan{}
	}
	return a.scan
}

func (a *App) onScan(p scan.Progress) { a.emit("scan", p) }

// scanning runs a part of a scan, which PauseScan can interrupt.
func (a *App) scanning(do func(context.Context, *connection) error) error {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a.scanMu.Lock()
	if a.stopScan != nil {
		a.scanMu.Unlock()
		return errors.New("the scan is still running")
	}
	a.stopScan = stop
	a.scanMu.Unlock()
	defer func() {
		a.scanMu.Lock()
		a.stopScan = nil
		a.scanMu.Unlock()
	}()
	err := a.ask(func(c *connection) error {
		a.mu.Lock()
		a.scanKind, a.scanBitrate = string(c.kind), c.bitrate
		a.mu.Unlock()
		return do(ctx, c)
	})
	if errors.Is(err, can.ErrClosed) {
		return errors.New("the connection was closed; connect again to continue")
	}
	return err
}

// FindScanUnits looks for the control units of the car, before a deep scan.
func (a *App) FindScanUnits() (out scan.Found, err error) {
	s := a.theScan()
	err = a.scanning(func(ctx context.Context, c *connection) error {
		out, err = s.Find(ctx, c.reader, a.onScan)
		return err
	})
	return out, err
}

// StartScan does a round, or continues the one that was interrupted. It
// returns when the round is done or paused.
func (a *App) StartScan(o scan.Options) (scan.Status, error) {
	s := a.theScan()
	err := a.scanning(func(ctx context.Context, c *connection) error { return s.Run(ctx, c.reader, o, a.onScan) })
	if err != nil {
		return scan.Status{}, err
	}
	return s.Status()
}

// PauseScan interrupts the round at the next request.
func (a *App) PauseScan() {
	a.scanMu.Lock()
	defer a.scanMu.Unlock()
	if a.stopScan != nil {
		a.stopScan()
	}
}

// StopScan ends an interrupted round and keeps what was read.
func (a *App) StopScan() (scan.Status, error) {
	s := a.theScan()
	if err := s.Close(); err != nil {
		return scan.Status{}, err
	}
	return s.Status()
}

// ScanStatus tells how far the scan is.
func (a *App) ScanStatus() (scan.Status, error) { return a.theScan().Status() }

// NewScan throws the scan away and starts with an empty one.
func (a *App) NewScan() error {
	a.scanMu.Lock()
	defer a.scanMu.Unlock()
	if a.stopScan != nil {
		return errors.New("pause the scan first")
	}
	a.scan = nil
	return nil
}

func (a *App) buildScan(d scan.Details) (*scan.File, error) {
	d.App = fmt.Sprintf("%s %s (%s)", about.Name, about.Version, build())
	a.mu.Lock()
	d.Kind, d.Bitrate = a.scanKind, a.scanBitrate
	a.mu.Unlock()
	return a.theScan().Build(d)
}

// ScanPreview is what the user sees before saving.
type ScanPreview struct {
	Units  []ScanUnit    `json:"units"`
	Hidden []scan.Hidden `json:"hidden"`
	Text   string        `json:"text"` // the file itself
	Cut    bool          `json:"cut"`  // Text is only the start
	Size   int           `json:"size"`
}

type ScanUnit struct {
	Name     string `json:"name"`
	Request  string `json:"request"`
	Answers  int    `json:"answers"`
	Changing int    `json:"changing"`
	Refused  int    `json:"refused"`
}

const previewSize = 100_000

// PreviewScan shows what would be saved.
func (a *App) PreviewScan(d scan.Details) (ScanPreview, error) {
	f, err := a.buildScan(d)
	if err != nil {
		return ScanPreview{}, err
	}
	text, err := f.Text()
	if err != nil {
		return ScanPreview{}, err
	}
	p := ScanPreview{Units: []ScanUnit{}, Hidden: f.Hidden, Size: len(text)}
	for _, u := range f.Units {
		x := ScanUnit{Name: u.Name, Request: u.Request}
		answers, changing := map[string]bool{}, map[string]bool{}
		for id := range u.Identity {
			answers["22"+id] = true
		}
		for _, r := range f.Rounds {
			if r.Unit != u.Request {
				continue
			}
			for req, a := range r.Answers {
				answers[req] = true
				if len(a) > 1 {
					changing[req] = true
				}
			}
			for _, s := range r.Refused {
				var from, to int
				fmt.Sscanf(s[0]+" "+s[1], "%X %X", &from, &to)
				x.Refused += to - from + 1
			}
		}
		x.Answers, x.Changing = len(answers), len(changing)
		p.Units = append(p.Units, x)
	}
	if len(text) > previewSize {
		text, p.Cut = text[:previewSize], true
	}
	p.Text = string(text)
	return p, nil
}

// SaveScan saves the scan in the folder for recordings and returns its name.
func (a *App) SaveScan(d scan.Details) (string, error) {
	f, err := a.buildScan(d)
	if err != nil {
		return "", err
	}
	dir, err := a.recordingsDir()
	if err != nil {
		return "", err
	}
	name := f.Name()
	for n := 2; ; n++ {
		file, err := create(dir, name+scan.Ending)
		if errors.Is(err, os.ErrExist) && n < 1000 {
			name = fmt.Sprintf("%s-%d", f.Name(), n)
			continue
		}
		if err != nil {
			return "", err
		}
		err = f.Write(file)
		if e := file.Close(); err == nil {
			err = e
		}
		path := filepath.Join(dir, name+scan.Ending)
		if err != nil {
			os.Remove(path) // our own, not complete
			return "", err
		}
		return path, nil
	}
}
