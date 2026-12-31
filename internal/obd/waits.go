package obd

import "time"

// Waits are how long the program waits for a car or an adapter.
type Waits struct {
	Reply   time.Duration // for a control unit on a CAN adapter
	Find    time.Duration // for all control units to say hello
	Present time.Duration // for one control unit to say that it is there
	Quiet   time.Duration // until a busy ELM327 counts as quiet
	Longest time.Duration // for one request, including "please wait" replies
}

var waits = Waits{
	Reply:   time.Second,
	Find:    250 * time.Millisecond,
	Present: 120 * time.Millisecond,
	Quiet:   300 * time.Millisecond,
	Longest: 5 * time.Second,
}

// SetShortWaits is for tests: a simulated car answers right away. Call it
// before any link is made.
func SetShortWaits() {
	waits = Waits{Reply: 400 * time.Millisecond, Find: 100 * time.Millisecond, Present: 40 * time.Millisecond, Quiet: 60 * time.Millisecond, Longest: time.Second}
}
