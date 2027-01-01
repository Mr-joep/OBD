// Package about holds the name, version and website of the program, so that
// they can be changed in one place.
package about

const (
	Name    = "CAN Monitor"
	Website = "https://obd.mr-joep.nl"
)

// Version is the one being worked on; raise it after every release. A release
// sets it while building:
// -ldflags "-X canmon/internal/about.Version=1.2.3"
var Version = "0.4.0-dev"

// Where updates come from, and the public key that they must be signed with.
// See internal/update. These are variables only so that a test build can use
// others.
var (
	Releases  = "https://github.com/Mr-joep/OBD/releases"
	UpdateKey = "wPbE0kBsgIWHfyZHDf0IJw00QxFxKmVw/CieE2r2acQ="
)
