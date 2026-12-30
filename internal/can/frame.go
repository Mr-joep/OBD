// Package can reads CAN frames from adapters, recordings and a simulated car.
package can

import (
	"errors"
	"fmt"
	"time"
)

// Frame is one classic CAN frame.
type Frame struct {
	Time     time.Time
	ID       uint32
	Extended bool // 29-bit ID
	Remote   bool // remote request: has a length but no data
	Len      uint8
	Data     [8]byte
	Overflow bool // the adapter lost frames around this one
	Sent     bool // sent by this program
}

// Bytes returns the data of the frame.
func (f *Frame) Bytes() []byte {
	if f.Remote {
		return nil
	}
	return f.Data[:f.Len]
}

// IDString formats the ID as 3 or 8 hex digits.
func (f *Frame) IDString() string {
	if f.Extended {
		return fmt.Sprintf("%08X", f.ID)
	}
	return fmt.Sprintf("%03X", f.ID)
}

// Source delivers frames.
type Source interface {
	// Read blocks until the next frame. It returns ErrClosed after Close and
	// io.EOF at the end of a recording.
	Read() (Frame, error)
	// Close stops the source and unblocks Read.
	Close() error
}

// Bus is a source that can also send, unless it was opened as listen-only.
type Bus interface {
	Source
	Send(Frame) error
}

// ErrListenOnly is returned by Send on a listen-only connection.
var ErrListenOnly = errors.New("the connection is listen-only")

// ErrNotSent means that no control unit confirmed the previous frame.
var ErrNotSent = errors.New("the car does not respond on the CAN bus; check the wiring and switch on the ignition")

// ErrClosed is returned by Read after Close.
var ErrClosed = errors.New("source closed")
