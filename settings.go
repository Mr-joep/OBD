package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"

	"canmon/internal/about"
)

// recordingsDir returns the folder for recordings: the chosen one, or the
// standard one, which is made when needed.
func (a *App) recordingsDir() (string, error) {
	a.dirMu.Lock()
	dir := a.dir
	a.dirMu.Unlock()
	if dir != "" {
		return dir, checkDir(dir)
	}
	docs, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
	if err != nil {
		return "", err
	}
	dir = filepath.Join(docs, about.Name)
	return dir, os.MkdirAll(dir, 0o755)
}

func checkDir(dir string) error {
	if s, err := os.Stat(dir); err != nil || !s.IsDir() {
		return fmt.Errorf("the folder for recordings does not exist: %s", dir)
	}
	return nil
}

// SetFolder chooses where recordings go; "" is the standard folder. It returns
// the folder that is used from now on. A folder that is missing, such as on a
// USB stick, stays chosen but gives an error.
func (a *App) SetFolder(dir string) (string, error) {
	if dir != "" && !filepath.IsAbs(dir) {
		return "", errors.New("this is not a complete folder name")
	}
	a.dirMu.Lock()
	a.dir = dir
	a.dirMu.Unlock()
	return a.recordingsDir()
}

// ChooseFolder lets the user pick a folder; it returns "" when cancelled.
func (a *App) ChooseFolder() (string, error) {
	start, err := a.recordingsDir()
	if err != nil {
		start = ""
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a folder for recordings", DefaultDirectory: start})
}

var setThreadExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// StayAwake restarts the timers after which Windows turns off the screen and
// goes to sleep. The window calls it regularly while connected.
func (a *App) StayAwake() {
	const systemRequired, displayRequired = 1, 2
	setThreadExecutionState.Call(systemRequired | displayRequired)
}

// About is the name of the program and where it comes from.
type About struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Website string `json:"website"`
	Build   string `json:"build"`
}

func (a *App) About() About {
	return About{about.Name, about.Version, about.Website, build()}
}

// build tells from which source code the program was built.
func build() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	v := map[string]string{}
	for _, s := range info.Settings {
		v[s.Key] = s.Value
	}
	if len(v["vcs.revision"]) < 7 {
		return "unknown"
	}
	out := v["vcs.revision"][:7]
	if len(v["vcs.time"]) >= 10 {
		out += " of " + v["vcs.time"][:10]
	}
	if v["vcs.modified"] == "true" {
		out += ", with later changes"
	}
	return out
}
