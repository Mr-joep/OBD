// Package update finds and fetches new versions of the program. A release has a
// file update.json that is signed with a key that only the makers have. An
// installer is only used when that signature is right and the installer is
// exactly the one described there. So whoever can change the download still
// cannot put another program on somebody's PC.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	Manifest  = "update.json"
	Signature = "update.json.sig"
	Installer = "CANMonitor-Setup.exe"
	// purpose keeps a signature from being used for something else.
	purpose = "CAN Monitor update\n"
	maxSize = 200 << 20
)

// Release describes a version.
type Release struct {
	Version string `json:"version"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Notes   string `json:"notes"`
	Date    string `json:"date"`
}

var (
	ErrNone      = errors.New("nothing has been released yet")
	ErrSignature = errors.New("the signature of the update is not right, so it is not used")
	ErrOffline   = errors.New("new versions cannot be looked up now; is there internet?")
)

var versionForm = regexp.MustCompile(`^(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})$`)

// Valid tells whether v is the version of a release, such as 1.2.3.
func Valid(v string) bool { return versionForm.MatchString(v) }

// Newer tells whether release a is newer than b. Something like 1.2.0-dev comes
// before 1.2.0.
func Newer(a, b string) bool {
	base, extra, _ := strings.Cut(b, "-")
	x, y := versionForm.FindStringSubmatch(a), versionForm.FindStringSubmatch(base)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return extra != ""
}

// Sign makes the signature of a manifest.
func Sign(manifest []byte, key ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, append([]byte(purpose), manifest...)))
}

// Open checks the signature and reads the manifest. key is the public key in
// base64.
func Open(manifest []byte, signature, key string) (Release, error) {
	k, e1 := base64.StdEncoding.DecodeString(key)
	s, e2 := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if e1 != nil || e2 != nil || len(k) != ed25519.PublicKeySize || !ed25519.Verify(k, append([]byte(purpose), manifest...), s) {
		return Release{}, ErrSignature
	}
	var r Release
	if err := json.Unmarshal(manifest, &r); err != nil {
		return Release{}, err
	}
	sum, err := hex.DecodeString(r.SHA256)
	if err != nil || len(sum) != sha256.Size || !Valid(r.Version) || r.File != Installer || r.Size <= 0 || r.Size > maxSize {
		return Release{}, errors.New("the description of the update is not right")
	}
	return r, nil
}

// Client fetches releases. Base is the page with releases, Key the public key.
type Client struct {
	Base, Key, Agent string
}

func (c Client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.Agent)
	h := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.Scheme != "https" && strings.HasPrefix(c.Base, "https:") {
			return errors.New("redirected to a place that is not safe")
		}
		return nil
	}}
	res, err := h.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, ErrOffline
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		if res.StatusCode == 404 {
			return nil, ErrNone
		}
		return nil, fmt.Errorf("the download gives error %d", res.StatusCode)
	}
	return res, nil
}

func (c Client) small(ctx context.Context, path string) ([]byte, error) {
	res, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, ErrOffline
	}
	return b, nil
}

// Latest returns the newest release.
func (c Client) Latest(ctx context.Context) (Release, error) {
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	m, err := c.small(ctx, "/latest/download/"+Manifest)
	if err != nil {
		return Release{}, err
	}
	s, err := c.small(ctx, "/latest/download/"+Signature)
	if err != nil {
		return Release{}, err
	}
	return Open(m, string(s), c.Key)
}

// Download fetches the installer into dir and checks it. A file that is not
// right is removed. progress gets a percentage.
func (c Client) Download(ctx context.Context, r Release, dir string, progress func(int)) (path string, err error) {
	ctx, stop := context.WithTimeout(ctx, 30*time.Minute)
	defer stop()
	res, err := c.get(ctx, "/download/v"+r.Version+"/"+r.File)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "download-*.part")
	if err != nil {
		return "", err
	}
	defer func() {
		f.Close()
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	sum := sha256.New()
	done, last := int64(0), -1
	b := make([]byte, 64<<10)
	for {
		n, e := res.Body.Read(b)
		if done += int64(n); done > r.Size {
			return "", errors.New("the download is larger than it should be, so it is not used")
		}
		sum.Write(b[:n])
		if _, err := f.Write(b[:n]); err != nil {
			return "", err
		}
		if p := int(done * 100 / r.Size); p != last {
			last = p
			progress(p)
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", errors.New("the download stopped halfway; try again")
		}
	}
	if done != r.Size || !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), r.SHA256) {
		return "", errors.New("the download is not the right file, so it is not used")
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return "", err
	}
	path = filepath.Join(dir, r.File)
	return path, os.Rename(f.Name(), path)
}
