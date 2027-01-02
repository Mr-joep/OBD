package main

import (
	"fmt"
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
	line := "2026-01-02 03:04:05.000,850.5\n"
	if string(b) != "\ufefftime,Engine speed [rpm]\n"+line+line {
		t.Errorf("%q", b)
	}
	var none *valueLog
	if none.write(at, "x", 1, "") != nil {
		t.Error("nil log")
	}
	none.close()
}

func TestValueTable(t *testing.T) {
	dir := t.TempDir()
	l := &valueLog{path: filepath.Join(dir, "x.csv")}
	begin := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	for _, x := range []struct {
		ms         int
		name, unit string
		v          float64
	}{
		{0, "Speed", "km/h", 1}, {100, "Oil, hot (not confirmed)", "°C", 90}, // two groups, one row
		{200, "Speed", "km/h", 2},                       // oil did not answer
		{400, "Speed", "km/h", 3}, {500, "Gear", "", 4}, // added later, no unit
		{9000, "Oil, hot (not confirmed)", "°C", 91}, // after a pause
		{8000, "Speed", "km/h", 5},                   // clock set back
	} {
		if err := l.write(begin.Add(time.Duration(x.ms)*time.Millisecond), x.name, x.v, x.unit); err != nil {
			t.Fatal(err)
		}
	}
	// Until the end there is a line for each value, which can also be opened.
	if all, err := readValues(l.path); err != nil || len(all) != 3 {
		t.Errorf("while recording: %v %v", all, err)
	}
	l.close()
	l.close()
	b, _ := os.ReadFile(l.path)
	want := "\ufefftime,Speed [km/h],\"Oil, hot (not confirmed) [°C]\",Gear\n" +
		"2026-01-02 03:04:05.000,1,90,\n" +
		"2026-01-02 03:04:05.200,2,,\n" +
		"2026-01-02 03:04:05.400,3,,4\n" +
		"2026-01-02 03:04:14.000,,91,\n" +
		"2026-01-02 03:04:13.000,5,,\n"
	if string(b) != want {
		t.Errorf("got %s", b)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("left %v", files)
	}
	all, err := readValues(l.path)
	if err != nil || len(all) != 3 {
		t.Fatalf("%v %v", all, err)
	}
	for _, s := range all {
		switch {
		case s.Name == "Speed" && s.Unit == "km/h" && len(s.Values) == 4 && s.Values[3] == 5:
		case s.Name == "Oil, hot (not confirmed)" && s.Unit == "°C" && len(s.Values) == 2 && s.Values[1] == 91:
		case s.Name == "Gear" && s.Unit == "" && len(s.Values) == 1 && s.Times[0] == begin.UnixMilli()+400:
		default:
			t.Errorf("%+v", s)
		}
	}

	// If the table cannot be made, the lines stay.
	l = &valueLog{path: filepath.Join(dir, "y.csv")}
	l.write(begin, "Speed", 1, "km/h")
	os.Mkdir(l.path+".new", 0o700)
	l.close()
	if all, err := readValues(l.path); err != nil || len(all) != 1 {
		t.Errorf("not converted: %v %v", all, err)
	}
}

func TestSpanLongHeading(t *testing.T) {
	l := &valueLog{path: filepath.Join(t.TempDir(), "x.csv")}
	begin := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	for round := 0; round < 2; round++ {
		for i := 0; i < 300; i++ {
			l.write(begin.Add(time.Duration(round)*time.Minute), fmt.Sprintf("A value with quite a long name, number %d", i), 1, "km/h")
		}
	}
	l.close()
	if first, last := span(l.path, false); !first.Equal(begin) || last.Sub(first) != time.Minute {
		t.Errorf("%v %v", first, last)
	}
}

func TestNumber(t *testing.T) {
	raw, offset := 2849., 273.1 // calculated while running, like a real value
	for want, v := range map[string]float64{
		"47.9": 47.900000000000006, "10.12": 10.120000000000001, "11.8": raw/10 - offset, "0": -1e-14, "-3": -3, "1076.75": 1076.75, "4000000000": 4e9,
		"0.177109375": 0.177109375, "-0.0122068184": -0.0122068184, "29.4117647059": 75 * 100. / 255, "9.225": 9.225,
	} {
		if got := number(v); got != want {
			t.Errorf("%v: %s, want %s", v, got, want)
		}
	}
}
