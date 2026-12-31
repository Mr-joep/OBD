package obd_test

import (
	"os"
	"testing"

	"canmon/internal/obd"
)

func TestMain(m *testing.M) {
	obd.SetShortWaits()
	os.Exit(m.Run())
}
