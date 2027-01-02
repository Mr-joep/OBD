package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"canmon/internal/account"
	"canmon/internal/adapter"
	"canmon/internal/can"
	"canmon/internal/monitor"
	"canmon/internal/obd"
	"canmon/internal/scan"
	"canmon/internal/update"
)

// App holds the methods that the window can call.
type App struct {
	ctx     context.Context
	mu      sync.Mutex
	cur     *connection
	session int
	dirMu   sync.Mutex
	dir     string // for recordings; empty: the standard folder

	accOnce sync.Once
	acc     *account.Account // see theAccount

	codesOnce sync.Once
	codes     *account.Codebook // see theCodes

	scanMu   sync.Mutex
	scan     *scan.Scan         // nil until the first one
	stopScan context.CancelFunc // pauses the round that runs

	speed obd.Speed // for the next connection, under mu

	scanKind    string // the adapter that was used last, under mu
	scanBitrate int

	newer    *update.Release // found by CheckUpdate, under mu
	updating sync.Mutex

	tagMu sync.Mutex // guards the file with the cars of recordings
}

// connection is the running session. Its rights are checked here, so the
// locks do not depend on what the window shows.
type connection struct {
	session int
	rights  adapter.Rights
	kind    adapter.Kind
	bitrate int
	mon     *monitor.Monitor // nil for an ELM327
	link    obd.Link         // nil when requests are locked
	reader  *obd.Reader      // nil when requests are locked
	car     *obd.Car         // after Car has found it
	rec     *recorder        // nil while playing a recording
	clear   *clearing        // a clearing that was prepared, under mu
	service *serviceReset    // what may be reset, or undone
}

// Started describes a session that has just begun.
type Started struct {
	Session int            `json:"session"`
	Rights  adapter.Rights `json:"rights"`
}

type ended struct {
	Session int    `json:"session"`
	Error   string `json:"error"`
	File    string `json:"file"` // the recording that ended with it
}

var errLocked = errors.New("this function is locked for the current connection")

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.cleanUpdates()
}

func (a *App) shutdown(context.Context) { a.Stop() }

// Sources lists the connected adapters and the simulated cars.
func (a *App) Sources() ([]adapter.Info, error) {
	l, err := adapter.List()
	if len(l) > 0 && err != nil {
		println("listing adapters:", err.Error()) // the rest of the list is usable
		return l, nil
	}
	return l, err
}

func create(dir, name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
}

// SetSpeed chooses how many values are asked at once: "auto", "slow" or "fast".
// It counts from the next connection.
func (a *App) SetSpeed(s string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.speed = obd.Speed(s)
}

// StartLive connects to an adapter. Saving starts with StartRecording.
func (a *App) StartLive(id string, bitrate int, listenOnly bool) (Started, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
	con, err := adapter.Open(id, bitrate, listenOnly)
	if err != nil {
		return Started{}, err
	}
	c := &connection{rights: adapter.RightsFor(con.Kind, listenOnly), kind: con.Kind, link: con.Link, rec: &recorder{}}
	s := Started{Rights: c.rights}
	a.session++
	c.session, s.Session = a.session, a.session
	if con.Bus != nil {
		c.bitrate = bitrate
		var tap func(can.Frame)
		ready := make(chan struct{})
		if c.rights.Requests {
			l := obd.NewCANLink(func(f can.Frame) error { <-ready; return c.mon.Send(f) })
			c.link, tap = l, l.Deliver
		}
		c.mon = a.watch(con.Bus, tap, c)
		close(ready)
	}
	if c.link != nil {
		c.reader = obd.NewReader(c.link)
		c.reader.SetSpeed(a.speed)
	}
	a.cur = c
	return s, nil
}

// Play shows a recording on screen. Nothing is sent to a car.
func (a *App) Play(path string, speed float64) (Started, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
	src, err := can.OpenLog(path, speed)
	if err != nil {
		return Started{}, err
	}
	a.session++
	c := &connection{session: a.session, rights: adapter.Rights{Traffic: true}}
	c.mon = a.watch(src, nil, c)
	a.cur = c
	return Started{Session: c.session, Rights: c.rights}, nil
}

