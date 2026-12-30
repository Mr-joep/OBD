package obd

import (
	"fmt"
	"sync"
	"time"

	"canmon/internal/can"
)

const (
	requestID = 0x7E0 // engine control unit
	replyID   = 0x7E8
	padding   = 0x55
	maxWait   = 5 * time.Second // including "please wait" replies
)

// CANLink talks to the control unit through a CAN adapter (ISO 15765-2).
type CANLink struct {
	send    func(can.Frame) error
	timeout time.Duration
	mu      sync.Mutex // one request at a time
	frames  chan can.Frame
	done    chan struct{}
	once    sync.Once
}

// NewCANLink sends with send. Received frames must be passed to Deliver.
func NewCANLink(send func(can.Frame) error) *CANLink {
	return &CANLink{send: send, timeout: time.Second, frames: make(chan can.Frame, 1024), done: make(chan struct{})}
}

// Deliver takes a received frame. It never blocks.
func (l *CANLink) Deliver(f can.Frame) {
	if f.ID != replyID || f.Extended || f.Remote || f.Len == 0 {
		return
	}
	select {
	case l.frames <- f:
	default: // a gap is detected by the sequence numbers
	}
}

func (l *CANLink) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *CANLink) transmit(b ...byte) error {
	f := can.Frame{ID: requestID, Len: 8}
	for i := range f.Data {
		f.Data[i] = padding
	}
	copy(f.Data[:], b)
	return l.send(f)
}

func (l *CANLink) receive(deadline time.Time) ([]byte, error) {
	wait := min(l.timeout, time.Until(deadline))
	select {
	case f := <-l.frames:
		return append([]byte(nil), f.Bytes()...), nil
	case <-l.done:
		return nil, can.ErrClosed
	case <-time.After(wait):
		return nil, ErrNoAnswer
	}
}

func (l *CANLink) Request(req []byte) ([]byte, error) {
	if !Allowed(req) {
		return nil, ErrNotAllowed
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for len(l.frames) > 0 { // late replies to an earlier request
		<-l.frames
	}
	if err := l.transmit(append([]byte{byte(len(req))}, req...)...); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(maxWait)
	for {
		msg, err := l.message(req, deadline)
		if err != nil {
			return nil, err
		}
		if final, err := match(req, msg); final {
			return msg, err
		}
	}
}

// message receives one complete message.
func (l *CANLink) message(req []byte, deadline time.Time) ([]byte, error) {
	for {
		b, err := l.receive(deadline)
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
			if err := l.transmit(0x30, 0, 0); err != nil { // send everything
				return nil, err
			}
			for seq := byte(1); len(msg) < n; seq++ {
				b, err := l.receive(deadline)
				if err != nil {
					return nil, err
				}
				if b[0] != 0x20|seq&0x0F {
					return nil, fmt.Errorf("part of the reply is missing")
				}
				msg = append(msg, b[1:]...)
			}
			return msg[:n], nil
		}
	}
}
