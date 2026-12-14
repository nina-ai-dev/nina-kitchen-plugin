package plugin

import (
	"strconv"
	"strings"
	"time"
)

// Its own self-check (nina-live wasmplug/ABI.md tell("plugin_health"), docs/design/plugin-health.md; the user,
// 2026-12-11: "the person, the director, everybody knows the state of the plugin", and 2026-12-14: "plugins should
// report their state"). Its link is its two services' together:
//
//   - unset: neither Mealie nor Grocy has its address and token: nothing is asked, no news to the person;
//   - refused: one refuses its token;
//   - unreachable: one gave no answer twice, twenty seconds or more apart;
//   - well: each one set answered. A service left out is the person's choice, not a fault.
//
// Its own question goes in the background, so a service that is away never holds her tools. Each request of its tools says it, and a plain question of its own: five seconds after its start, every five minutes,
// every minute while it is not well.

const (
	firstAsk    = 5 * time.Second
	askEvery    = 5 * time.Minute
	askUnwell   = time.Minute
	askAgain    = 20 * time.Second
	fixSet      = "give the address and API token of Mealie or Grocy on her Settings, kitchen"
	fixToken    = "give a valid API token on her Settings, kitchen"
	fixReach    = "check that it is running and on the network; its address is on her Settings, kitchen"
	mealieHello = "/api/users/self"
	grocyHello  = "/api/system/info"
)

// heard: what one answer of a service says of it (st 0: no answer).
func (p *Plugin) heard(name string, st int) {
	l, now := &p.links[0], p.H.Now()
	if name == p.grocy.name {
		l = &p.links[1]
	}
	again := askUnwell
	switch {
	case st == 401 || st == 403:
		l.lost, l.link = time.Time{}, "refused"
	case st == 0 || st >= 502 && st <= 504:
		if l.lost.IsZero() {
			l.lost, again = now, askAgain
		} else if now.Sub(l.lost) >= askAgain {
			l.link = "unreachable"
		}
	default: // it answered; a 404 or a 500 is that request's
		l.lost, l.link, again = time.Time{}, "well", askEvery
	}
	if at := now.Add(again); at.Before(p.nextAsk) {
		p.nextAsk = at
	}
}

// Recv: the end of one of its plain questions (nina_recv): the service's status, or none.
func (p *Plugin) Recv(id uint32, kind int, b []byte) {
	for k, s := range [...]service{p.mealie, p.grocy} {
		if id == 0 || id != p.links[k].asked {
			continue
		}
		p.links[k].asked = 0
		st := 0
		switch kind {
		case recvAnswer:
			line, _, _ := strings.Cut(string(b[:min(len(b), 8)]), "\n")
			st, _ = strconv.Atoi(line)
		case recvRefused: // an answer larger than its buffer: an answer
			st = 200
		}
		p.heard(s.name, st)
	}
}

// Kinds of Recv's events (nina_recv).
const (
	recvRefused = 4
	recvAnswer  = 5 // "STATUS\n" + body
)

type link struct {
	link  string // "" not known yet
	lost  time.Time
	asked uint32 // its plain question under way (0 none)
}

// judge: its plain questions when due, its link now, told when it changed (each tick).
func (p *Plugin) judge(now time.Time) {
	set := [...]service{p.mealie, p.grocy}
	if !now.Before(p.nextAsk) && (set[0].on() || set[1].on()) {
		p.nextAsk = now.Add(askEvery)
		for k, hello := range [...]string{mealieHello, grocyHello} {
			if s := set[k]; s.on() && p.links[k].asked == 0 {
				req := []byte("GET " + s.base + hello + "\n" + s.header + s.token + "\nAccept: application/json\nNina-Timeout: 10\n\n")
				id, err := p.H.HTTPStart(req)
				clear(req)
				if err != nil {
					p.heard(s.name, 0)
					continue
				}
				p.links[k].asked = id
			}
		}
	}
	h, known := health{"unset", "neither Mealie nor Grocy has its address and API token", fixSet}, true
	for k, s := range set {
		if !s.on() {
			continue
		}
		if h.link == "unset" {
			h = health{link: "well"}
		}
		switch p.links[k].link {
		case "":
			known = false
		case "refused":
			h = health{"refused", s.name + " refuses its API token", fixToken}
		case "unreachable":
			if h.link != "refused" {
				h = health{"unreachable", s.name + " does not answer", fixReach}
			}
		}
	}
	if known || h.link != "well" {
		p.check.now = h
	}
	p.check.tell(now, p.H.Tell, p.H.Log)
}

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
