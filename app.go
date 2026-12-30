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
	"golang.org/x/sys/windows"

	"canmon/internal/adapter"
	"canmon/internal/can"
	"canmon/internal/monitor"
	"canmon/internal/obd"
)

// App holds the methods that the window can call.
type App struct {
	ctx     context.Context
	mu      sync.Mutex
	cur     *connection
	session int
}

// connection is the running session. Its rights are checked here, so the
// locks do not depend on what the window shows.
type connection struct {
	session int
	rights  adapter.Rights
	mon     *monitor.Monitor // nil for an ELM327
	link    obd.Link         // nil when requests are locked
	reader  *obd.Reader      // nil when requests are locked
	values  *valueLog        // nil when nothing is saved
}

// Started describes a session that has just begun.
type Started struct {
	Session int            `json:"session"`
	File    string         `json:"file"` // empty when nothing is saved
	Rights  adapter.Rights `json:"rights"`
}

type ended struct {
	Session int    `json:"session"`
	Error   string `json:"error"`
}

var errLocked = errors.New("this function is locked for the current connection")

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func (a *App) shutdown(context.Context) { a.Stop() }

func recordingsDir() (string, error) {
	docs, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(docs, "CAN Monitor")
	return dir, os.MkdirAll(dir, 0o755)
}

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

// StartLive connects to an adapter and optionally saves everything.
func (a *App) StartLive(id string, bitrate int, listenOnly, save bool) (Started, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
	con, err := adapter.Open(id, bitrate, listenOnly)
	if err != nil {
		return Started{}, err
	}
	c := &connection{rights: adapter.RightsFor(con.Kind, listenOnly), link: con.Link}
	var file *os.File
	s := Started{Rights: c.rights}
	if save {
		dir, err := recordingsDir()
		name := time.Now().Format("2006-01-02 15.04.05.000")
		if err == nil && con.Bus != nil {
			file, err = create(dir, name+".log")
		}
		c.values = &valueLog{path: filepath.Join(dir, name+".csv")}
		if err == nil && con.Bus == nil {
			err = c.values.open() // the only file of this session
		}
		if err != nil {
			if con.Bus != nil {
				con.Bus.Close()
			} else {
				con.Link.Close()
			}
			return Started{}, err
		}
		s.File = c.values.path
		if file != nil {
			s.File = file.Name()
		}
	}
	a.session++
	c.session, s.Session = a.session, a.session
	if con.Bus != nil {
		var tap func(can.Frame)
		ready := make(chan struct{})
		if c.rights.Requests {
			l := obd.NewCANLink(func(f can.Frame) error { <-ready; return c.mon.Send(f) })
			c.link, tap = l, l.Deliver
		}
		c.mon = a.watch(con.Bus, file, tap, c.session)
		close(ready)
	}
	if c.link != nil {
		c.reader = obd.NewReader(c.link)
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
	c.mon = a.watch(src, nil, nil, c.session)
	a.cur = c
	return Started{Session: c.session, Rights: c.rights}, nil
}

func (a *App) watch(src can.Source, file *os.File, tap func(can.Frame), session int) *monitor.Monitor {
	return monitor.Start(src, file, tap,
		func(b monitor.Batch) { a.emit("batch", b) },
		func(err error) { a.emitEnded(session, err) })
}

func (a *App) emit(name string, data any) {
	if a.ctx != nil { // nil in tests
		runtime.EventsEmit(a.ctx, name, data)
	}
}

func (a *App) emitEnded(session int, err error) {
	e := ended{Session: session}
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
	if c.link != nil {
		c.link.Close()
	}
	if c.mon != nil {
		c.mon.Stop()
	}
	c.values.close()
	if c.mon == nil {
		a.emitEnded(c.session, nil)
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
			c.values.close()
			a.emitEnded(c.session, err)
		}
		a.mu.Unlock()
	}
	return err
}

// Car finds out which car this is and which live values it offers.
func (a *App) Car() (out obd.Car, err error) {
	err = a.ask(func(c *connection) error { out, err = c.reader.Detect(); return err })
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
		now := time.Now()
		for _, r := range out {
			if r.Error == "" && err == nil {
				err = c.values.write(now, r.Name, r.Value, r.Unit)
			}
		}
		return err
	})
	return out, err
}

// Faults reads the fault codes of the engine.
func (a *App) Faults() (out []obd.Fault, err error) {
	err = a.ask(func(c *connection) error { out, err = obd.Faults(c.link); return err })
	return out, err
}

// Identify reads who the engine control unit is.
func (a *App) Identify() (out []obd.Item, err error) {
	err = a.ask(func(c *connection) error { out, err = obd.Identify(c.link); return err })
	return out, err
}

// ChooseRecording lets the user pick a file; it returns "" when cancelled.
func (a *App) ChooseRecording() (string, error) {
	dir, err := recordingsDir()
	if err != nil {
		return "", err
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            "Open a CAN recording",
		DefaultDirectory: dir,
		Filters:          []runtime.FileFilter{{DisplayName: "CAN recordings (*.log)", Pattern: "*.log"}},
	})
}

// ShowRecordings opens the folder with recordings in Explorer.
func (a *App) ShowRecordings() error {
	dir, err := recordingsDir()
	if err != nil {
		return err
	}
	cmd := exec.Command("explorer.exe", dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
