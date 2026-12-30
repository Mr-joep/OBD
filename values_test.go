package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"canmon/internal/can"
)

func TestValueLog(t *testing.T) {
	l := &valueLog{path: filepath.Join(t.TempDir(), "x.csv")}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	for i := 0; i < 2; i++ {
		if err := l.write(at, "Engine speed", 850.5, "rpm"); err != nil {
			t.Fatal(err)
		}
	}
	l.close()
	if err := l.write(at, "x", 1, ""); err != can.ErrClosed {
		t.Errorf("after close: %v", err)
	}
	b, _ := os.ReadFile(l.path)
	line := "2026-01-02 03:04:05.000,Engine speed,850.5,rpm\n"
	if string(b) != "\ufefftime,name,value,unit\n"+line+line {
		t.Errorf("%q", b)
	}
	var none *valueLog
	if none.write(at, "x", 1, "") != nil {
		t.Error("nil log")
	}
	none.close()
}
