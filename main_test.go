package main

import (
	"os"
	"testing"

	"canmon/internal/obd"
)

func TestMain(m *testing.M) {
	obd.SetShortWaits()
	os.Setenv("CANMON_TEST_SERVER", "http://127.0.0.1:1") // never the real website or account
	os.Setenv("AppData", os.TempDir())
	os.Exit(m.Run())
}