func (a *App) watch(src can.Source, tap func(can.Frame), c *connection) *monitor.Monitor {
	return monitor.Start(src, nil, tap,
		func(b monitor.Batch) { a.emit("batch", b) },
		func(err error) { a.emitEnded(c, err) })
}

func (a *App) emit(name string, data any) {
	if a.ctx != nil { // nil in tests
		runtime.EventsEmit(a.ctx, name, data)
	}
}

// emitEnded completes a recording and tells the window that c is over.
func (a *App) emitEnded(c *connection, err error) {
	e := ended{Session: c.session}
	if c.rec != nil {
		e.File = a.finish(c.rec)
	}
	if err != nil {
		e.Error = err.Error()
	}
	a.emit("ended", e)
}

// Stop ends the session. The files are complete when it returns.
func (a *App) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
}

func (a *App) stopLocked() {
	c := a.cur
	if c == nil {
		return
	}
	a.cur = nil
	a.PauseScan()
	if c.link != nil {
		c.link.Close()
	}
	if c.mon != nil {
		c.mon.Stop()
	}
	if c.mon == nil {
		a.emitEnded(c, nil)
	}
}

// ask runs a request if the current connection has the right to do so.
func (a *App) ask(do func(*connection) error) error {
	a.mu.Lock()
	c := a.cur
	a.mu.Unlock()
	if c == nil {
		return errors.New("not connected")
	}
	if !c.rights.Requests || c.link == nil {
		return errLocked
	}
	err := do(c)
	if errors.Is(err, obd.ErrLost) {
		a.mu.Lock()
		if a.cur == c { // not already stopped by the user
			a.cur = nil
			c.link.Close()
			a.emitEnded(c, err)
		}
		a.mu.Unlock()
	}
	return err
}

// Car finds out which car this is and which live values it offers.
func (a *App) Car() (out obd.Car, err error) {
	err = a.ask(func(c *connection) error {
		if out, err = c.reader.Detect(); err == nil {
			a.mu.Lock()
			c.car = &out
			a.mu.Unlock()
			c.rec.belongsTo(a.theAccount().Status(c.reader.VIN(), true).Current, out)
		}
		return err
	})
	return out, err
}

// Groups divides live values over requests. The values in one group are
// measured at the same moment.
func (a *App) Groups(ids []string) (out [][]string, err error) {
	err = a.ask(func(c *connection) error { out = c.reader.Groups(ids); return nil })
	return out, err
}

// ReadValues reads one group of live values.
func (a *App) ReadValues(ids []string) (out []obd.Reading, err error) {
	err = a.ask(func(c *connection) error {
		out, err = c.reader.Read(ids)
		if err != nil {
			return err
		}
		return c.rec.write(time.Now(), out)
	})
	return out, err
}

// Faults reads the faults of all control units.
func (a *App) Faults() (out obd.FaultReport, err error) {
	err = a.ask(func(c *connection) error {
		if out, err = c.reader.Faults(a.progress); err == nil {
			a.explain(out)
			a.keepFaults(c.reader.VIN(), out, "")
		}
		return err
	})
	return out, err
}

// Identify reads who the control units are.
func (a *App) Identify() (out []obd.Item, err error) {
	err = a.ask(func(c *connection) error { out, err = c.reader.Identify(a.progress); return err })
	return out, err
}

func (a *App) progress(text string) { a.emit("progress", text) }

// ChooseRecording lets the user pick a file; it returns "" when cancelled.
func (a *App) ChooseRecording() (string, error) {
	dir, err := a.recordingsDir()
	if err != nil {
		dir = "" // the user can still look elsewhere
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            "Open a recording",
		DefaultDirectory: dir,
		Filters:          []runtime.FileFilter{{DisplayName: "Recordings (*.csv, *.log)", Pattern: "*.csv;*.log"}},
	})
}

// ShowRecordings opens the folder with recordings in Explorer.
func (a *App) ShowRecordings() error {
	dir, err := a.recordingsDir()
	if err != nil {
		return err
	}
	cmd := exec.Command("explorer.exe", dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
