package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"0.2.0", "0.1.0", true}, {"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false}, {"0.10.0", "0.9.9", true}, {"1.0.0", "0.99.99", true},
		{"0.1.0", "0.1.0-dev", true}, {"0.1.0", "0.2.0-dev", false}, {"0.1.1", "0.1.0-dev", true}, {"x", "0.1.0", false}, {"1.0", "0.1.0", false}, {"1.0.0-dev", "0.1.0", false}, {"1.0.0", "", false}} {
		if Newer(x.a, x.b) != x.want {
			t.Errorf("%s newer than %s: not %v", x.a, x.b, x.want)
		}
	}
	for _, v := range []string{"01.0.0", "1.0.0 ", "v1.0.0", "1.0.0/..", "1.0.0\n"} {
		if Valid(v) {
			t.Errorf("%q is accepted", v)
		}
	}
}

func TestUpdate(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	files := map[string][]byte{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := files[r.URL.Path]; ok {
			w.Write(b)
		} else {
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	c := Client{s.URL, base64.StdEncoding.EncodeToString(pub), "test"}
	ctx, dir := context.Background(), t.TempDir()
	if _, err := c.Latest(ctx); err != ErrNone {
		t.Errorf("no release yet: %v", err)
	}
	program := []byte("the installer")
	sum := sha256.Sum256(program)
	publish := func(r Release, k ed25519.PrivateKey) {
		m, _ := json.Marshal(r)
		files["/latest/download/update.json"], files["/latest/download/update.json.sig"] = m, []byte(Sign(m, k)+"\n")
	}
	good := Release{"1.2.3", Installer, int64(len(program)), hex.EncodeToString(sum[:]), "New", "2026-12-31"}
	files["/download/v1.2.3/"+Installer] = program

	publish(good, other)
	if _, err := c.Latest(ctx); err != ErrSignature {
		t.Errorf("signed by somebody else: %v", err)
	}
	publish(good, key)
	files["/latest/download/update.json"][12]++
	if _, err := c.Latest(ctx); err != ErrSignature {
		t.Errorf("changed afterwards: %v", err)
	}
	// The key itself, but for something else.
	m, _ := json.Marshal(good)
	files["/latest/download/update.json"], files["/latest/download/update.json.sig"] = m, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, m)))
	if _, err := c.Latest(ctx); err != ErrSignature {
		t.Errorf("a signature for another purpose: %v", err)
	}
	for _, change := range []func(*Release){func(r *Release) { r.File = `..\evil.exe` }, func(r *Release) { r.Version = "1/../2" }, func(r *Release) { r.Size = 0 }, func(r *Release) { r.Size = 1 << 40 }, func(r *Release) { r.SHA256 = "" }} {
		r := good
		change(&r)
		publish(r, key)
		if _, err := c.Latest(ctx); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	publish(good, key)
	r, err := c.Latest(ctx)
	if err != nil || r != good {
		t.Fatalf("%+v %v", r, err)
	}
	last := 0
	path, err := c.Download(ctx, r, dir, func(p int) { last = p })
	if b, _ := os.ReadFile(path); err != nil || string(b) != string(program) || last != 100 {
		t.Errorf("%q %v, %d%%", b, err, last)
	}
	os.Remove(path)
	for _, wrong := range []string{"the Installer", "the installer and more", "the"} {
		files["/download/v1.2.3/"+Installer] = []byte(wrong)
		if _, err := c.Download(ctx, r, dir, func(int) {}); err == nil {
			t.Errorf("accepted %q", wrong)
		}
	}
	if l, _ := os.ReadDir(dir); len(l) != 0 {
		t.Errorf("left behind: %v", l)
	}
	s.Close()
	if _, err := c.Latest(ctx); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
}
