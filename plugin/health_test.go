package plugin

import (
	"testing"
	"time"
)

// healthHost: a Nina who hears its link.
type healthHost struct {
	Host
	told  []string
	clock time.Time
}

func (h *healthHost) Tell(action string, arg []byte) error {
	h.told = append(h.told, action+" "+string(arg))
	return nil
}
func (h *healthHost) Log(string)     {}
func (h *healthHost) Now() time.Time { return h.clock }

// Since 0.6.0 nothing it keeps is elsewhere: its link is well from its first tick, said once, with why. CONTROL:
// ticks after it tell nothing again (the link has not changed). (Before, with neither Mealie nor Grocy, it said
// "unset", which her Settings showed as not set up while it worked.)
func TestItsLinkIsWellWithNothingToHost(t *testing.T) {
	h := &healthHost{clock: time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)}
	p := &Plugin{H: h}
	p.Tick(h.clock)
	want := `plugin_health {"link":"well","why":"` + wellWhy + `","fix":""}`
	if len(h.told) != 1 || h.told[0] != want {
		t.Fatalf("told: %q", h.told)
	}
	for i := 0; i < 5; i++ { // CONTROL
		h.clock = h.clock.Add(time.Minute)
		p.Tick(h.clock)
	}
	if len(h.told) != 1 {
		t.Fatalf("CONTROL: told again: %q", h.told)
	}
}
