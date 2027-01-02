package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReplayValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.csv")
	l := &valueLog{path: path}
	begin := time.Now().Truncate(time.Millisecond)
	for i := 0; i < 20; i++ {
		if err := l.write(begin.Add(time.Duration(i)*100*time.Millisecond), "Boost pressure, absolute", float64(i)/3, "°C"); err != nil {
			t.Fatal(err)
		}
	}
	l.close()
	all, err := readValues(path)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %v", all, err)
	}
	s := all[0]
	if s.Name != "Boost pressure, absolute" || s.Unit != "°C" || len(s.Times) != 20 || len(s.Values) != 20 || s.Times[3] != begin.UnixMilli()+300 || s.Values[3] != 1 {
		t.Errorf("%+v", s)
	}
	os.WriteFile(path, []byte("time,name,value,unit\n2026-12-30 20:00:01.000,a,1,x\n2026-12-30 20:00:00.000,b,2,y\n2026-12-30 20:00:00.000,a,3,x\n"), 0o600)
	if all, err := readValues(path); err != nil || len(all) != 2 || all[0].Times[1] != all[0].Times[0] {
		t.Errorf("clock set back: %v %v", all, err)
	}

	for _, bad := range []string{"", "a,b\n", "time,name,value,unit\n", "time,name,value,unit\nx,y,1,z\n", "time,name,value,unit\n2026-12-30 20:00:00.000,y\n",
		"time\n", "time,a [x]\n", "time,a [x]\n2026-12-30 20:00:00.000,\n", "time,a [x]\n2026-12-30 20:00:00.000,z\n", "time,a [x]\nz,1\n", "time,a [x]\n2026-12-30 20:00:00.000,1,2\n"} {
		os.WriteFile(path, []byte(bad), 0o600)
		if _, err := readValues(path); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
