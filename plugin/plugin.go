// Package plugin is Nina's kitchen plugin: what is in the kitchen and what runs low, one shopping list, the recipes
// the person keeps (from a page's address), cooking a kept recipe step by step, and a calorie estimate, all kept by
// her in its data folder (nothing to host). It answers in the terms of her ontology's provisioning field
// (nina-narratives ontology/fields/provisioning.yaml): list, item, recipe, ingredient, supply. Its deeds are a list's
// entries, a kept recipe and a note of the stock (her rules are asked first: its port, port.llp); it buys and orders
// nothing. The person's Mealie and Grocy were taken out in 0.6.0 (the user, 2026-12-20: deprecated in design).
package plugin

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Version is plugin.yaml's (a test checks it against it).
const Version = "0.6.0"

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

type Plugin struct {
	H Host

	kitchen kitchen // its own store's settings (store.go)
	buf     []byte  // a page's answer
	aux     []byte  // a file of its own, read
	sub     []byte  // one member of a document
	val     []byte  // one value
	out     []byte
	state   []byte // the cooking's state (cooking.go)

	check selfCheck // health.go
}

const (
	maxAnswer = 768 << 10
	maxMember = 128 << 10
)

// Start reads its settings: household, staples, stores (each may be left out: its defaults).
func (p *Plugin) Start() error {
	p.buf, p.aux, p.sub, p.val = make([]byte, maxAnswer), make([]byte, maxAnswer), make([]byte, maxMember), make([]byte, 8<<10)
	p.state = make([]byte, 32<<10)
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
	return nil
}

// Tick: its self-check (health.go).
func (p *Plugin) Tick(now time.Time) { p.judge(now) }

// Tool: its tools.
func (p *Plugin) Tool(name string, args []byte) (string, error) {
	var err error
	switch name {
	case "kitchen_lists":
		err = p.lists()
	case "kitchen_items":
		err = p.ownItems()
	case "kitchen_add":
		err = p.ownAdd(args)
	case "kitchen_remove":
		err = p.ownRemove(args)
	case "kitchen_note":
		err = p.note(args)
	case "kitchen_estimate":
		err = p.estimateTool(args)
	case "kitchen_recipes":
		err = p.ownRecipes(args)
	case "kitchen_recipe":
		err = p.ownRecipe(args)
	case "kitchen_page":
		err = p.page(args)
	case "kitchen_keep":
		err = p.keep(args)
	case "kitchen_forget":
		err = p.forget(args)
	case "kitchen_recipe_to_list":
		err = p.recipeToList(args)
	case "kitchen_stock":
		err = p.ownStockRead(args)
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
