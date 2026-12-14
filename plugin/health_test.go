package plugin

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// healthHost: a Nina with the kitchen's settings, who keeps its questions and hears its link.
type healthHost struct {
	Host
	told, asked []string
	clock       time.Time
}

func (h *healthHost) Tell(action string, arg []byte) error {
	h.told = append(h.told, action+" "+string(arg))
	return nil
}
func (h *healthHost) HTTPStart(req []byte) (uint32, error) {
	h.asked = append(h.asked, string(req))
	return uint32(len(h.asked)), nil
}
func (h *healthHost) Log(string)     {}
func (h *healthHost) Now() time.Time { return h.clock }

// links: what she was told of its link, in order.
func links(told []string) (out []string) {
	for _, l := range told {
		if b, ok := strings.CutPrefix(l, "plugin_health "); ok {
			var h struct{ Link, Why, Fix string }
			if json.Unmarshal([]byte(b), &h) != nil || h.Link != "well" && (h.Why == "" || h.Fix == "") {
				h.Link = "BAD " + b
			}
			out = append(out, h.Link)
		}
	}
	return
}

// With neither service set nothing is asked and it is not set up. With both, each is asked by itself in the background;
// a token refused is said at once, no answer only the second time, and well only when each set one answered.
func TestItsLinkIsItsServices(t *testing.T) {
	h := &healthHost{clock: time.Date(2026, 12, 14, 22, 0, 0, 0, time.UTC)}
	p := &Plugin{H: h, mealie: service{name: "Mealie"}, grocy: service{name: "Grocy"}}
	at := func(d time.Duration) { h.clock = h.clock.Add(d); p.Tick(h.clock) }
	want := func(asked int, w string) {
		t.Helper()
		if got := strings.Join(links(h.told), " "); got != w || len(h.asked) != asked {
			t.Fatalf("asked %d, told %q; want %d, %q", len(h.asked), got, asked, w)
		}
	}
	at(time.Minute)
	at(time.Hour)
	want(0, "unset")

	p.mealie = service{"Mealie", "http://mealie", "Authorization: Bearer ", "mt"}
	p.grocy = service{"Grocy", "http://grocy", "GROCY-API-KEY: ", "gk"}
	at(time.Second)
	want(2, "unset")
	if !strings.HasPrefix(h.asked[0], "GET http://mealie/api/users/self\nAuthorization: Bearer mt\n") ||
		!strings.HasPrefix(h.asked[1], "GET http://grocy/api/system/info\nGROCY-API-KEY: gk\n") {
		t.Fatalf("asked %q", h.asked)
	}
	p.Recv(1, recvAnswer, []byte("200\n{}"))
	at(time.Second)
	want(2, "unset") // Grocy's answer is still to come
	p.Recv(2, recvFailed, []byte("no route"))
	at(time.Second)
	want(2, "unset")
	at(20 * time.Second)
	want(4, "unset")
	p.Recv(3, recvAnswer, []byte("200\n{}"))
	p.Recv(4, recvFailed, []byte("no route"))
	at(time.Second)
	want(4, "unset unreachable")
	at(time.Minute)
	want(6, "unset unreachable")
	p.Recv(5, recvAnswer, []byte("401\n"))
	p.Recv(6, recvAnswer, []byte("200\n{}"))
	at(time.Second)
	want(6, "unset unreachable refused")
	at(time.Minute)
	p.Recv(7, recvRefused, []byte("needs 9000 bytes"))
	p.Recv(8, recvAnswer, []byte("404\n"))
	at(time.Second)
	want(8, "unset unreachable refused well")
	at(time.Minute)
	want(8, "unset unreachable refused well")
	at(5 * time.Minute)
	want(10, "unset unreachable refused well")
}

const recvFailed = 6
