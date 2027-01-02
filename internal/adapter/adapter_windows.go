// Package adapter finds adapters and decides what each kind may be used for.
package adapter

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"canmon/internal/can"
	"canmon/internal/obd"
	"canmon/internal/sim"
)

// Kind is the type of an adapter. It decides which functions are unlocked.
type Kind string

const (
	Candle Kind = "candle" // SH-C31G and other candleLight CAN adapters
	SLCAN  Kind = "slcan"  // CAN adapters with slcan firmware
	ELM327 Kind = "elm327"
)

// Info describes a source that can be opened.
type Info struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
}

// Rights tells what a connection may do.
type Rights struct {
	Traffic  bool `json:"traffic"`  // see and save raw CAN messages
	Requests bool `json:"requests"` // ask the car for data (read-only list)
}

// RightsFor is the single place where functions are locked per adapter.
func RightsFor(k Kind, listenOnly bool) Rights {
	switch k {
	case Candle, SLCAN:
		return Rights{Traffic: true, Requests: !listenOnly}
	case ELM327:
		// An ELM327 is too slow for raw traffic and would silently lose
		// messages. It cannot work without asking.
		return Rights{Requests: !listenOnly}
	}
	return Rights{}
}

// Connection is an open adapter: either Bus or Link is set.
type Connection struct {
	Kind Kind
	Bus  can.Bus
	Link obd.Link
}

const (
	simCAN    = "sim-can"
	simELM    = "sim-elm"
	simCivic  = "sim-civic"
	simVivaro = "sim-vivaro"
	simKia    = "sim-kia"
	simParked = "sim-parked"
	simIdling = "sim-idling"
)

// canableIDs are USB IDs that are certainly slcan CAN adapters.
var canableIDs = map[string]bool{"16D0:117E": true, "AD50:60C4": true}

// List returns the connected adapters and the simulated cars.
func List() ([]Info, error) {
	out := []Info{}
	candles, err1 := can.CandleDevices()
	for i, path := range candles {
		name := "SH-C31G / candleLight CAN adapter"
		if len(candles) > 1 {
			name = fmt.Sprintf("%s %d", name, i+1)
		}
		out = append(out, Info{"candle:" + path, name, Candle})
	}
	bt, err2 := bluetoothPorts()
	for _, p := range bt {
		out = append(out, Info{"elm-bt:" + p.port, fmt.Sprintf("%s (ELM327, Bluetooth %s)", p.name, p.port), ELM327})
	}
	ports, err3 := enumerator.GetDetailedPortsList()
	for _, p := range ports {
		if !p.IsUSB {
			continue
		}
		if !canableIDs[strings.ToUpper(p.VID+":"+p.PID)] {
			out = append(out, Info{"elm-usb:" + p.Name, p.Name + " as ELM327 (USB)", ELM327})
		}
		out = append(out, Info{"slcan:" + p.Name, p.Name + " as slcan CAN adapter", SLCAN})
	}
	out = append(out,
		Info{simCAN, "Simulated Volkswagen Golf via SH-C31G", Candle},
		Info{simELM, "Simulated Volkswagen Golf via ELM327", ELM327},
		Info{simCivic, "Simulated Honda hybrid via ELM327", ELM327},
		Info{simVivaro, "Simulated Opel diesel van via ELM327", ELM327},
		Info{simKia, "Simulated Kia hybrid via ELM327", ELM327},
		Info{simParked, "Simulated parked car, engine off, via ELM327", ELM327},
		Info{simIdling, "Simulated parked car, engine idling, via ELM327", ELM327})
	return out, errors.Join(err1, err2, err3)
}

func openPort(name string, baud int) (serial.Port, error) {
	p, err := serial.Open(name, &serial.Mode{BaudRate: baud})
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", name, err)
	}
	if err := p.SetReadTimeout(100 * time.Millisecond); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func openELM(p io.ReadWriteCloser) (*Connection, error) {
	l, err := obd.NewELM(p)
	if err != nil {
		return nil, err
	}
	return &Connection{Kind: ELM327, Link: l}, nil
}

