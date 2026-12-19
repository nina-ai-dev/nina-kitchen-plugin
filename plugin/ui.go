package plugin

import "strings"

// Its card (web/kitchen-card.js) talks to it through her panel: plugin_call to /ui/..., POST. Each answer is its
// state, and the same state goes to her screens as a plugin event (kitchen_state), so a card open elsewhere follows,
// and so does a change her voice made (a deed tool tells it too).
//
//	/ui/state                       its state
//	/ui/add  {"name"}               on its own shopping list
//	/ui/tick {"item"}               an item checked off (bought: that food is in again)
//	/ui/note {"name", "level"}      a level set by a tap ("running low": put on the list is /ui/add)
//
// The state: {"stock": kitchen_stock's answer, "list": kitchen_items' answer (its own list) or null, "lists": where
// the person's lists are when not its own ("Mealie", "Grocy")}.
func (p *Plugin) UI(method, path string, body []byte) (int, []byte) {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if method != "POST" {
		return 405, []byte("POST")
	}
	var err error
	switch path {
	case "/ui/state":
	case "/ui/add":
		err = p.ownOnly(func() error { return p.ownAdd(body) })
	case "/ui/tick":
		err = p.ownOnly(func() error { return p.ownRemove(body) })
	case "/ui/note":
		err = p.note(body)
	default:
		return 404, []byte("no route " + path)
	}
	if err != nil {
		return 400, []byte(err.Error())
	}
	st, err := p.cardState()
	if err != nil {
		return 500, []byte(err.Error())
	}
	p.tellState(st)
	return 200, st
}

func (p *Plugin) ownOnly(f func() error) error {
	if !p.ownLists() {
		return errNotOwnList
	}
	return f()
}

type uiError string

func (e uiError) Error() string { return string(e) }

const errNotOwnList = uiError("the shopping list is the person's Mealie's or Grocy's: change it there")

// cardState: what its card shows, whole.
func (p *Plugin) cardState() ([]byte, error) {
	o := []byte(`{"stock":`)
	if p.ownStock() {
		if err := p.ownStockRead(nil); err != nil {
			return nil, err
		}
		o = append(o, p.out...)
	} else {
		o = append(o, "null"...)
	}
	o = append(o, `,"list":`...)
	if p.ownLists() {
		if err := p.ownItems(); err != nil {
			return nil, err
		}
		o = append(o, p.out...)
	} else {
		o = append(o, "null"...)
	}
	var where []string
	if p.mealie.on() {
		where = append(where, "Mealie")
	}
	if p.grocy.on() {
		where = append(where, "Grocy")
	}
	o = appendStr(append(o, `,"lists":`...), strings.Join(where, " and "))
	o = appendStr(append(o, `,"stores":`...), strings.Join(p.kitchen.stores, ", "))
	p.out = p.out[:0]
	return append(o, '}'), nil
}

// tellState: its state to her screens (a plugin event); her screens not there is no failure of the deed.
func (p *Plugin) tellState(st []byte) {
	b := append(append([]byte(`{"kind":"kitchen_state","data":`), st...), '}')
	if err := p.H.Tell("plugin_event", b); err != nil {
		p.H.Log("kitchen: her screens: " + err.Error())
	}
}

// told: after a deed tool of its own store, the card follows.
func (p *Plugin) afterDeed(name string) {
	switch name {
	case "kitchen_note", "kitchen_add", "kitchen_remove":
		saved := append([]byte(nil), p.out...)
		if st, err := p.cardState(); err == nil {
			p.tellState(st)
		}
		p.out = saved
	}
}
