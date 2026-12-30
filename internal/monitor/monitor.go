// Package monitor moves frames from a source to the screen and to a file.
package monitor

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"canmon/internal/can"
)

const (
	batchEvery = 50 * time.Millisecond
	flushEvery = time.Second
	// maxBatch limits what the screen gets per batch. The file gets everything.
	maxBatch = 2000
)

// Row is a frame prepared for the screen.
type Row struct {
	Time   float64 `json:"t"` // milliseconds since 1970
	ID     string  `json:"id"`
	Remote bool    `json:"rtr"`
	Len    uint8   `json:"len"`
	Data   string  `json:"data"` // hex
	Sent   bool    `json:"sent"`
}

// Batch is a group of frames for the screen.
type Batch struct {
	Rows      []Row `json:"rows"`
	Total     int   `json:"total"`     // frames received since the start
	NotShown  int   `json:"notShown"`  // left out of Rows since the start
	Overflows int   `json:"overflows"` // times the adapter reported lost frames
}

// Monitor is a running session.
type Monitor struct {
	src  can.Source
	tap  func(can.Frame)
	done chan struct{}

	fileMu sync.Mutex
	file   *lockedWriter // nil when nothing is saved
	paused bool
	ended  bool

	mu   sync.Mutex
	next Batch
}

// Start reads src until it ends or Stop is called. If file is not nil, all
// frames are saved to it. tap, if not nil, gets every received frame and must
// not block. onEnd is called once, after everything is stored.
func Start(src can.Source, file *os.File, tap func(can.Frame), onBatch func(Batch), onEnd func(error)) *Monitor {
	m := &Monitor{src: src, tap: tap, done: make(chan struct{}), next: Batch{Rows: []Row{}}}
	if file != nil {
		m.file = newLockedWriter(file)
	}
	stopTicker := make(chan struct{})
	tickerDone := make(chan struct{})
	go func() {
		defer close(tickerDone)
		t := time.NewTicker(batchEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				m.send(onBatch)
			case <-stopTicker:
				m.send(onBatch)
				return
			}
		}
	}()
	go func() {
		err := m.run()
		src.Close()
		close(stopTicker)
		<-tickerDone
		onEnd(err)
		close(m.done)
	}()
	return m
}

// Stop ends the session and waits until the file is complete.
func (m *Monitor) Stop() {
	m.src.Close()
	<-m.done
}

// Save saves all frames from now on to file, instead of to the previous one.
// With nil it only completes the previous file.
func (m *Monitor) Save(file *os.File) error {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	if m.ended && file != nil {
		file.Close()
		return can.ErrClosed
	}
	var err error
	if m.file != nil {
		if err = m.file.close(); err != nil {
			err = fmt.Errorf("saving: %w", err)
		}
	}
	m.file, m.paused = nil, false
	if file != nil {
		m.file = newLockedWriter(file)
	}
	return err
}

// Pause leaves frames out of the file until it is called with false.
func (m *Monitor) Pause(on bool) {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	m.paused = on
}

func (m *Monitor) send(onBatch func(Batch)) {
	m.mu.Lock()
	b := m.next
	m.next.Rows = []Row{}
	m.mu.Unlock()
	if len(b.Rows) > 0 {
		onBatch(b)
	}
}

func (m *Monitor) add(f *can.Frame) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next.Total++
	if f.Overflow {
		m.next.Overflows++
	}
	if len(m.next.Rows) >= maxBatch {
		m.next.NotShown++
		return
	}
	m.next.Rows = append(m.next.Rows, Row{float64(f.Time.UnixMicro()) / 1000, f.IDString(), f.Remote, f.Len, fmt.Sprintf("%X", f.Bytes()), f.Sent})
}

// Send sends a frame and records it like a received one.
func (m *Monitor) Send(f can.Frame) error {
	bus, ok := m.src.(can.Bus)
	if !ok {
		return can.ErrListenOnly
	}
	f.Time, f.Sent = time.Now(), true
	if err := bus.Send(f); err != nil {
		return err
	}
	return m.record(&f)
}

func (m *Monitor) run() error {
	err := m.read()
	if werr := m.Save(nil); err == nil {
		err = werr
	}
	m.fileMu.Lock()
	m.ended = true
	m.fileMu.Unlock()
	return err
}

func (m *Monitor) read() error {
	for {
		f, err := m.src.Read()
		if errors.Is(err, can.ErrClosed) || err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := m.record(&f); err != nil {
			return err
		}
		if m.tap != nil {
			m.tap(f)
		}
	}
}

func (m *Monitor) record(f *can.Frame) error {
	if err := m.save(f); err != nil {
		return fmt.Errorf("saving: %w", err)
	}
	m.add(f)
	return nil
}

func (m *Monitor) save(f *can.Frame) error {
	m.fileMu.Lock()
	defer m.fileMu.Unlock()
	if m.file == nil || m.paused {
		return nil
	}
	return m.file.write(can.FormatLog(f))
}

// lockedWriter buffers and flushes every second, also when the bus goes quiet,
// so a crash loses at most the last second.
type lockedWriter struct {
	mu   sync.Mutex
	file *os.File
	buf  *bufio.Writer
	shut bool
	stop chan struct{}
	done chan struct{}
}

func newLockedWriter(f *os.File) *lockedWriter {
	w := &lockedWriter{file: f, buf: bufio.NewWriterSize(f, 64<<10), stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		t := time.NewTicker(flushEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				w.mu.Lock()
				w.buf.Flush() // an error is kept and returned by the next write
				w.mu.Unlock()
			case <-w.stop:
				return
			}
		}
	}()
	return w
}

func (w *lockedWriter) write(s string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.shut {
		return can.ErrClosed
	}
	_, err := w.buf.WriteString(s)
	return err
}

func (w *lockedWriter) close() error {
	close(w.stop)
	<-w.done
	w.mu.Lock()
	defer w.mu.Unlock()
	w.shut = true
	err := w.buf.Flush()
	if cerr := w.file.Close(); err == nil {
		err = cerr
	}
	return err
}
