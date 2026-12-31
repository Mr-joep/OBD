package main

import (
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// series holds everything that was saved of one live value, oldest first.
type series struct {
	Name   string    `json:"name"`
	Unit   string    `json:"unit"`
	Times  []int64   `json:"t"` // ms
	Values []float64 `json:"v"`
}

// Recording is a file in the folder for recordings.
type Recording struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Renamed bool   `json:"renamed"` // the name does not tell the time
	Raw     bool   `json:"raw"`     // raw traffic instead of live values
	Size    int64  `json:"size"`
	Time    int64  `json:"time"` // when it began, in ms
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
	out := []Recording{}
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name()))
		if f.IsDir() || (ext != ".csv" && ext != ".log") {
			continue
		}
		info, err := f.Info()
		if err != nil {
			continue // removed in the meantime
		}
		r := Recording{Path: filepath.Join(dir, f.Name()), Name: f.Name(), Raw: ext == ".log", Size: info.Size(), Time: info.ModTime().UnixMilli()}
		if t, err := time.ParseInLocation(recordingName, f.Name()[:len(f.Name())-len(ext)], time.Local); err == nil {
			r.Time = t.UnixMilli()
		} else {
			r.Renamed = true
		}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b Recording) int { return cmp.Compare(b.Time, a.Time) })
	return out, nil
}

// OpenValues reads a recording of live values. The window does the rest.
func (a *App) OpenValues(path string) ([]*series, error) { return readValues(path) }

// readValues reads a file made by valueLog.
func readValues(path string) ([]*series, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err == nil && len(head) > 0 {
		head[0] = strings.TrimPrefix(head[0], "\ufeff")
	}
	if err != nil || strings.Join(head, ",") != "time,name,value,unit" {
		return nil, errors.New("this is not a CSV file with live values from this app")
	}
	var out []*series
	byName := map[string]*series{}
	for {
		x, err := r.Read()
		if err == io.EOF {
			break
		}
		line, _ := r.FieldPos(0)
		if err != nil {
			return nil, fmt.Errorf("line %d cannot be read: %w", line, err)
		}
		if len(x) != 4 {
			return nil, fmt.Errorf("line %d is not complete", line)
		}
		t, e1 := time.ParseInLocation("2006-01-02 15:04:05.000", x[0], time.Local)
		v, e2 := strconv.ParseFloat(x[2], 64)
		if err := errors.Join(e1, e2); err != nil {
			return nil, fmt.Errorf("line %d cannot be read: %w", line, err)
		}
		s := byName[x[1]]
		if s == nil {
			s = &series{Name: x[1], Unit: x[3]}
			byName[x[1]] = s
			out = append(out, s)
		}
		ms := t.UnixMilli()
		if n := len(s.Times); n > 0 && ms < s.Times[n-1] {
			ms = s.Times[n-1] // the clock was set back during the recording
		}
		s.Times, s.Values = append(s.Times, ms), append(s.Values, v)
	}
	if len(out) == 0 {
		return nil, errors.New("this recording has no values in it")
	}
	return out, nil
}
