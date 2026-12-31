package obd

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"canmon/internal/can"
)

const (
	padding = 0x55
)

// defaultEngine is used as long as no control unit has answered.
var defaultEngine = Unit{0x7E0, 0x7E8, false}

// CANLink talks to control units through a CAN adapter (ISO 15765-2).
type CANLink struct {
	send    func(can.Frame) error
	timeout time.Duration
	mu      sync.Mutex // one request at a time
	units   []Unit     // empty until they are found
	frames  chan can.Frame
	done    chan struct{}
	once    sync.Once
	expect  atomic.Uint64 // reply ID of the control unit that is asked
}

// NewCANLink sends with send. Received frames must be passed to Deliver.
func NewCANLink(send func(can.Frame) error) *CANLink {
	return &CANLink{send: send, timeout: waits.Reply, frames: make(chan can.Frame, 1024), done: make(chan struct{})}
}

// Deliver takes a received frame. It never blocks.
func (l *CANLink) Deliver(f can.Frame) {
	if _, ok := unitOf(f.ID, f.Extended); !ok && l.expect.Load() != replyKey(f.ID, f.Extended) || f.Remote || f.Len == 0 {
		return
	}
	select {
	case l.frames <- f:
	default: // a gap is detected by the sequence numbers
	}
}

func replyKey(id uint32, extended bool) uint64 {
	if extended {
		return 1<<32 | uint64(id)
	}
	return uint64(id)
}

// Present returns the control units that react to "is anyone there?".
func (l *CANLink) Present(units []Unit) ([]Unit, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Unit
	for _, u := range units {
		l.expect.Store(replyKey(u.Reply, u.Extended))
		l.drop()
		if err := l.transmit(u.Request, u.Extended, 2, 0x3E, 0x00); err != nil {
			return nil, err
		}
		_, err := l.from(u, time.Now().Add(waits.Present))
		if err == nil {
			out = append(out, u)
		} else if err != ErrNoAnswer {
			return nil, err
		}
	}
	return out, nil
}

func (l *CANLink) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *CANLink) transmit(id uint32, extended bool, b ...byte) error {
	f := can.Frame{ID: id, Extended: extended, Len: 8}
	for i := range f.Data {
		f.Data[i] = padding
	}
	copy(f.Data[:], b)
	return l.send(f)
}

func (l *CANLink) receive(wait time.Duration) (can.Frame, error) {
	select {
	case f := <-l.frames:
		return f, nil
	case <-l.done:
		return can.Frame{}, can.ErrClosed
	case <-time.After(wait):
		return can.Frame{}, ErrNoAnswer
	}
}

func (l *CANLink) drop() { // late replies to an earlier request
	for len(l.frames) > 0 {
		<-l.frames
	}
}

// find asks everyone which standard values they have, first with 11-bit and
// then with 29-bit IDs.
func (l *CANLink) find() error {
	for _, extended := range []bool{false, true} {
		l.drop()
		if err := l.transmit(everyone[extended], extended, 2, 0x01, 0x00); err != nil {
			return err
		}
		var fs []found
		for end := time.Now().Add(waits.Find); ; {
			f, err := l.receive(time.Until(end))
			if err == ErrNoAnswer {
				break
			}
			if err != nil {
				return err
			}
			b := f.Bytes()
			u, _ := unitOf(f.ID, f.Extended)
			if n := int(b[0]); n > 0 && n < len(b) {
				if x, ok := newFound(u, b[1:1+n]); ok {
					fs = append(fs, x)
				}
			}
		}
		if len(fs) > 0 {
			l.units = engineFirst(fs)
			// Some cars only react to questions for everyone.
			l.drop()
			e := l.units[0]
			if err := l.transmit(e.Request, extended, 2, 0x01, 0x00); err != nil {
				return err
			}
			if _, err := l.from(e, time.Now().Add(waits.Find)); err == ErrNoAnswer {
				for i := range l.units {
					l.units[i] = l.units[i].broadcast()
				}
			} else if err != nil {
				return err
			}
			return nil
		}
	}
	return ErrNoAnswer
}

func (l *CANLink) Units() ([]Unit, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.units) == 0 {
		if err := l.find(); err != nil {
			return nil, err
		}
	}
	return l.units, nil
}

func (l *CANLink) Request(req []byte) ([]byte, error) { return l.RequestTo(Unit{}, req, 0) }

func (l *CANLink) RequestTo(u Unit, req []byte, _ int) ([]byte, error) {
	if !Allowed(req) {
		return nil, ErrNotAllowed
	}
	return l.exchange(u, req)
}

// ScanTo is RequestTo with the longer list of the scan.
func (l *CANLink) ScanTo(u Unit, req []byte) ([]byte, error) {
	if !AllowedInScan(req) {
		return nil, ErrNotAllowed
	}
	return l.exchange(u, req)
}

func (l *CANLink) Network() Network {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := Network{Protocol: 6}
	if len(l.units) > 0 {
		n.Extended = l.units[0].Extended
		n.BroadcastOnly = l.units[0].isBroadcast()
	}
	if n.Extended {
		n.Protocol = 7
	}
	return n
}

func (l *CANLink) exchange(u Unit, req []byte) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.units) == 0 {
		if err := l.find(); err != nil && err != ErrNoAnswer {
			return nil, err
		}
	}
	if u == (Unit{}) {
		u = defaultEngine
		if len(l.units) > 0 {
			u = l.units[0]
		}
	}
	l.expect.Store(replyKey(u.Reply, u.Extended))
	l.drop()
	if err := l.transmit(u.Request, u.Extended, append([]byte{byte(len(req))}, req...)...); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(waits.Longest)
	for {
		msg, err := l.message(u, req, deadline)
		if err != nil {
			return nil, err
		}
		if final, err := match(req, msg); final {
			return msg, err
		}
	}
}

// from receives the next frame of one control unit.
func (l *CANLink) from(u Unit, deadline time.Time) ([]byte, error) {
	for end := time.Now().Add(min(l.timeout, time.Until(deadline))); ; {
		f, err := l.receive(time.Until(end))
		if err != nil {
			return nil, err
		}
		if f.ID == u.Reply && f.Extended == u.Extended {
			return append([]byte(nil), f.Bytes()...), nil
		}
	}
}

// message receives one complete message.
func (l *CANLink) message(u Unit, req []byte, deadline time.Time) ([]byte, error) {
	for {
		b, err := l.from(u, deadline)
		if err != nil {
			return nil, err
		}
		switch b[0] >> 4 {
		case 0:
			n := int(b[0])
			if n == 0 || n >= len(b) {
				continue
			}
			return b[1 : 1+n], nil
		case 1:
			if len(b) < 8 {
				continue
			}
			n := int(b[0]&0x0F)<<8 | int(b[1])
			msg := b[2:]
			// Another tester may be talking too; leave its replies alone.
			if final, _ := match(req, msg); !final || n <= len(msg) {
				continue
			}
			if err := l.transmit(u.flow(), u.Extended, 0x30, 0, 0); err != nil { // send everything
				return nil, err
			}
			for seq := byte(1); len(msg) < n; seq++ {
				b, err := l.from(u, deadline)
				if errors.Is(err, ErrNoAnswer) {
					return nil, errMissing
				}
				if err != nil {
					return nil, err
				}
				if b[0] != 0x20|seq&0x0F {
					return nil, errMissing
				}
				msg = append(msg, b[1:]...)
			}
			return msg[:n], nil
		}
	}
}
