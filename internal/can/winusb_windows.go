package can

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winusb                 = windows.NewLazySystemDLL("winusb.dll")
	winusbInitialize       = winusb.NewProc("WinUsb_Initialize")
	winusbFree             = winusb.NewProc("WinUsb_Free")
	winusbControlTransfer  = winusb.NewProc("WinUsb_ControlTransfer")
	winusbQueryPipe        = winusb.NewProc("WinUsb_QueryPipe")
	winusbReadPipe         = winusb.NewProc("WinUsb_ReadPipe")
	winusbWritePipe        = winusb.NewProc("WinUsb_WritePipe")
	winusbAbortPipe        = winusb.NewProc("WinUsb_AbortPipe")
	winusbOverlappedResult = winusb.NewProc("WinUsb_GetOverlappedResult")

	// candleLight firmware tells Windows to use this interface GUID.
	candleGUID = windows.GUID{Data1: 0xc15b4308, Data2: 0x04d3, Data3: 0x11e6, Data4: [8]byte{0xb3, 0xea, 0x60, 0x57, 0x18, 0x9e, 0x64, 0x43}}
)

const (
	pipeTypeBulk = 2
	// queuedReads keeps reads waiting in Windows, so that a busy bus does not
	// overflow the small buffer of the adapter.
	queuedReads   = 32
	readTimeoutMS = 200
)

// CandleDevices returns the device paths of connected candleLight adapters.
func CandleDevices() ([]string, error) {
	l, err := windows.CM_Get_Device_Interface_List("", &candleGUID, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if errors.Is(err, windows.ERROR_NO_SUCH_DEVICE_INTERFACE) {
		return nil, nil
	}
	return l, err
}

type usbRead struct {
	ov  windows.Overlapped
	buf [512]byte
}

type winusbDevice struct {
	file    windows.Handle
	usb     uintptr
	pipe    uint8
	pipeOut uint8
	writeMu sync.Mutex // held while writing and closing
	mu      sync.Mutex // held while reading and closing
	closing atomic.Bool
	reads   []*usbRead
	next    int
	pin     runtime.Pinner // Windows writes into reads in the background
}

func call(p *windows.LazyProc, args ...uintptr) error {
	if r, _, err := p.Call(args...); r == 0 {
		return err
	}
	return nil
}

// OpenCandle opens a candleLight adapter by its device path.
func OpenCandle(path string, bitrate int, listenOnly bool) (Bus, error) {
	d, err := openWinUSB(path)
	if err != nil {
		return nil, err
	}
	return newGSUSB(d, bitrate, listenOnly)
}

func openWinUSB(path string) (usbDevice, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	file, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, fmt.Errorf("opening the adapter (in use by another program?): %w", err)
	}
	d := &winusbDevice{file: file}
	if err := call(winusbInitialize, uintptr(file), uintptr(unsafe.Pointer(&d.usb))); err != nil {
		windows.CloseHandle(file)
		return nil, fmt.Errorf("opening the adapter: %w", err)
	}
	for i := uintptr(0); d.pipe == 0 || d.pipeOut == 0; i++ {
		var info struct {
			Type      int32
			ID        uint8
			MaxPacket uint16
			Interval  uint8
		}
		if err := call(winusbQueryPipe, d.usb, 0, i, uintptr(unsafe.Pointer(&info))); err != nil {
			d.Close()
			return nil, fmt.Errorf("the adapter has no usable data pipes: %w", err)
		}
		if info.Type != pipeTypeBulk {
			continue
		}
		if info.ID&0x80 != 0 {
			d.pipe = info.ID
		} else {
			d.pipeOut = info.ID
		}
	}
	return d, nil
}

func (d *winusbDevice) control(requestType, request uint8, value uint16, data []byte) (int, error) {
	// WINUSB_SETUP_PACKET is 8 bytes and is passed by value.
	setup := uint64(requestType) | uint64(request)<<8 | uint64(value)<<16 | uint64(len(data))<<48
	var n uint32
	err := call(winusbControlTransfer, d.usb, uintptr(setup), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&n)), 0)
	return int(n), err
}

func (d *winusbDevice) ControlOut(request uint8, value uint16, data []byte) error {
	_, err := d.control(0x41, request, value, data)
	return err
}

func (d *winusbDevice) ControlIn(request uint8, value uint16, data []byte) (int, error) {
	return d.control(0xC1, request, value, data)
}

func (d *winusbDevice) submit(r *usbRead) error {
	r.ov = windows.Overlapped{HEvent: r.ov.HEvent}
	err := call(winusbReadPipe, d.usb, uintptr(d.pipe), uintptr(unsafe.Pointer(&r.buf[0])), uintptr(len(r.buf)), 0, uintptr(unsafe.Pointer(&r.ov)))
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		return nil
	}
	return err
}

func (d *winusbDevice) startReads() error {
	for i := 0; i < queuedReads; i++ {
		ev, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			return err
		}
		r := &usbRead{ov: windows.Overlapped{HEvent: ev}}
		d.pin.Pin(r)
		if err := d.submit(r); err != nil {
			windows.CloseHandle(ev)
			return err
		}
		d.reads = append(d.reads, r)
	}
	return nil
}

func (d *winusbDevice) ReadPacket() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closing.Load() {
		return nil, ErrClosed
	}
	if d.reads == nil {
		if err := d.startReads(); err != nil {
			return nil, err
		}
	}
	r := d.reads[d.next]
	switch ev, err := windows.WaitForSingleObject(r.ov.HEvent, readTimeoutMS); ev {
	case windows.WAIT_OBJECT_0:
	case uint32(windows.WAIT_TIMEOUT):
		return nil, nil
	default:
		return nil, err
	}
	n, err := d.result(r)
	if err != nil {
		return nil, err
	}
	b := append([]byte(nil), r.buf[:n]...)
	if err := d.submit(r); err != nil {
		return nil, err
	}
	d.next = (d.next + 1) % len(d.reads)
	return b, nil
}

func (d *winusbDevice) WritePacket(b []byte) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	if d.closing.Load() {
		return ErrClosed
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)
	w := &usbRead{ov: windows.Overlapped{HEvent: ev}}
	var pin runtime.Pinner
	pin.Pin(w)
	defer pin.Unpin()
	n := copy(w.buf[:], b)
	err = call(winusbWritePipe, d.usb, uintptr(d.pipeOut), uintptr(unsafe.Pointer(&w.buf[0])), uintptr(n), 0, uintptr(unsafe.Pointer(&w.ov)))
	if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	if r, _ := windows.WaitForSingleObject(ev, 500); r != windows.WAIT_OBJECT_0 {
		winusbAbortPipe.Call(d.usb, uintptr(d.pipeOut))
	}
	_, err = d.result(w) // always waits until Windows is done with the buffer
	return err
}

func (d *winusbDevice) result(r *usbRead) (n uint32, err error) {
	err = call(winusbOverlappedResult, d.usb, uintptr(unsafe.Pointer(&r.ov)), uintptr(unsafe.Pointer(&n)), 1)
	return n, err
}

func (d *winusbDevice) Close() error {
	if d.closing.Swap(true) {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	if len(d.reads) > 0 {
		// Windows must be done with the buffers before they are released.
		winusbAbortPipe.Call(d.usb, uintptr(d.pipe))
		for _, r := range d.reads {
			d.result(r)
			windows.CloseHandle(r.ov.HEvent)
		}
	}
	d.pin.Unpin()
	winusbFree.Call(d.usb)
	return windows.CloseHandle(d.file)
}
