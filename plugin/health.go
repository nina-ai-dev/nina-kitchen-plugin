package plugin

import (
	"strings"
	"time"
)

// Its own self-check (nina-live wasmplug/ABI.md tell("plugin_health"), docs/design/plugin-health.md; the user,
// 2026-12-11: "the person, the director, everybody knows the state of the plugin", and 2026-12-14: "plugins should
// report their state"). Since 0.6.0 everything it keeps is in its own data folder: there is no service to reach, so
// its link is well from its start. (Before, its link was the person's Mealie's and Grocy's, and with neither it said
// "unset", which her Settings showed as not set up while it worked.)

const wellWhy = "kept by Nina herself, in its own data folder: nothing to host"

// judge: its link, told when it changed (each tick).
func (p *Plugin) judge(now time.Time) {
	p.check.now = health{link: "well", why: wellWhy}
	p.check.tell(now, p.H.Tell, p.H.Log)
}

// Recv: the end of a plain question of its own (nina_recv): it asks none since 0.6.0.
func (p *Plugin) Recv(id uint32, kind int, b []byte) {}

// health is its link as Nina is told it (tell plugin_health): well, unset, unsigned, unreachable or refused ("" not
// known yet), why, and what the person does about it.
type health struct{ link, why, fix string }

// selfCheck is its link now, and as she was last told it.
type selfCheck struct {
	now, told    health
	after        time.Time // not told again before
	unsetRefused bool      // a Nina from before the value unset: she is told nothing of it
}

// tell tells Nina the link when it is not what she was last told. She is starting ("tell again"): at the next tick. A
// Nina from before plugin_health refuses it: logged once, asked again a minute on; of unset, not asked again at all.
func (c *selfCheck) tell(now time.Time, tell func(string, []byte) error, log func(string)) {
	if c.now.link == "" || c.now == c.told || now.Before(c.after) || c.now.link == "unset" && c.unsetRefused {
		return
	}
	err := tell("plugin_health", append(appendStr(append(appendStr(append(appendStr([]byte(`{"link":`), c.now.link), `,"why":`...), c.now.why), `,"fix":`...), c.now.fix), '}'))
	switch {
	case err == nil:
		c.told, c.after = c.now, time.Time{}
	case strings.Contains(err.Error(), "tell again"):
	case c.now.link == "unset":
		c.unsetRefused = true
		log("not set up, and she does not take that word yet (an older Nina): not told (" + err.Error() + ")")
	default:
		if c.after.IsZero() {
			log("its state not told (" + c.now.link + "): " + err.Error())
		}
		c.after = now.Add(time.Minute)
	}
}
