package main

import (
	"testing"

	"canmon/internal/about"
)

func TestInstallUpdateRefuses(t *testing.T) {
	old := about.Releases
	about.Releases = "http://127.0.0.1:1"
	defer func() { about.Releases = old }()
	a := testApp(t)
	if i, err := a.CheckUpdate(); err == nil || i.Version != "" || i.Installed || i.Current != about.Version {
		t.Errorf("%+v %v", i, err)
	}
	if a.InstallUpdate() == nil {
		t.Error("installed something that was not found")
	}
}
