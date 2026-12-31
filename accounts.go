package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"canmon/internal/about"
	"canmon/internal/account"
	"canmon/internal/obd"
	"canmon/internal/scan"
)

// theAccount returns the account on this PC. For trying the program out,
// CANMON_TEST_SERVER can name a website on this same PC; that has a file of
// its own, so the real account stays untouched.
func (a *App) theAccount() *account.Account {
	a.accOnce.Do(func() {
		if a.acc != nil { // set by a test
			return
		}
		dir, err := os.UserConfigDir()
		if err != nil {
			dir = os.TempDir()
		}
		server, name := about.Website, "account.dat"
		if t := os.Getenv("CANMON_TEST_SERVER"); strings.HasPrefix(t, "http://127.0.0.1:") {
			server, name = t, "account-test.dat"
		}
		a.acc = account.Open(filepath.Join(dir, about.Name, name), server)
	})
	return a.acc
}

// connectedCar returns the VIN of the connected car, after Car has found it.
func (a *App) connectedCar() (vin string, car obd.Car, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur == nil || a.cur.reader == nil || a.cur.car == nil {
		return "", obd.Car{}, false
	}
	return a.cur.reader.VIN(), *a.cur.car, true
}

func (a *App) background() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// AccountStatus tells whether somebody is logged in, and which cars there are.
func (a *App) AccountStatus() account.Status {
	vin, _, ok := a.connectedCar()
	return a.theAccount().Status(vin, ok)
}

// Login opens the website, and waits until this device is approved there. The
// event "login" has the code to compare.
func (a *App) Login() (account.Status, error) {
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "Windows PC"
	}
	err = a.theAccount().Login(a.background(), name, func(c account.Code) {
		a.emit("login", c)
		a.OpenWebsite(c.URL)
	})
	if errors.Is(err, context.Canceled) {
		return a.AccountStatus(), nil
	}
	if err != nil {
		return a.AccountStatus(), err
	}
	err = a.SyncAccount()
	return a.AccountStatus(), err
}

func (a *App) CancelLogin() { a.theAccount().CancelLogin() }

// Logout also removes the cars of the account from this PC.
func (a *App) Logout() error { return a.theAccount().Logout(a.background()) }

// SyncAccount gets and sends changes.
func (a *App) SyncAccount() error { return a.theAccount().Sync(a.background()) }

// syncSoon syncs without anybody waiting for it. The event "account" follows.
func (a *App) syncSoon() {
	if a.theAccount().Status("", false).Email == "" {
		return // used without an account
	}
	go func() {
		text := ""
		if err := a.SyncAccount(); err != nil && !errors.Is(err, context.Canceled) {
			text = err.Error()
		}
		a.emit("account", text)
	}()
}

// changed syncs after a change that worked.
func (a *App) changed(err error) error {
	if err == nil {
		a.syncSoon()
	}
	return err
}

// CarPage tells everything about a car in the Garage.
func (a *App) CarPage(id string) (account.Page, error) { return a.theAccount().Page(id) }

func (a *App) RenameCar(id, name string) error { return a.changed(a.theAccount().RenameCar(id, name)) }

func (a *App) DeleteCar(id string) error { return a.changed(a.theAccount().DeleteCar(id)) }

// AddCarNote adds the mileage or a note; km is negative without a mileage.
func (a *App) AddCarNote(id string, km int, note string) error {
	return a.changed(a.theAccount().AddNote(id, km, note))
}

func (a *App) RemoveCarEvent(id string) error { return a.changed(a.theAccount().RemoveEvent(id)) }

// SaveCar adds the connected car to the Garage.
func (a *App) SaveCar(name string) (account.Status, error) {
	vin, car, ok := a.connectedCar()
	if !ok {
		return a.AccountStatus(), errors.New("connect to the car first")
	}
	if err := a.theAccount().SaveCar(vin, name, car); err != nil {
		return a.AccountStatus(), err
	}
	a.syncSoon()
	s := a.AccountStatus()
	a.mu.Lock()
	if a.cur != nil && a.cur.rec != nil {
		a.cur.rec.belongsTo(s.Current, car)
	}
	a.mu.Unlock()
	return s, nil
}

// keepFaults adds a reading of the faults to the history of a saved car.
func (a *App) keepFaults(vin string, r obd.FaultReport, note string) {
	if added, err := a.theAccount().AddFaults(vin, r, note); err != nil {
		a.emit("account", err.Error())
	} else if added {
		a.syncSoon()
	}
}

// CarSettings returns what was chosen for the connected car, as JSON; "" if
// nothing is known.
func (a *App) CarSettings() string {
	vin, _, _ := a.connectedCar()
	return string(a.theAccount().Settings(vin))
}

// SetCarSettings remembers what is chosen for the connected car.
func (a *App) SetCarSettings(text string) error {
	vin, _, ok := a.connectedCar()
	if !ok {
		return nil
	}
	var v map[string]any
	if len(text) > 50_000 || json.Unmarshal([]byte(text), &v) != nil {
		return errors.New("these settings are not valid")
	}
	return a.theAccount().SetSettings(vin, json.RawMessage(text))
}

// SendScan sends the scan to the website.
func (a *App) SendScan(d scan.Details) (account.Scan, error) {
	f, err := a.buildScan(d)
	if err != nil {
		return account.Scan{}, err
	}
	var b bytes.Buffer
	if err := f.Write(&b); err != nil {
		return account.Scan{}, err
	}
	return a.theAccount().SendScan(a.background(), a.theScan().VIN(), b.Bytes())
}

// MyScans lists the scans that were sent, with their status.
func (a *App) MyScans() ([]account.Scan, error) {
	ctx, stop := context.WithTimeout(a.background(), 20*time.Second)
	defer stop()
	return a.theAccount().Scans(ctx)
}

// OpenWebsite opens a page of our own website in the browser.
func (a *App) OpenWebsite(url string) error {
	server := a.theAccount().Status("", false).Website
	if strings.HasPrefix(url, "/") {
		url = server + url
	}
	if !strings.HasPrefix(url, server+"/") {
		return errors.New("this is not a page of the website")
	}
	if a.ctx != nil && os.Getenv("CANMON_TEST_SERVER") == "" {
		runtime.BrowserOpenURL(a.ctx, url)
	}
	return nil
}

// OpenBluetooth opens the page of Windows where an adapter is paired.
func (a *App) OpenBluetooth() error {
	cmd := exec.Command("explorer.exe", "ms-settings:bluetooth")
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
