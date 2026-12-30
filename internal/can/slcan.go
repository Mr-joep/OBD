package can

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync/atomic"
	"time"
)

var slcanSpeed = map[int]string{100000: "S3", 125000: "S4", 250000: "S5", 500000: "S6", 1000000: "S8"}

// maxLine is longer than any slcan line, so a longer one is noise.
const maxLine = 256

type slcanSource struct {
	port       io.ReadWriteCloser
	buf        []byte // received, not yet parsed
	closed     atomic.Bool
	listenOnly bool
}

// NewSLCAN starts an adapter with slcan firmware. The port must return from
// Read regularly, with no data if there is none.
//
// M1 asks for listen-only mode, but CANable 2.0 slcan firmware switches back
// to normal mode when the channel opens. The adapter may therefore acknowledge
// frames, and with a wrong bit rate it can disturb the bus.
func NewSLCAN(port io.ReadWriteCloser, bitrate int, listenOnly bool) (Bus, error) {
	speed, ok := slcanSpeed[bitrate]
	if !ok {
		port.Close()
		return nil, fmt.Errorf("bit rate %d is not supported", bitrate)
	}
	mode := "M0"
	if listenOnly {
		mode = "M1"
	}
	for _, c := range []string{"C", speed, mode, "O"} {
		if _, err := port.Write([]byte(c + "\r")); err != nil {
			port.Close()
			return nil, fmt.Errorf("starting the adapter: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return &slcanSource{port: port, listenOnly: listenOnly}, nil
}

func (s *slcanSource) Read() (Frame, error) {
	chunk := make([]byte, 4096)
	for {
		for {
			i := bytes.IndexAny(s.buf, "\r\a")
			if i < 0 {
				break
			}
			line := s.buf[:i]
			s.buf = s.buf[i+1:]
			if f, ok := parseSLCAN(line); ok {
				f.Time = time.Now()
				return f, nil
			}
		}
		if len(s.buf) > maxLine {
			s.buf = nil
		}
		n, err := s.port.Read(chunk)
		if s.closed.Load() {
			return Frame{}, ErrClosed
		}
		if err != nil {
			return Frame{}, fmt.Errorf("reading the adapter (unplugged?): %w", err)
		}
		s.buf = append(s.buf, chunk[:n]...)
	}
}

func (s *slcanSource) Send(f Frame) error {
	if s.listenOnly {
		return ErrListenOnly
	}
	if s.closed.Load() {
		return ErrClosed
	}
	kind := "t"
	if f.Extended {
		kind = "T"
	}
	if f.Remote {
		return errors.New("sending remote requests is not supported")
	}
	_, err := fmt.Fprintf(s.port, "%s%s%d%X\r", kind, f.IDString(), f.Len, f.Bytes())
	return err
}

func (s *slcanSource) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	s.port.Write([]byte("C\r"))
	return s.port.Close()
}

// parseSLCAN parses a received frame. Command replies and damaged lines are
// reported as not ok.
func parseSLCAN(b []byte) (f Frame, ok bool) {
	if len(b) == 0 {
		return f, false
	}
	idLen := 3
	switch b[0] {
	case 't':
	case 'r':
		f.Remote = true
	case 'T':
		idLen, f.Extended = 8, true
	case 'R':
		idLen, f.Extended, f.Remote = 8, true, true
	default:
		return f, false
	}
	b = b[1:]
	if len(b) < idLen+1 {
		return f, false
	}
	id, err := strconv.ParseUint(string(b[:idLen]), 16, 32)
	if err != nil || !validID(uint32(id), f.Extended) || b[idLen] < '0' || b[idLen] > '8' {
		return f, false
	}
	f.ID, f.Len = uint32(id), b[idLen]-'0'
	b = b[idLen+1:]
	if f.Remote {
		return f, true
	}
	// Some firmware adds a 4 digit timestamp after the data.
	n := int(f.Len) * 2
	if len(b) != n && len(b) != n+4 {
		return f, false
	}
	if _, err := hex.Decode(f.Data[:], b[:n]); err != nil {
		return f, false
	}
	return f, true
}
