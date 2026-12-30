package main

import (
	"encoding/csv"
	"os"
	"strconv"
	"sync"
	"time"

	"canmon/internal/can"
)

// valueLog saves live values as CSV. The file is created at the first
// value, or by open.
// A nil valueLog saves nothing.
type valueLog struct {
	path   string
	mu     sync.Mutex
	file   *os.File
	closed bool
	lines  int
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
	return csv.NewWriter(l.file).WriteAll([][]string{{t.Format("2006-01-02 15:04:05.000"), name, strconv.FormatFloat(v, 'f', -1, 64), unit}})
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
	l.closed = true
	if l.file != nil {
		l.file.Close()
	}
}
