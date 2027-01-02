package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"canmon/internal/can"
	"canmon/internal/obd"
)

// Recording is a file in the folder for recordings.
type Recording struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Renamed bool   `json:"renamed"` // the name does not tell the time
	Raw     bool   `json:"raw"`     // raw traffic instead of live values
	Size    int64  `json:"size"`
	Time    int64  `json:"time"`    // when it began, in ms
	Seconds int64  `json:"seconds"` // how long it is; -1 if unknown
	Car     string `json:"car"`     // ID in the Garage, or ""
	CarName string `json:"carName"`
}

// tag tells which car a recording is from. It has no VIN.
type tag struct {
	Car  string `json:"car,omitempty"` // ID in the Garage
	Name string `json:"name,omitempty"`
}

// tagFile is in the folder for recordings, so it moves along with them.
const tagFile = "cars.json"

func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

func readTags(dir string) map[string]tag {
	out := map[string]tag{}
	if b, err := os.ReadFile(filepath.Join(dir, tagFile)); err == nil {
		json.Unmarshal(b, &out) // damaged: start again
	}
	if out == nil {
		out = map[string]tag{}
	}
	return out
}

// changeTags changes the file with the cars.
func (a *App) changeTags(dir string, do func(map[string]tag)) error {
	a.tagMu.Lock()
	defer a.tagMu.Unlock()
	tags := readTags(dir)
	do(tags)
	b, err := json.MarshalIndent(tags, "", " ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, tagFile)
	if err := os.WriteFile(path+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// belongsTo tells from which car the recording is.
func (r *recorder) belongsTo(id string, c obd.Car) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.car = tag{id, strings.TrimSpace(c.Maker + " " + c.Model)}
}

// finish completes a recording and writes down which car it was.
func (a *App) finish(r *recorder) string {
	file := r.finish()
	r.mu.Lock()
	t := r.car
	r.mu.Unlock()
	if file != "" && t != (tag{}) {
		a.changeTags(filepath.Dir(file), func(m map[string]tag) { m[stem(filepath.Base(file))] = t }) // only extra information
	}
	return file
}

func isRecording(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".csv" || ext == ".log"
}

// Recordings lists the recordings, the newest first.
func (a *App) Recordings() ([]Recording, error) {
	dir, err := a.recordingsDir()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	a.tagMu.Lock()
	tags := readTags(dir)
	a.tagMu.Unlock()
	names := map[string]string{}
	for _, c := range a.theAccount().Status("", false).Cars {
		names[c.ID] = c.Name
	}
	out := []Recording{}
	for _, f := range files {
		if f.IsDir() || !isRecording(f.Name()) {
			continue
		}
		info, err := f.Info()
		if err != nil {
			continue // removed in the meantime
		}
		r := Recording{Path: filepath.Join(dir, f.Name()), Name: f.Name(), Raw: strings.EqualFold(filepath.Ext(f.Name()), ".log"), Size: info.Size(), Time: info.ModTime().UnixMilli(), Seconds: -1}
		first, last := span(r.Path, r.Raw)
		if !first.IsZero() && !last.IsZero() {
			r.Seconds = max(0, int64(last.Sub(first).Round(time.Second)/time.Second))
		}
		if t, err := time.ParseInLocation(recordingName, stem(f.Name()), time.Local); err == nil {
			r.Time = t.UnixMilli()
		} else {
			r.Renamed = true
			if !first.IsZero() {
				r.Time = first.UnixMilli()
			}
		}
		if t, ok := tags[stem(f.Name())]; ok {
			r.CarName = t.Name
			if n, ok := names[t.Car]; ok {
				r.Car, r.CarName = t.Car, n
			}
		}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b Recording) int { return cmp.Compare(b.Time, a.Time) })
	return out, nil
}

// span reads the time of the first and the last line, without reading what is
// between them.
func span(path string, raw bool) (first, last time.Time) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	when := func(line string) time.Time {
		line = strings.TrimSpace(line)
		if raw {
			if x, err := can.ParseLog(line); err == nil {
				return x.Time
			}
			return time.Time{}
		}
		t, err := time.ParseInLocation(valueTime, strings.SplitN(line, ",", 2)[0], time.Local)
		if err != nil {
			return time.Time{}
		}
		return t
	}
	const part = 65536 // the heading has all values in it, so it can be long
	s := bufio.NewScanner(io.LimitReader(f, part))
	for first.IsZero() && s.Scan() {
		first = when(s.Text())
	}
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return
	}
	b := make([]byte, min(size, part))
	if _, err := f.ReadAt(b, size-int64(len(b))); err != nil && err != io.EOF {
		return
	}
	lines := strings.Split(string(b), "\n")
	for i := len(lines) - 1; i >= 0 && last.IsZero(); i-- {
		last = when(lines[i])
	}
	return
}

