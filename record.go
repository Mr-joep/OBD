package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"canmon/internal/obd"
)

// recorder saves what a connection receives: live values as .csv and, with a
// CAN adapter, raw traffic as .log. It can start and stop at any moment.
type recorder struct {
	mu     sync.Mutex
	values *valueLog // nil when not recording
	file   string    // what the user is told
	paused bool
	car    tag // which car this is, as far as known
}

// recordingName is how the time makes the name of a recording.
const recordingName = "2006-01-02 15.04.05.000"

var errNotRecording = errors.New("there is no recording")

// write saves readings that were measured at the same moment.
func (r *recorder) write(t time.Time, readings []obd.Reading) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.values == nil || r.paused {
		return nil
	}
	for _, x := range readings {
		if x.Error != "" {
			continue
		}
		if err := r.values.write(t, x.Name, x.Value, x.Unit); err != nil {
			return err
		}
	}
	return nil
}

// finish completes the values file and returns the name of the recording, or
// "" if there is none or nothing came in.
func (r *recorder) finish() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.values == nil {
		return ""
	}
	r.values.close()
	file := r.file
	if file == r.values.path && r.values.lines == 0 {
		os.Remove(file) // our own file with only a heading
		file = ""
	}
	r.values, r.file, r.paused = nil, "", false
	return file
}

func (a *App) connected() (*connection, error) {
	if a.cur == nil || a.cur.rec == nil {
		return nil, errors.New("not connected")
	}
	return a.cur, nil
}

// StartRecording begins a new file and returns its name.
func (a *App) StartRecording() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.connected()
	if err != nil {
		return "", err
	}
	c.rec.mu.Lock()
	defer c.rec.mu.Unlock()
	if c.rec.values != nil {
		return "", errors.New("already recording")
	}
	dir, err := a.recordingsDir()
	if err != nil {
		return "", err
	}
	name := time.Now().Format(recordingName)
	v := &valueLog{path: filepath.Join(dir, name+".csv")}
	file := v.path
	if c.mon == nil {
		err = v.open() // the only file, so report a problem right away
	} else {
		var f *os.File
		if f, err = create(dir, name+".log"); err == nil {
			file = f.Name()
			err = c.mon.Save(f)
		}
	}
	if err != nil {
		return "", err
	}
	c.rec.values, c.rec.file, c.rec.paused = v, file, false
	return file, nil
}

// PauseRecording leaves things out of the file until it is called with false.
func (a *App) PauseRecording(on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.connected()
	if err != nil {
		return err
	}
	c.rec.mu.Lock()
	defer c.rec.mu.Unlock()
	if c.rec.values == nil {
		return errNotRecording
	}
	c.rec.paused = on
	if c.mon != nil {
		c.mon.Pause(on)
	}
	return nil
}

// StopRecording completes the file; the connection stays. It returns the name
// of the file, or "" if nothing came in.
func (a *App) StopRecording() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.connected()
	if err != nil {
		return "", err
	}
	if c.mon != nil {
		err = c.mon.Save(nil)
	}
	return a.finish(c.rec), err
}
