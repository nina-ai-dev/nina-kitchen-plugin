// Package plugin is Nina's kitchen plugin: the person's own Mealie (shopping lists, recipes, the week's meals)
// and Grocy (what is in stock, what runs short, its shopping list), each at the address and with the API token the
// person set on the plugin's card. It answers in the terms of her ontology's provisioning field (nina-narratives
// ontology/fields/provisioning.yaml): list, item, recipe, ingredient, week plan, supply. Its deeds are a list's
// entries and the week's plan (her rules are asked first: its port, port.llp); it buys and orders nothing.
package plugin

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Version is plugin.yaml's (a test checks it against it).
const Version = "0.5.1"

// Host is Nina's facilities as the plugin uses them.
type Host interface {
	HTTP(req, o []byte) (status, n int, err error)
	JSON(doc []byte, path string, o []byte) (int, error)
	ConfigGet(o []byte) (int, error)
	Log(line string)
	Tell(action string, arg []byte) error
	HTTPStart(req []byte) (uint32, error) // a request in the background; its end comes to Recv with its id
	Now() time.Time
	DataGet(name string, o []byte) (int, error) // a file of its own in its data folder (none yet: 0)
	DataSet(name string, b []byte) error
}

// service: one of the person's own (its address and its token, from the plugin's card).
type service struct {
	name, base, header, token string
}

func (s service) on() bool { return s.base != "" && s.token != "" }

type Plugin struct {
	H Host

	mealie, grocy service
	kitchen       kitchen // its own store's settings (store.go)
	buf           []byte  // a service's answer
	aux           []byte  // a second answer (Grocy's products, to name its lines)
	sub           []byte  // one member of it
	val           []byte  // one value
	out           []byte
	state         []byte // the cooking's state (cooking.go)

	check   selfCheck // health.go
	links   [2]link   // Mealie's, Grocy's
	nextAsk time.Time
}

const (
	maxAnswer = 768 << 10
	maxMember = 128 << 10
)

// Start reads its settings: mealie_url, mealie_token, grocy_url, grocy_key (either service may be left out).
func (p *Plugin) Start() error {
	p.buf, p.aux, p.sub, p.val = make([]byte, maxAnswer), make([]byte, maxAnswer), make([]byte, maxMember), make([]byte, 8<<10)
	p.state = make([]byte, 32<<10)
	p.nextAsk = p.H.Now().Add(firstAsk)
	p.mealie = service{name: "Mealie", header: "Authorization: Bearer "}
	p.grocy = service{name: "Grocy", header: "GROCY-API-KEY: "}
	p.kitchen = defaultKitchen()
	n, err := p.H.ConfigGet(p.buf)
	if err != nil || n == 0 {
		return nil // nothing set: her own store, with its defaults
	}
	doc := append([]byte(nil), p.buf[:n]...)
	if v, ok := p.get(doc, "household"); ok {
		if h, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && h > 0 && h < 50 {
			p.kitchen.household = h
		}
	}
	for _, l := range []struct {
		key  string
		into *[]string
	}{{"staples", &p.kitchen.staples}, {"stores", &p.kitchen.stores}} {
		if v, ok := p.get(doc, l.key); ok && strings.TrimSpace(v) != "" {
			*l.into = nil
			for _, w := range strings.Split(v, ",") {
				if w = strings.ToLower(strings.TrimSpace(w)); w != "" && len(*l.into) < 30 {
					*l.into = append(*l.into, w)
				}
			}
		}
	}
	for _, s := range []struct {
		svc        *service
		url, token string
	}{{&p.mealie, "mealie_url", "mealie_token"}, {&p.grocy, "grocy_url", "grocy_key"}} {
		u, _ := p.get(doc, s.url)
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return errors.New(s.url + " is not an http(s) address")
		}
		t, _ := p.get(doc, s.token)
		s.svc.base, s.svc.token = u, strings.TrimSpace(t)
	}
	return nil
}

// Tick: its self-check (health.go).
func (p *Plugin) Tick(now time.Time) { p.judge(now) }

// Tool: its tools.
func (p *Plugin) Tool(name string, args []byte) (string, error) {
	var err error
	own := p.ownLists() || p.str(args, "list") == ownList
	switch name {
	case "kitchen_lists":
		err = p.lists()
	case "kitchen_items":
		if own {
			err = p.ownItems()
		} else {
			err = p.items(args)
		}
	case "kitchen_add":
		if own {
			err = p.ownAdd(args)
		} else {
			err = p.add(args)
		}
	case "kitchen_remove":
		if own {
			err = p.ownRemove(args)
		} else {
			err = p.remove(args)
		}
	case "kitchen_note":
		err = p.note(args)
	case "kitchen_estimate":
		err = p.estimateTool(args)
	case "kitchen_recipes":
		if p.mealie.on() {
			err = p.recipes(args)
		} else {
			err = p.ownRecipes(args)
		}
	case "kitchen_recipe":
		if p.mealie.on() {
			err = p.recipe(args)
		} else {
			err = p.ownRecipe(args)
		}
	case "kitchen_page":
		err = p.page(args)
	case "kitchen_keep":
		err = p.keep(args)
	case "kitchen_forget":
		err = p.forget(args)
	case "kitchen_recipe_to_list":
		err = p.recipeToList(args)
	case "kitchen_week":
		err = p.week(args)
	case "kitchen_plan":
		err = p.plan(args)
	case "kitchen_stock":
		if p.ownStock() {
			err = p.ownStockRead(args)
		} else {
			err = p.stock(args)
		}
	case "kitchen_readings": // her host's (port.llp hosted, host.yaml readings:): the kitchen's rules' readings, never a task's
		err = p.readings(args)
	case "kitchen_told": // her host's: what the kitchen's rules did with an act
		err = p.told(args)
	default:
		return "", errors.New("no tool " + name)
	}
	if err != nil {
		p.H.Log("kitchen: " + name + ": " + err.Error()) // never a token: the reasons carry none
		return "", err
	}
	p.afterDeed(name) // its card follows (ui.go)
	return string(p.out), nil
}

