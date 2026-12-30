package can

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"time"
)

// gs_usb protocol, used by candleLight firmware. See gs_usb.h in
// https://github.com/candle-usb/candleLight_fw.
const (
	gsHostFormat = 0
	gsBitTiming  = 1
	gsMode       = 2
	gsBTConst    = 4

	gsFeatureListenOnly = 1
	gsModeReset         = 0
	gsModeStart         = 1

	gsRxEcho    = 0xFFFFFFFF
	gsTxEcho    = 1 // our mark on frames we send
	gsExtended  = 1 << 31
	gsRemote    = 1 << 30
	gsError     = 1 << 29
	gsOverflow  = 1 << 0
	gsFD        = 1 << 1
	gsFrameSize = 20
)

// usbDevice is the USB access that the gs_usb protocol needs.
type usbDevice interface {
	ControlOut(request uint8, value uint16, data []byte) error
	ControlIn(request uint8, value uint16, data []byte) (int, error)
	// ReadPacket returns the next USB packet, or nil if none came in time.
	ReadPacket() ([]byte, error)
	WritePacket([]byte) error
	Close() error
}

type gsSource struct {
	dev        usbDevice
	closed     atomic.Bool
	listenOnly bool
	unsent     atomic.Bool // a frame is still waiting to get onto the bus
}

// newGSUSB starts channel 0. In listen-only mode the adapter does not even
// acknowledge frames.
func newGSUSB(dev usbDevice, bitrate int, listenOnly bool) (Bus, error) {
	if err := startGSUSB(dev, bitrate, listenOnly); err != nil {
		dev.Close()
		return nil, err
	}
	return &gsSource{dev: dev, listenOnly: listenOnly}, nil
}

func startGSUSB(dev usbDevice, bitrate int, listenOnly bool) error {
	words := func(v ...uint32) (b []byte) {
		for _, w := range v {
			b = binary.LittleEndian.AppendUint32(b, w)
		}
		return b
	}
	if err := dev.ControlOut(gsHostFormat, 1, words(0x0000BEEF)); err != nil {
		return fmt.Errorf("starting the adapter: %w", err)
	}
	if err := dev.ControlOut(gsMode, 0, words(gsModeReset, 0)); err != nil {
		return fmt.Errorf("resetting the adapter: %w", err)
	}
	raw := make([]byte, 40)
	if n, err := dev.ControlIn(gsBTConst, 0, raw); err != nil || n != len(raw) {
		return fmt.Errorf("reading the adapter's capabilities (%d bytes): %v", n, err)
	}
	var c [10]uint32
	for i := range c {
		c[i] = binary.LittleEndian.Uint32(raw[i*4:])
	}
	if listenOnly && c[0]&gsFeatureListenOnly == 0 {
		return errors.New("this adapter has no listen-only mode")
	}
	t, err := calcTiming(btLimits{c[1], c[2], c[3], c[4], c[5], c[6], c[7], c[8], c[9]}, uint32(bitrate))
	if err != nil {
		return err
	}
	if err := dev.ControlOut(gsBitTiming, 0, words(1, t.tseg1-1, t.tseg2, t.sjw, t.brp)); err != nil {
		return fmt.Errorf("setting the bit rate: %w", err)
	}
	var flags uint32
	if listenOnly {
		flags = gsFeatureListenOnly
	}
	if err := dev.ControlOut(gsMode, 0, words(gsModeStart, flags)); err != nil {
		return fmt.Errorf("opening the CAN channel: %w", err)
	}
	return nil
}

type btLimits struct {
	clock, tseg1Min, tseg1Max, tseg2Min, tseg2Max, sjwMax, brpMin, brpMax, brpInc uint32
}

type bitTiming struct{ brp, tseg1, tseg2, sjw uint32 }

// calcTiming finds exact timing with the sample point closest to 80%.
func calcTiming(l btLimits, bitrate uint32) (bitTiming, error) {
	var best bitTiming
	bestErr := math.Inf(1)
	if bitrate == 0 {
		return best, errors.New("bit rate is zero")
	}
	for brp := uint64(max(l.brpMin, 1)); brp <= uint64(l.brpMax); brp += uint64(max(l.brpInc, 1)) {
		div := brp * uint64(bitrate)
		if div > uint64(l.clock) {
			break
		}
		if uint64(l.clock)%div != 0 {
			continue
		}
		tq := uint32(uint64(l.clock) / div)
		tseg2 := max((tq+2)/5, l.tseg2Min, 1)
		if tseg2 > l.tseg2Max || tq < tseg2+3 {
			continue
		}
		tseg1 := tq - 1 - tseg2
		if tseg1 < l.tseg1Min || tseg1 > l.tseg1Max {
			continue
		}
		if e := math.Abs(float64(1+tseg1)/float64(tq) - 0.8); e < bestErr {
			bestErr = e
			best = bitTiming{uint32(brp), tseg1, tseg2, max(1, min(l.sjwMax, tseg2/2))}
		}
	}
	if math.IsInf(bestErr, 1) {
		return best, fmt.Errorf("the adapter does not support %d bit/s", bitrate)
	}
	return best, nil
}

func (s *gsSource) Read() (Frame, error) {
	for {
		b, err := s.dev.ReadPacket()
		if s.closed.Load() {
			return Frame{}, ErrClosed
		}
		if err != nil {
			return Frame{}, fmt.Errorf("reading the adapter (unplugged?): %w", err)
		}
		// The adapter echoes a frame once it is on the bus.
		if len(b) >= gsFrameSize && binary.LittleEndian.Uint32(b) == gsTxEcho {
			s.unsent.Store(false)
			continue
		}
		if f, ok := parseGSFrame(b); ok {
			f.Time = time.Now()
			return f, nil
		}
	}
}

func (s *gsSource) Send(f Frame) error {
	if s.listenOnly {
		return ErrListenOnly
	}
	if s.closed.Load() {
		return ErrClosed
	}
	if f.Remote {
		return errors.New("sending remote requests is not supported")
	}
	// Without a reaction from the car, frames would pile up in the adapter.
	if s.unsent.Swap(true) {
		return ErrNotSent
	}
	id := f.ID
	if f.Extended {
		id |= gsExtended
	}
	b := binary.LittleEndian.AppendUint32(nil, gsTxEcho)
	b = binary.LittleEndian.AppendUint32(b, id)
	b = append(b, f.Len, 0, 0, 0)
	b = append(b, f.Data[:]...)
	if err := s.dev.WritePacket(b); err != nil {
		s.unsent.Store(false)
		return fmt.Errorf("writing to the adapter: %w", err)
	}
	return nil
}

func (s *gsSource) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	s.dev.ControlOut(gsMode, 0, make([]byte, 8)) // reset; fails if unplugged
	return s.dev.Close()
}

func parseGSFrame(b []byte) (f Frame, ok bool) {
	if len(b) < gsFrameSize || binary.LittleEndian.Uint32(b) != gsRxEcho {
		return f, false
	}
	id := binary.LittleEndian.Uint32(b[4:])
	dlc, flags := b[8], b[10]
	if id&gsError != 0 || flags&gsFD != 0 || dlc > 8 {
		return f, false
	}
	f.Extended = id&gsExtended != 0
	f.Remote = id&gsRemote != 0
	f.Overflow = flags&gsOverflow != 0
	f.ID = id & 0x1FFFFFFF
	f.Len = dlc
	if !f.Remote {
		copy(f.Data[:dlc], b[12:])
	}
	return f, validID(f.ID, f.Extended)
}
