package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"canmon/internal/about"
	"canmon/internal/account"
	"canmon/internal/obd"
)

// testServer is a website on this same PC, for trying the program out.
func testServer() (string, bool) {
	t := os.Getenv("CANMON_TEST_SERVER")
	return t, strings.HasPrefix(t, "http://127.0.0.1:")
}

// dataFile is a file with data of the program. Trying the program out with a
// website on this PC has files of its own.
func dataFile(name string) string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	if _, test := testServer(); test {
		ext := filepath.Ext(name)
		name = strings.TrimSuffix(name, ext) + "-test" + ext
	}
	return filepath.Join(dir, about.Name, name)
}

// theCodes returns the meanings that were looked up before.
func (a *App) theCodes() *account.Codebook {
	a.codesOnce.Do(func() {
		if a.codes == nil { // otherwise set by a test
			a.codes = account.OpenCodebook(dataFile("codes.json"))
		}
	})
	return a.codes
}

func (a *App) maker() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur == nil {
		return ""
	}
	return a.cur.car0().Maker
}

// meaning is what is known on this PC about a code, or "". The part after the
// dash tells how it failed, and is the same for every code.
func (a *App) meaning(maker, code string) string {
	plain, _, _ := strings.Cut(code, "-")
	text := a.theCodes().Text(maker, plain)
	if numberCode.MatchString(code) { // the text starts with the real code
		code, _, _ = strings.Cut(text, ":")
	}
	if how := obd.FailureText(code); text != "" && how != "" {
		text += ": " + how
	}
	return text
}

// explain fills in the meanings that are known on this PC.
func (a *App) explain(r obd.FaultReport) {
	maker := a.maker()
	for i, f := range r.Faults {
		if f.Code != "" {
			r.Faults[i].Text = a.meaning(maker, lookUpKey(f))
		}
	}
}

// standardCode is a code such as P0300 or C0035-13.
var standardCode = regexp.MustCompile(`^[PCBU][0-3][0-9A-F]{3}(-[0-9A-F]{2})?$`)

// numberCode is a number of the Volkswagen Group with the address of the control
// unit in front, because it means something else in every unit: "13 2153".
var numberCode = regexp.MustCompile(`^[0-9A-F]{2} [0-9]{4,8}$`)

var unitAddress = regexp.MustCompile(`\(([0-9A-F]{2})\)$`)

// lookUpKey is what the website knows a fault by. The window makes the same one.
func lookUpKey(f obd.Fault) string {
	if strings.Trim(f.Code, "0123456789") != "" {
		return f.Code
	}
	if m := unitAddress.FindStringSubmatch(f.Unit); m != nil {
		return m[1] + " " + f.Code
	}
	return map[string]string{"Engine": "01 ", "Gearbox": "02 "}[f.Unit] + f.Code
}

// Meanings is the answer to LookUpCodes.
type Meanings struct {
	Texts map[string]string `json:"texts"` // "" if the website has no description
	Note  string            `json:"note"`  // why some are missing
}

// LookUpCodes asks the website about codes that are not known on this PC yet,
// and keeps the answers. Only the make and the codes are sent.
func (a *App) LookUpCodes(codes []string) (Meanings, error) {
	out := Meanings{Texts: map[string]string{}}
	maker := a.maker()
	var ask []string
	for _, code := range codes {
		if !standardCode.MatchString(code) && !numberCode.MatchString(code) {
			continue // the website would refuse it
		}
		plain, _, _ := strings.Cut(code, "-")
		if a.theCodes().Text(maker, plain) == "" && !slices.Contains(ask, plain) {
			ask = append(ask, plain)
		}
	}
	if len(ask) > account.MostCodes {
		ask = ask[:account.MostCodes]
		out.Note = fmt.Sprintf("Only %d codes can be looked up at once.", account.MostCodes)
	}
	var found map[string]string
	if len(ask) > 0 {
		var limited string
		var err error
		if found, limited, err = a.theAccount().LookUpCodes(a.background(), maker, ask); err != nil {
			return out, err
		}
		if limited != "" {
			out.Note = limited
		}
		if err := a.theCodes().Add(maker, found); err != nil {
			out.Note = strings.TrimSpace(out.Note + " The descriptions could not be saved on this PC: " + err.Error())
		}
	}
	for _, code := range codes {
		plain, _, _ := strings.Cut(code, "-")
		text := a.meaning(maker, code)
		if _, answered := found[plain]; answered || text != "" {
			out.Texts[code] = text
		}
	}
	return out, nil
}
