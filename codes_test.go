package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"canmon/internal/account"
	"canmon/internal/obd"
)

// TestLookUpCodes goes from a first reading to one that needs no website.
func TestLookUpCodes(t *testing.T) {
	var asked []string
	var maker string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/device/start":
			w.Write([]byte(`{"device_code":"d","user_code":"BCDF-GHJK","expires_in":900,"interval":0}`))
		case "/api/v1/device/token":
			w.Write([]byte(`{"token":"t","email":"anna@example.com"}`))
		case "/api/v1/codes":
			var in struct {
				Make  string
				Codes []string
			}
			json.NewDecoder(r.Body).Decode(&in)
			asked, maker = append(asked, in.Codes...), in.Make
			known, out := map[string]string{"P0300": "Misfires", "U0100": "No engine", "03 4207891": "C0035-13: Wheel speed sensor"}, map[string]string{}
			for _, c := range in.Codes {
				out[c] = known[c]
			}
			json.NewEncoder(w).Encode(map[string]any{"codes": out, "limited": ""})
		}
	}))
	a := testApp(t)
	dir := t.TempDir()
	a.acc = account.Open(filepath.Join(dir, "account.dat"), s.URL)
	a.codes = account.OpenCodebook(filepath.Join(dir, "codes.json"))
	if err := a.acc.Login(context.Background(), "x", func(account.Code) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StartLive("sim-parked", 500000, false); err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	if _, err := a.Car(); err != nil {
		t.Fatal(err)
	}
	r, err := a.Faults()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Faults {
		if f.Code != "" && f.Text != "" {
			t.Errorf("a description before looking it up: %+v", f)
		}
	}
	m, err := a.LookUpCodes([]string{"P0300", "P0300", "U0100-87", "P0299"})
	if err != nil || len(m.Texts) != 3 || m.Texts["P0300"] != "Misfires" || m.Texts["U0100-87"] != "No engine: no message received" || m.Texts["P0299"] != "" || m.Note != "" {
		t.Errorf("%+v %v", m, err)
	}
	if !slices.Equal(asked, []string{"P0300", "U0100", "P0299"}) || maker != "Volkswagen" {
		t.Errorf("asked %v of %q", asked, maker)
	}
	// A number of the brakes, with the address of the control unit.
	asked = nil
	if m, err := a.LookUpCodes([]string{"03 4207891", "4207891"}); err != nil || m.Texts["03 4207891"] != "C0035-13: Wheel speed sensor: open circuit" || !slices.Equal(asked, []string{"03 4207891"}) {
		t.Errorf("%+v %v %v", m, err, asked)
	}
	if r, err := a.Faults(); err != nil || !slices.ContainsFunc(r.Faults, func(f obd.Fault) bool {
		return f.Code == "4207891" && f.Text == "C0035-13: Wheel speed sensor: open circuit"
	}) {
		t.Errorf("%+v %v", r, err)
	}
	for f, want := range map[obd.Fault]string{{Unit: "Airbag (15)", Code: "0212"}: "15 0212", {Unit: "Engine", Code: "15240"}: "01 15240", {Unit: "Engine", Code: "P0300"}: "P0300", {Unit: "Control unit 7B0", Code: "0212"}: "0212", {Unit: "Brakes", Code: "U0100-87"}: "U0100-87"} {
		if got := lookUpKey(f); got != want {
			t.Errorf("%+v: %q", f, got)
		}
	}
	asked = nil
	if _, err := a.LookUpCodes([]string{"P0300", "P0299"}); err != nil || !slices.Equal(asked, []string{"P0299"}) {
		t.Errorf("asked again: %v %v", asked, err)
	}

	// From now on without the website and without an account.
	s.Close()
	a.Logout()
	a.codes = account.OpenCodebook(filepath.Join(dir, "codes.json"))
	if m, err := a.LookUpCodes([]string{"P0300"}); err != nil || m.Texts["P0300"] != "Misfires" {
		t.Errorf("%+v %v", m, err)
	}
	if r, err = a.Faults(); err != nil || !slices.ContainsFunc(r.Faults, func(f obd.Fault) bool { return f.Code == "P0300" && f.Text == "Misfires" }) {
		t.Errorf("%+v %v", r, err)
	}
}