// need: the service, or why it cannot be asked.
func need(s service) error {
	if !s.on() {
		return errors.New(s.name + " is not set up: its address and API token go on the kitchen plugin's card in Nina's Settings")
	}
	return nil
}

// ask: a request of a service (METHOD, its path, a JSON body or none); its answer in into (p.buf or p.aux).
func (p *Plugin) ask(s service, method, path string, body []byte, into []byte) ([]byte, error) {
	if err := need(s); err != nil {
		return nil, err
	}
	req := append([]byte(nil), method+" "+s.base+path+"\n"+s.header+s.token+"\nAccept: application/json\n"...)
	if body != nil {
		req = append(req, "Content-Type: application/json\n"...)
	}
	req = append(append(req, '\n'), body...)
	st, n, err := p.H.HTTP(req, into)
	for i := range req { // its token gone from the request as soon as it is sent
		req[i] = 0
	}
	if err != nil {
		p.heard(s.name, 0)
	} else {
		p.heard(s.name, st)
	}
	if err != nil {
		return nil, errors.New(s.name + " did not answer: " + strings.ReplaceAll(err.Error(), s.token, "…"))
	}
	if st == 401 || st == 403 {
		return nil, errors.New(s.name + " refused its API token (" + strconv.Itoa(st) + "): set a valid one on the plugin's card")
	}
	if st < 200 || st > 299 {
		return nil, errors.New(s.name + " answered " + strconv.Itoa(st) + ": " + firstLine(string(into[:min(n, 200)])))
	}
	return into[:n], nil
}

// get: a value of a document (a string unquoted, anything else as its JSON); missing or null: not ok.
func (p *Plugin) get(doc []byte, path string) (string, bool) {
	n, err := p.H.JSON(doc, path, p.val)
	if err != nil || string(p.val[:n]) == "null" {
		return "", false
	}
	return string(p.val[:n]), true
}

// str: a string argument, trimmed.
func (p *Plugin) str(args []byte, key string) string {
	v, _ := p.get(args, key)
	return strings.TrimSpace(v)
}

// count: the members of an array (missing: 0).
func (p *Plugin) count(doc []byte, path string) int {
	v, ok := p.get(doc, path+"#")
	if !ok {
		return 0
	}
	n, _ := strconv.Atoi(v)
	return n
}

// member: one member of a document, in p.sub (valid until the next member).
func (p *Plugin) member(doc []byte, path string) ([]byte, bool) {
	n, err := p.H.JSON(doc, path, p.sub)
	if err != nil {
		return nil, false
	}
	return p.sub[:n], true
}

// field: ,"key":"value" when the document has it.
func (p *Plugin) field(o, doc []byte, path, key string) []byte {
	if v, ok := p.get(doc, path); ok && v != "" {
		o = appendStr(append(append(append(o, ',', '"'), key...), '"', ':'), v)
	}
	return o
}

// raw: ,"key":value (a number, true or false) when the document has it.
func (p *Plugin) raw(o, doc []byte, path, key string) []byte {
	if v, ok := p.get(doc, path); ok && v != "" {
		o = append(append(append(append(o, ',', '"'), key...), '"', ':'), v...)
	}
	return o
}

// num: ,"key":a number when the document has one there (a number, or a number written as a string: Grocy's).
func (p *Plugin) num(o, doc []byte, path, key string) []byte {
	if v, ok := p.get(doc, path); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			o = strconv.AppendFloat(append(append(append(o, ',', '"'), key...), '"', ':'), f, 'f', -1, 64)
		}
	}
	return o
}

// top: the "top" argument, between 1 and most.
func (p *Plugin) top(args []byte, def, most int) int {
	if v, ok := p.get(args, "top"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return min(n, most)
		}
	}
	return def
}

// listOf: a list's id, "mealie:<id>" or "grocy:<id>", as its service and its own id.
func (p *Plugin) listOf(args []byte) (service, string, error) {
	id := p.str(args, "list")
	src, own, ok := strings.Cut(id, ":")
	switch {
	case ok && src == "mealie" && own != "":
		return p.mealie, own, need(p.mealie)
	case ok && src == "grocy" && own != "":
		return p.grocy, own, need(p.grocy)
	}
	return service{}, "", errors.New(`list: a list's id from kitchen_lists ("mealie:…" or "grocy:…")`)
}

// done: the answer of a deed: {"done": what, "source"}.
func (p *Plugin) done(s service, what string) {
	o := appendStr(append(p.out[:0], `{"done":`...), what)
	o = appendStr(append(o, `,"source":`...), s.name+" (the person's own)")
	p.out = append(o, '}')
}

func isID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
