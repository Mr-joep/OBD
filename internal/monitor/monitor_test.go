package monitor

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"canmon/internal/can"
	"canmon/internal/sim"
)

type burst struct {
	n   int
	end error
}

func (b *burst) Read() (can.Frame, error) {
	if b.n == 0 {
		return can.Frame{}, b.end
	}
	b.n--
	return can.Frame{Time: time.Unix(1, 0), ID: uint32(b.n % 0x700), Len: 1, Overflow: b.n == 5}, nil
}
func (b *burst) Close() error { return nil }

func count(t *testing.T, path string) int {
	t.Helper()
	s, err := can.OpenLog(path, 1e9)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for n := 0; ; n++ {
		if _, err := s.Read(); err == io.EOF {
			return n
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestEverythingIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	f, _ := os.Create(path)
	const n = 20000
	unplugged := errors.New("unplugged")
	shown, last := 0, Batch{}
	end := make(chan error, 1)
	Start(&burst{n, unplugged}, f, nil, func(b Batch) { shown += len(b.Rows); last = b }, func(err error) { end <- err })
	if err := <-end; err != unplugged {
		t.Error(err)
	}
	if got := count(t, path); got != n {
		t.Errorf("saved %d of %d", got, n)
	}
	if last.Total != n || shown+last.NotShown != n || last.Overflows != 1 {
		t.Errorf("shown %d, last %+v", shown, Batch{Total: last.Total, NotShown: last.NotShown, Overflows: last.Overflows})
	}
}

func TestStopSimulatedCar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	f, _ := os.Create(path)
	var last Batch
	var endErr error
	ends := 0
	m := Start(sim.NewBus(true), f, nil, func(b Batch) { last = b }, func(err error) { endErr = err; ends++ })
	time.Sleep(300 * time.Millisecond)
	m.Stop()
	m.Stop()
	if endErr != nil || ends != 1 {
		t.Error(endErr, ends)
	}
	if got := count(t, path); got == 0 || got != last.Total {
		t.Errorf("saved %d, total %d", got, last.Total)
	}
}
