package account

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCodebook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "codes.json")
	b := OpenCodebook(path)
	if err := b.Add("Honda", map[string]string{"P1435": "Battery", "P1436": ""}); err != nil {
		t.Fatal(err)
	}
	b.Add("", map[string]string{"P1435": "Something else"})
	for i, x := range []*Codebook{b, OpenCodebook(path)} {
		if x.Text("Honda", "P1435") != "Battery" || x.Text("", "P1435") != "Something else" || x.Text("Opel", "P1435") != "" {
			t.Errorf("%d: %+v", i, x.all)
		}
		if _, ok := x.all["Honda"]["P1436"]; ok {
			t.Error("a code without a description was kept")
		}
	}
	for _, text := range []string{"", "{", "null", `{"Honda": 3}`, `{"Honda": null}`} {
		os.WriteFile(path, []byte(text), 0o600)
		b := OpenCodebook(path)
		if err := b.Add("Honda", map[string]string{"P0300": "x"}); err != nil || OpenCodebook(path).Text("Honda", "P0300") != "x" {
			t.Errorf("damaged file %q: %v", text, err)
		}
	}
}

func TestLookUpCodes(t *testing.T) {
	w, s, open := setup(t)
	a := open()
	ctx := context.Background()
	if _, _, err := a.LookUpCodes(ctx, "", []string{"P0300"}); err != ErrLogin || len(w.asked) != 0 {
		t.Errorf("without logging in: %v", err)
	}
	login(t, a)
	w.left = 2
	got, limited, err := a.LookUpCodes(ctx, "Honda", []string{"P0300", "P1ABC", "P0301"})
	if err != nil || len(got) != 2 || got["P0300"] != "Misfires" || limited == "" || w.makes[0] != "Honda" {
		t.Errorf("%v %q %v", got, limited, err)
	}
	var p *Problem
	if _, _, err := a.LookUpCodes(ctx, "", []string{"P0301"}); !errors.As(err, &p) || p.Code != "too_many" {
		t.Errorf("limit: %v", err)
	}
	w.tokens = map[string]bool{}
	if _, _, err := a.LookUpCodes(ctx, "", []string{"P0300"}); err != ErrLogin || a.Status("", false).LoggedIn {
		t.Errorf("a token that was removed: %v", err)
	}
	b := open()
	login(t, b)
	s.Close()
	if _, _, err := b.LookUpCodes(ctx, "", []string{"P0300"}); err != ErrOffline {
		t.Errorf("offline: %v", err)
	}
}