// recordingFile returns the path of a recording that may be changed. It only
// takes a name, so nothing outside the folder can be reached.
func (a *App) recordingFile(name string) (string, error) {
	if name != filepath.Base(name) || !isRecording(name) || strings.ContainsAny(name, `/\:`) {
		return "", errors.New("this is not a recording")
	}
	dir, err := a.recordingsDir()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != nil && a.cur.rec != nil {
		a.cur.rec.mu.Lock()
		busy := a.cur.rec.values != nil && stem(filepath.Base(a.cur.rec.file)) == stem(name)
		a.cur.rec.mu.Unlock()
		if busy {
			return "", errors.New("this recording is still running")
		}
	}
	path := filepath.Join(dir, name)
	if s, err := os.Lstat(path); err != nil || !s.Mode().IsRegular() {
		return "", errors.New("this recording does not exist any more")
	}
	return path, nil
}

// RenameRecording changes the name; the end (.csv or .log) stays.
func (a *App) RenameRecording(name, to string) error {
	path, err := a.recordingFile(name)
	if err != nil {
		return err
	}
	to = strings.TrimSpace(to)
	if to == "" || len([]rune(to)) > 120 || strings.ContainsAny(to, `<>:"/\|?*`) || strings.HasSuffix(to, ".") || strings.IndexFunc(to, func(r rune) bool { return r < 32 }) >= 0 || !filepath.IsLocal(to) {
		return errors.New(`this name is not possible; leave out < > : " / \ | ? *`)
	}
	target := filepath.Join(filepath.Dir(path), to+filepath.Ext(name))
	if strings.EqualFold(target, path) && target == path {
		return nil
	}
	if _, err := os.Lstat(target); err == nil && !strings.EqualFold(target, path) {
		return errors.New("there is already a recording with this name")
	}
	if err := os.Rename(path, target); err != nil {
		return err
	}
	return a.changeTags(filepath.Dir(path), func(m map[string]tag) {
		if t, ok := m[stem(name)]; ok {
			m[to] = t
		}
	})
}

// SetRecordingCar tells from which car of the Garage a recording is; "" is
// unknown.
func (a *App) SetRecordingCar(name, car string) error {
	path, err := a.recordingFile(name)
	if err != nil {
		return err
	}
	t := tag{}
	if car != "" {
		p, err := a.theAccount().Page(car)
		if err != nil {
			return err
		}
		t = tag{car, p.Name}
	}
	return a.changeTags(filepath.Dir(path), func(m map[string]tag) {
		if delete(m, stem(name)); t != (tag{}) {
			m[stem(name)] = t
		}
	})
}

// DeleteRecording moves a recording to the recycle bin.
func (a *App) DeleteRecording(name string) error {
	path, err := a.recordingFile(name)
	if err != nil {
		return err
	}
	return recycle(path)
}

var shFileOperation = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// recycle moves a file to the recycle bin. Tests replace it.
var recycle = func(path string) error {
	from, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // the list of files ends with an empty one
	op := struct {
		window       uintptr
		what         uint32
		from, to     *uint16
		flags        uint16
		cancelled    int32
		names, title uintptr
	}{what: 3, from: &from[0], flags: 0x40 | 0x10 | 0x4 | 0x400} // delete; to the bin, without questions or windows
	if code, _, _ := shFileOperation.Call(uintptr(unsafe.Pointer(&op))); code != 0 || op.cancelled != 0 {
		return errors.New("this recording could not be moved to the recycle bin; is it open in another program?")
	}
	return nil
}
