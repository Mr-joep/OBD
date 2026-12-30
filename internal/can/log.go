package can

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FormatLog formats a frame as a candump log line, which can-utils and
// SavvyCAN can read as well.
func FormatLog(f *Frame) string {
	body := fmt.Sprintf("%X", f.Bytes())
	if f.Remote {
		body = fmt.Sprintf("R%d", f.Len)
	}
	if f.Sent {
		body += " T" // the same mark that candump uses
	}
	return fmt.Sprintf("(%d.%06d) can0 %s#%s\n", f.Time.Unix(), f.Time.Nanosecond()/1000, f.IDString(), body)
}

// ParseLog parses a candump log line.
func ParseLog(line string) (Frame, error) {
	var f Frame
	bad := fmt.Errorf("not a CAN log line: %.60q", line)
	parts := strings.Fields(line)
	if len(parts) < 3 || !strings.HasPrefix(parts[0], "(") || !strings.HasSuffix(parts[0], ")") {
		return f, bad
	}
	secs, frac, ok := strings.Cut(parts[0][1:len(parts[0])-1], ".")
	s, err1 := strconv.ParseInt(secs, 10, 64)
	us, err2 := strconv.ParseUint(frac, 10, 32)
	if !ok || err1 != nil || err2 != nil || len(frac) != 6 {
		return f, bad
	}
	f.Time = time.Unix(s, int64(us)*1000)
	f.Sent = len(parts) > 3 && parts[3] == "T"
	id, body, ok := strings.Cut(parts[2], "#")
	if !ok || (len(id) != 3 && len(id) != 8) {
		return f, bad
	}
	if strings.HasPrefix(body, "#") {
		return f, fmt.Errorf("CAN FD frames are not supported yet: %.60q", line)
	}
	v, err := strconv.ParseUint(id, 16, 32)
	if err != nil {
		return f, bad
	}
	f.ID, f.Extended = uint32(v), len(id) == 8
	if !validID(f.ID, f.Extended) {
		return f, bad
	}
	if strings.HasPrefix(body, "R") {
		f.Remote = true
		if body != "R" {
			n, err := strconv.ParseUint(body[1:], 10, 8)
			if err != nil || n > 8 {
				return f, bad
			}
			f.Len = uint8(n)
		}
		return f, nil
	}
	b, err := hex.DecodeString(body)
	if err != nil || len(b) > 8 {
		return f, bad
	}
	f.Len = uint8(copy(f.Data[:], b))
	return f, nil
}

func validID(id uint32, extended bool) bool {
	if extended {
		return id <= 0x1FFFFFFF
	}
	return id <= 0x7FF
}

// fileSource plays a recording on screen.
type fileSource struct {
	file  *os.File
	scan  *bufio.Scanner
	speed float64
	line  int
	begin time.Time // wall clock at the first frame
	first time.Time // timestamp of the first frame
	done  chan struct{}
	once  sync.Once
}

// OpenLog plays a recording at the given speed; 1 is the original speed.
func OpenLog(path string, speed float64) (Source, error) {
	if !(speed > 0) {
		return nil, fmt.Errorf("invalid playback speed %v", speed)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return &fileSource{file: f, scan: bufio.NewScanner(f), speed: speed, done: make(chan struct{})}, nil
}

func (s *fileSource) Read() (Frame, error) {
	for s.scan.Scan() {
		s.line++
		text := strings.TrimSpace(s.scan.Text())
		if text == "" {
			continue
		}
		f, err := ParseLog(text)
		if err != nil {
			return f, fmt.Errorf("line %d: %w", s.line, err)
		}
		if s.begin.IsZero() {
			s.begin, s.first = time.Now(), f.Time
		}
		due := time.Duration(float64(f.Time.Sub(s.first)) / s.speed)
		select {
		case <-s.done:
			return Frame{}, ErrClosed
		case <-time.After(due - time.Since(s.begin)):
			return f, nil
		}
	}
	select {
	case <-s.done:
		return Frame{}, ErrClosed
	default:
	}
	if err := s.scan.Err(); err != nil {
		return Frame{}, err
	}
	return Frame{}, io.EOF
}

func (s *fileSource) Close() error {
	var err error
	s.once.Do(func() { close(s.done); err = s.file.Close() })
	return err
}
