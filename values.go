package main

import (
	"encoding/csv"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"canmon/internal/can"
)

// valueTime is how a time is written in a recording of live values.
const valueTime = "2006-01-02 15:04:05.000"

// sameRow is how far apart values in one row can be.
const sameRow = 2 * time.Second

// valueLog saves live values as CSV. The file is created at the first
// value, or by open. While recording, every value gets its own line, so a crash
// loses nothing. Only at the end is it known which values there are; close then
// makes it a table with a column for each value.
// A nil valueLog saves nothing.
type valueLog struct {
	path   string
	mu     sync.Mutex
	file   *os.File
	closed bool
	lines  int
	names  []string // the columns, in the order in which they came in
	units  []string
}

func (l *valueLog) write(t time.Time, name string, v float64, unit string) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return can.ErrClosed
	}
	if err := l.open(); err != nil {
		return err
	}
	l.lines++
	if !slices.Contains(l.names, name) {
		l.names, l.units = append(l.names, name), append(l.units, unit)
	}
	return csv.NewWriter(l.file).WriteAll([][]string{{t.Format(valueTime), name, number(v), unit}})
}

// number writes a value without what calculating adds to it: 47.9 becomes
// 47.900000000000006 in a computer. The limits are far finer than any sensor.
func number(v float64) string {
	v, _ = strconv.ParseFloat(strconv.FormatFloat(v, 'f', 10, 64), 64)
	v, _ = strconv.ParseFloat(strconv.FormatFloat(v, 'g', 12, 64), 64)
	return strconv.FormatFloat(v+0, 'f', -1, 64) // + 0 makes 0 of -0
}

// open creates the file if needed.
func (l *valueLog) open() error {
	if l.file != nil {
		return nil
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.file = f
	// The mark at the start makes Excel read the unit signs correctly.
	_, err = f.WriteString("\ufefftime,name,value,unit\n")
	return err
}

func (l *valueLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	if l.file == nil {
		return
	}
	if l.file.Close() == nil && l.lines > 0 {
		l.toTable() // if this fails, the file stays as it was; it can still be opened
	}
}

// toTable replaces the file by one with a column for each value.
func (l *valueLog) toTable() error {
	in, err := os.Open(l.path)
	if err != nil {
		return err
	}
	defer in.Close()
	temp := l.path + ".new"
	out, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err = errors.Join(l.writeTable(in, out), out.Close(), in.Close()); err == nil {
		err = os.Rename(temp, l.path)
	}
	if err != nil {
		os.Remove(temp)
	}
	return err
}

func (l *valueLog) writeTable(in io.Reader, out io.Writer) error {
	head, column := []string{"time"}, map[string]int{}
	for i, name := range l.names {
		column[name] = i + 1
		head = append(head, heading(name, l.units[i]))
	}
	if _, err := io.WriteString(out, "\ufeff"); err != nil {
		return err
	}
	w := csv.NewWriter(out)
	w.Write(head) // Flush and Error below tell about problems
	r := csv.NewReader(in)
	if _, err := r.Read(); err != nil {
		return err
	}
	row := make([]string, len(head))
	var begin time.Time
	for {
		x, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		t, err := time.ParseInLocation(valueTime, x[0], time.Local)
		if err != nil {
			return err
		}
		i := column[x[1]]
		// The groups of values of one round share a row.
		if row[0] == "" || row[i] != "" || t.Before(begin) || t.Sub(begin) > sameRow {
			if row[0] != "" {
				w.Write(row)
			}
			clear(row)
			row[0], begin = x[0], t
		}
		row[i] = x[2]
	}
	w.Write(row)
	w.Flush()
	return w.Error()
}

// heading is the title of a column. Square brackets, because names can end in
// "(not confirmed)".
func heading(name, unit string) string {
	if unit == "" {
		return name
	}
	return name + " [" + unit + "]"
}

// splitHeading is the reverse of heading.
func splitHeading(s string) (name, unit string) {
	if i := strings.LastIndex(s, " ["); i > 0 && strings.HasSuffix(s, "]") {
		return s[:i], s[i+2 : len(s)-1]
	}
	return s, ""
}
