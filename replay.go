package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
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

// OpenValues reads a recording of live values. The window does the rest.
func (a *App) OpenValues(path string) ([]*series, error) { return readValues(path) }

// readValues reads a file made by valueLog: a table with a column for each value,
// or the older layout with a line for each value. A recording that was cut off
// by a crash also has that layout.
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
	long := strings.Join(head, ",") == "time,name,value,unit"
	if err != nil || len(head) < 2 || head[0] != "time" {
		return nil, errors.New("this is not a CSV file with live values from this app")
	}
	var out []*series
	byName := map[string]*series{}
	add := func(t time.Time, name, unit, value string) error {
		v, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return err
		}
		s := byName[name]
		if s == nil {
			s = &series{Name: name, Unit: unit}
			byName[name] = s
			out = append(out, s)
		}
		ms := t.UnixMilli()
		if n := len(s.Times); n > 0 && ms < s.Times[n-1] {
			ms = s.Times[n-1] // the clock was set back during the recording
		}
		s.Times, s.Values = append(s.Times, ms), append(s.Values, v)
		return nil
	}
	for {
		x, err := r.Read()
		if err == io.EOF {
			break
		}
		line, _ := r.FieldPos(0)
		if err != nil {
			return nil, fmt.Errorf("line %d cannot be read: %w", line, err)
		}
		if len(x) != len(head) {
			return nil, fmt.Errorf("line %d is not complete", line)
		}
		t, err := time.ParseInLocation(valueTime, x[0], time.Local)
		if err == nil && long {
			err = add(t, x[1], x[3], x[2])
		}
		for i := 1; i < len(x) && err == nil && !long; i++ {
			if x[i] != "" { // not read in this round
				name, unit := splitHeading(head[i])
				err = add(t, name, unit, x[i])
			}
		}
		if err != nil {
			return nil, fmt.Errorf("line %d cannot be read: %w", line, err)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("this recording has no values in it")
	}
	return out, nil
}
