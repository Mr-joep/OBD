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
			w.Write([]byte(`{"codes":{"P0300":"Misfires","U0100":"No engine","P0299":""},"limited":""}`))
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
