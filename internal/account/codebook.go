package account

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"sync"
)

// Codebook keeps what fault codes mean on this PC, so that every code is looked
// up only once. It holds nothing about a person or a car, so it also stays
// after logging out.
type Codebook struct {
	path string
	mu   sync.Mutex
	all  map[string]map[string]string // by make, because some codes differ per make
}

// OpenCodebook reads what is kept. A file that cannot be read counts as empty.
func OpenCodebook(path string) *Codebook {
	b := &Codebook{path: path}
	if text, err := os.ReadFile(path); err == nil && json.Unmarshal(text, &b.all) != nil {
		b.all = nil
	}
	if b.all == nil {
		b.all = map[string]map[string]string{}
	}
	return b
}

// Text returns the meaning of a code, or "" if it was not looked up yet.
func (b *Codebook) Text(maker, code string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.all[maker][code]
}

// Add keeps what the website told. A code without a description is not kept, so
// it can be looked up again when the website knows more.
func (b *Codebook) Add(maker string, texts map[string]string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	known := maps.Clone(b.all[maker])
	if known == nil {
		known = map[string]string{}
	}
	for code, text := range texts {
		if text != "" {
			known[code] = text
		}
	}
	if maps.Equal(known, b.all[maker]) {
		return nil
	}
	b.all[maker] = known
	text, err := json.MarshalIndent(b.all, "", "\t")
	if err != nil {
		return err
	}
	return write(b.path, text)
}

// MostCodes is how many codes the website takes at once.
const MostCodes = 100

// LookUpCodes asks the website what codes mean. A code without a description
// has an empty text. Codes that no longer fit in the limit of today are missing,
// and then the second text tells why.
func (a *Account) LookUpCodes(ctx context.Context, maker string, codes []string) (map[string]string, string, error) {
	token, err := a.token()
	if err != nil {
		return nil, "", err
	}
	in := struct {
		Make  string   `json:"make"`
		Codes []string `json:"codes"`
	}{maker, codes}
	var out struct {
		Codes   map[string]string `json:"codes"`
		Limited string            `json:"limited"`
	}
	err = a.api.call(ctx, "POST", "/codes", token, in, &out)
	return out.Codes, out.Limited, a.failed(token, err)
}
