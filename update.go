package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"canmon/internal/about"
	"canmon/internal/update"
)

// UpdateInfo tells whether there is a newer version.
type UpdateInfo struct {
	Current   string `json:"current"`
	Version   string `json:"version"` // "" if there is nothing newer
	Notes     string `json:"notes"`
	Date      string `json:"date"`
	Installed bool   `json:"installed"` // the app can update itself
}

func updates() update.Client {
	return update.Client{Base: about.Releases, Key: about.UpdateKey, Agent: "CAN-Monitor/" + about.Version}
}

// installed tells whether the installer put the program here. Then the same
// installer can replace it. Otherwise it is a loose file, that the user has to
// replace.
func installed() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(filepath.Dir(exe), "unins000.exe"))
	return err == nil
}

// CheckUpdate looks for a newer version. It sends nothing about the user or
// the car.
func (a *App) CheckUpdate() (UpdateInfo, error) {
	out := UpdateInfo{Current: about.Version, Installed: installed()}
	r, err := updates().Latest(a.background())
	if errors.Is(err, update.ErrNone) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if update.Newer(r.Version, about.Version) {
		out.Version, out.Notes, out.Date = r.Version, r.Notes, r.Date
		a.mu.Lock()
		a.newer = &r
		a.mu.Unlock()
	}
	return out, nil
}

var errConnected = errors.New("disconnect from the car first")

func (a *App) updateFolder() (string, error) {
	dir, err := os.UserCacheDir()
	return filepath.Join(dir, about.Name, "updates"), err
}

// InstallUpdate fetches the version that CheckUpdate found, starts its
// installer and closes the program. The installer opens the new version.
func (a *App) InstallUpdate() error {
	a.mu.Lock()
	r, busy := a.newer, a.cur != nil
	a.mu.Unlock()
	switch {
	case r == nil:
		return errors.New("look for a new version first")
	case busy:
		return errConnected
	case !installed():
		return errors.New("this program was not installed with the installer, so it cannot update itself")
	}
	if !a.updating.TryLock() {
		return errors.New("the update is already being fetched")
	}
	defer a.updating.Unlock()
	dir, err := a.updateFolder()
	if err != nil {
		return err
	}
	ctx, stop := context.WithTimeout(a.background(), 30*time.Minute)
	defer stop()
	path, err := updates().Download(ctx, *r, dir, func(percent int) { a.emit("update", percent) })
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != nil { // connected in the meantime
		return errConnected
	}
	cmd := exec.Command(path, "/SILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/relaunch=1")
	if err := cmd.Start(); err != nil {
		return err
	}
	cmd.Process.Release()
	if a.ctx != nil {
		go runtime.Quit(a.ctx)
	}
	return nil
}

// cleanUpdates removes the installer of an earlier update.
func (a *App) cleanUpdates() {
	if dir, err := a.updateFolder(); err == nil && installed() {
		os.RemoveAll(dir)
	}
}

// OpenReleases opens the page where new versions can be downloaded.
func (a *App) OpenReleases() { runtime.BrowserOpenURL(a.ctx, about.Releases+"/latest") }