// Open opens a source by its Info ID.
func Open(id string, bitrate int, listenOnly bool) (*Connection, error) {
	kind, name, _ := strings.Cut(id, ":")
	if (kind == simELM || kind == simCivic || kind == simVivaro || kind == simKia || kind == simParked || kind == simIdling || strings.HasPrefix(kind, "elm-")) && listenOnly {
		return nil, errors.New("an ELM327 cannot listen only; it works by asking the car")
	}
	bus := func(k Kind, b can.Bus, err error) (*Connection, error) {
		if err != nil {
			return nil, err
		}
		return &Connection{Kind: k, Bus: b}, nil
	}
	switch kind {
	case simCAN:
		return bus(Candle, sim.NewBus(listenOnly), nil)
	case simELM:
		return openELM(sim.NewELM())
	case simCivic:
		return openELM(sim.NewCivicELM())
	case simKia:
		return openELM(sim.NewKiaELM())
	case simVivaro:
		return openELM(sim.NewVivaroELM())
	case simParked, simIdling:
		port := sim.NewParkedELM(kind == simIdling)
		port.Delay = 4 * time.Millisecond // a real one needs about 50
		return openELM(port)
	case "candle":
		b, err := can.OpenCandle(name, bitrate, listenOnly)
		return bus(Candle, b, err)
	case "slcan":
		p, err := openPort(name, 115200)
		if err != nil {
			return nil, err
		}
		b, err := can.NewSLCAN(p, bitrate, listenOnly)
		return bus(SLCAN, b, err)
	case "elm-bt":
		p, err := openPort(name, 38400)
		if err != nil {
			return nil, fmt.Errorf("%w (is the ELM327 powered and not in use by a phone?)", err)
		}
		return openELM(p)
	case "elm-usb":
		var last error
		for _, baud := range []int{38400, 115200, 9600} {
			p, err := openPort(name, baud)
			if err != nil {
				return nil, err
			}
			c, err := openELM(p)
			if err == nil {
				return c, nil
			}
			last = err
		}
		return nil, last
	}
	return nil, fmt.Errorf("unknown source %q", id)
}

type btPort struct{ port, name string }

var (
	portsClass = windows.GUID{Data1: 0x4d36e978, Data2: 0xe325, Data3: 0x11ce, Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18}}
	comName    = regexp.MustCompile(`\((COM\d+)\)`)
	btAddress  = regexp.MustCompile(`(?i)[&_]([0-9A-F]{12})_`)
)

// remoteAddress returns the Bluetooth address in a port's instance ID, or ""
// for ports that only wait for incoming connections.
func remoteAddress(instanceID string) string {
	if !strings.HasPrefix(strings.ToUpper(instanceID), `BTHENUM\`) {
		return ""
	}
	tail := instanceID[strings.LastIndex(instanceID, `\`)+1:]
	m := btAddress.FindStringSubmatch(tail)
	if m == nil || m[1] == "000000000000" {
		return ""
	}
	return strings.ToLower(m[1])
}

// bluetoothPorts lists the COM ports of paired Bluetooth devices.
func bluetoothPorts() ([]btPort, error) {
	set, err := windows.SetupDiGetClassDevsEx(&portsClass, "", 0, windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return nil, fmt.Errorf("listing Bluetooth ports: %w", err)
	}
	defer set.Close()
	var out []btPort
	for i := 0; ; i++ {
		d, err := set.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("listing Bluetooth ports: %w", err)
		}
		id, err := set.DeviceInstanceID(d)
		if err != nil {
			continue
		}
		addr := remoteAddress(id)
		if addr == "" {
			continue
		}
		v, err := set.DeviceRegistryProperty(d, windows.SPDRP_FRIENDLYNAME)
		friendly, _ := v.(string)
		m := comName.FindStringSubmatch(friendly)
		if err != nil || m == nil {
			continue
		}
		out = append(out, btPort{m[1], bluetoothName(addr)})
	}
}

func bluetoothName(addr string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\BTHPORT\Parameters\Devices\`+addr, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if b, _, err := k.GetBinaryValue("Name"); err == nil {
			if s := strings.TrimRight(string(b), "\x00"); s != "" {
				return s
			}
		}
	}
	return "Bluetooth device"
}
