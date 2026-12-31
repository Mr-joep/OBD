// Release helps to publish a version:
//
//	go run ./tools/release key FILE               makes the key for updates
//	go run ./tools/release notes VERSION          prints what is new, from CHANGELOG.md
//	go run ./tools/release sign VERSION FOLDER    describes and signs the installer in FOLDER
//
// The key for signing comes from the environment, as UPDATE_KEY.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"canmon/internal/about"
	"canmon/internal/update"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 2 && args[0] == "key":
		return newKey(args[1])
	case len(args) == 2 && args[0] == "notes":
		text, err := notes(args[1])
		fmt.Print(text)
		return err
	case len(args) == 3 && args[0] == "sign":
		return sign(args[1], args[2])
	}
	return errors.New("use: key FILE | notes VERSION | sign VERSION FOLDER")
}

func newKey(path string) error {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // never overwrites a key
	if err != nil {
		return err
	}
	_, e1 := f.WriteString(base64.StdEncoding.EncodeToString(key.Seed()) + "\n")
	fmt.Println("Public key, for UpdateKey in internal/about/about.go:", base64.StdEncoding.EncodeToString(pub))
	return errors.Join(e1, f.Close())
}

// notes returns the part of CHANGELOG.md below "## VERSION".
func notes(version string) (string, error) {
	if !update.Valid(version) {
		return "", fmt.Errorf("%q is not a version such as 1.2.3", version)
	}
	b, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		return "", err
	}
	return section(string(b), version)
}

func section(text, version string) (string, error) {
	var out []string
	found := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if title, ok := strings.CutPrefix(line, "## "); ok {
			if found {
				break
			}
			found = strings.TrimSpace(title) == version
			continue
		}
		if found {
			out = append(out, line)
		}
	}
	s := strings.TrimSpace(strings.Join(out, "\n"))
	if s == "" {
		return "", fmt.Errorf("write what is new in CHANGELOG.md first, below a line \"## %s\"", version)
	}
	return s + "\n", nil
}

func sign(version, dir string) error {
	text, err := notes(version)
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("UPDATE_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("UPDATE_KEY is missing or not right; see docs/releasing.md")
	}
	key := ed25519.NewKeyFromSeed(seed)
	b, err := os.ReadFile(filepath.Join(dir, update.Installer))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	m, err := json.MarshalIndent(update.Release{Version: version, File: update.Installer, Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]), Notes: text, Date: time.Now().UTC().Format("2006-01-02")}, "", "  ")
	if err != nil {
		return err
	}
	s := update.Sign(m, key)
	// The apps out there have the public key; with another one they would
	// refuse every update.
	if _, err := update.Open(m, s, about.UpdateKey); err != nil {
		return fmt.Errorf("UPDATE_KEY does not belong to UpdateKey in internal/about/about.go: %w", err)
	}
	return errors.Join(os.WriteFile(filepath.Join(dir, update.Manifest), m, 0o644), os.WriteFile(filepath.Join(dir, update.Signature), []byte(s+"\n"), 0o644))
}
