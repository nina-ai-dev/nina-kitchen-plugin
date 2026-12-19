package plugin

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Her own store: the kitchen with nothing to host (docs/design/KITCHEN.md in nina-narratives, s-e9fa3bef). What is
// in, roughly (a level in a home's words: plenty, some, low, out; a count only where people count; a date only when
// they say one), where it is kept, and a shopping list of its own for a home with no Mealie or Grocy. Kept in its
// data folder (pantry.json), so the same on a Pi and on a phone. Grocy, when set, keeps what is in instead; Mealie
// or Grocy, when set, keep the lists.

const (
	pantryFile = "pantry.json"
	ownSource  = "the person's own kitchen, kept by Nina (no server)"
	ownList    = "own:shopping"
	soonDays   = 3 // good until within this many days: due
)

var levels = []string{"plenty", "some", "low", "out"}

type foodItem struct {
	name, level, store, goodUntil, note string
	count                               int // -1: none said
	used                                bool
}

type entry struct {
	id, name, note string
	quantity       float64
	checked        bool
}

type pantry struct {
	items  []foodItem
	list   []entry
	nextID int
}

// settings beyond its services: the household's size, the staples, the stores (its card's overrides)
type kitchen struct {
	household int
	staples   []string
	stores    []string
}

func defaultKitchen() kitchen {
	return kitchen{household: 2, staples: []string{"salt", "pepper", "oil", "water", "sugar"},
		stores: []string{"fridge", "freezer", "cupboard"}}
}

// own: whether her own store keeps what is in (no Grocy), and the lists (neither Mealie nor Grocy).
func (p *Plugin) ownStock() bool { return !p.grocy.on() }
func (p *Plugin) ownLists() bool { return !p.mealie.on() && !p.grocy.on() }

func (p *Plugin) loadPantry() (*pantry, error) {
	pa := &pantry{nextID: 1}
	n, err := p.H.DataGet(pantryFile, p.aux)
	if err != nil {
		return nil, errors.New("its store could not be read: " + err.Error())
	}
	if n == 0 {
		return pa, nil
	}
	doc := append([]byte(nil), p.aux[:n]...)
	for i, k := 0, p.count(doc, "items"); i < k; i++ {
		m := "items." + strconv.Itoa(i) + "."
		it := foodItem{count: -1}
		it.name, _ = p.get(doc, m+"name")
		it.level, _ = p.get(doc, m+"level")
		it.store, _ = p.get(doc, m+"store")
		it.goodUntil, _ = p.get(doc, m+"good_until")
		it.note, _ = p.get(doc, m+"note")
		if v, ok := p.get(doc, m+"count"); ok {
			it.count, _ = strconv.Atoi(v)
		}
		v, _ := p.get(doc, m+"used")
		it.used = v == "true"
		pa.items = append(pa.items, it)
	}
	for i, k := 0, p.count(doc, "list"); i < k; i++ {
		m := "list." + strconv.Itoa(i) + "."
		var e entry
		e.id, _ = p.get(doc, m+"id")
		e.name, _ = p.get(doc, m+"name")
		e.note, _ = p.get(doc, m+"note")
		if v, ok := p.get(doc, m+"quantity"); ok {
			e.quantity, _ = strconv.ParseFloat(v, 64)
		}
		v, _ := p.get(doc, m+"checked")
		e.checked = v == "true"
		pa.list = append(pa.list, e)
	}
	if v, ok := p.get(doc, "next"); ok {
		pa.nextID, _ = strconv.Atoi(v)
	}
	return pa, nil
}

func (p *Plugin) savePantry(pa *pantry) error {
	o := append([]byte(nil), `{"items":[`...)
	for i, it := range pa.items {
		if i > 0 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"name":`...), it.name)
		o = appendStr(append(o, `,"level":`...), it.level)
		if it.count >= 0 {
			o = strconv.AppendInt(append(o, `,"count":`...), int64(it.count), 10)
		}
		o = optStr(o, "store", it.store)
		o = optStr(o, "good_until", it.goodUntil)
		o = optStr(o, "note", it.note)
		if it.used {
			o = append(o, `,"used":true`...)
		}
		o = append(o, '}')
	}
	o = append(o, `],"list":[`...)
	for i, e := range pa.list {
		if i > 0 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"id":`...), e.id)
		o = appendStr(append(o, `,"name":`...), e.name)
		if e.quantity > 0 {
			o = strconv.AppendFloat(append(o, `,"quantity":`...), e.quantity, 'f', -1, 64)
		}
		o = optStr(o, "note", e.note)
		if e.checked {
			o = append(o, `,"checked":true`...)
		}
		o = append(o, '}')
	}
	o = strconv.AppendInt(append(o, `],"next":`...), int64(pa.nextID), 10)
	return p.H.DataSet(pantryFile, append(o, '}'))
}

func optStr(o []byte, k, v string) []byte {
	if v == "" {
		return o
	}
	return appendStr(append(append(append(o, ',', '"'), k...), '"', ':'), v)
}

func (pa *pantry) find(name string) int {
	k := key(name)
	for i, it := range pa.items {
		if key(it.name) == k {
			return i
		}
	}
	return -1
}

func short(level string) bool { return level == "low" || level == "out" }

// note: kitchen_note {"name", "level", "count", "store", "good_until", "note"}: the person's report of what is in
// ("we're out of eggs", "the chicken is good until Friday"). A level is one of a home's words; a count of 0 is out. A
// report replaces the last; what was not said of it stays. Her own observation after cooking (used) ends with it.
func (p *Plugin) note(args []byte) error {
	if !p.ownStock() {
		return errors.New("what is in is kept by the person's Grocy: say it there, or take Grocy off the kitchen plugin's card")
	}
	name := p.str(args, "name")
	if name == "" || len(name) > 80 {
		return errors.New("name: what it is, in the person's words")
	}
	level := strings.ToLower(p.str(args, "level"))
	if level != "" && !contains(levels, level) {
		return errors.New("level: one of plenty, some, low, out")
	}
	count := -1
	if v := p.str(args, "count"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f > 10000 {
			return errors.New("count: how many, a number")
		}
		count = int(f)
	}
	store := strings.ToLower(p.str(args, "store"))
	good := p.str(args, "good_until")
	if good != "" {
		if _, err := time.Parse("2006-01-02", good); err != nil {
			return errors.New("good_until: a day, YYYY-MM-DD")
		}
	}
	if level == "" && count < 0 && good == "" && store == "" {
		return errors.New("what of it: a level (plenty, some, low, out), how many, where it is kept, or until when it is good")
	}
	pa, err := p.loadPantry()
	if err != nil {
		return err
	}
	i := pa.find(name)
	if i < 0 {
		pa.items = append(pa.items, foodItem{name: strings.ToLower(name), count: -1})
		i = len(pa.items) - 1
	}
	it := &pa.items[i]
	was := it.level
	if count >= 0 {
		it.count = count
		if level == "" {
			level = "some"
			if count == 0 {
				level = "out"
			}
		}
	} else if level != "" {
		it.count = -1 // a level said anew: the old count no longer holds
	}
	if level != "" {
		it.level, it.used = level, false
	}
	if store != "" {
		it.store = store
	}
	if good != "" {
		it.goodUntil = good
	}
	if n := p.str(args, "note"); n != "" {
		it.note = clip(n, 120)
	}
	if err := p.savePantry(pa); err != nil {
		return err
	}
	o := appendStr(append(p.out[:0], `{"noted":`...), it.name)
	o = optStr(o, "level", it.level)
	o = optStr(o, "store", it.store)
	if short(it.level) && !short(was) {
		o = append(o, `,"short":true`...)
	}
	o = appendStr(append(o, `,"source":`...), ownSource)
	p.out = append(o, '}')
	return nil
}

// ownStock: kitchen_stock from her own store, in Grocy's shape: {"stock": [{product, level, count, store,
// good_until, may_be}], "short": [{product, level}], "due": [{product, good_until}], "source"}. may_be: her own
// observation after cooking, not the person's word.
func (p *Plugin) ownStockRead(args []byte) error {
	words := key(p.str(args, "words"))
	pa, err := p.loadPantry()
	if err != nil {
		return err
	}
	match := func(n string) bool { return words == "" || strings.Contains(key(n), words) }
	today := p.H.Now().Format("2006-01-02")
	soon := p.H.Now().AddDate(0, 0, soonDays).Format("2006-01-02")
	o := append(p.out[:0], `{"stock":[`...)
	k := 0
	for _, it := range pa.items {
		if !match(it.name) {
			continue
		}
		if k++; k > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"product":`...), it.name)
		o = optStr(o, "level", it.level)
		if it.count >= 0 {
			o = strconv.AppendInt(append(o, `,"count":`...), int64(it.count), 10)
		}
		o = optStr(o, "store", it.store)
		o = optStr(o, "good_until", it.goodUntil)
		if it.used {
			o = append(o, `,"may_be":"lower: used in a recipe cooked, not said"`...)
		}
		o = append(o, '}')
	}
	o = append(o, `],"short":[`...)
	k = 0
	for _, it := range pa.items {
		if !match(it.name) || !short(it.level) {
			continue
		}
		if k++; k > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"product":`...), it.name)
		o = appendStr(append(o, `,"level":`...), it.level)
		o = append(o, '}')
	}
	o = append(o, `],"due":[`...)
	k = 0
	for _, it := range pa.items {
		if !match(it.name) || it.goodUntil == "" || it.goodUntil > soon || it.level == "out" {
			continue
		}
		if k++; k > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"product":`...), it.name)
		o = appendStr(append(o, `,"good_until":`...), it.goodUntil)
		if it.goodUntil < today {
			o = append(o, `,"past":true`...)
		}
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), ownSource)
	p.out = append(o, '}')
	return nil
}

// used: a recipe cooked to its end lowers what it used one level (plenty→some→low), her observation, said "may be
// low"; staples, and what she was never told of, stay as they are. The names lowered, those now short first.
func (p *Plugin) used(lines []string) ([]string, error) {
	pa, err := p.loadPantry()
	if err != nil {
		return nil, err
	}
	var low, lower []string
	for _, l := range lines {
		in := parseLine(l, p.kitchen.staples)
		if in.Staple {
			continue
		}
		for i := range pa.items {
			it := &pa.items[i]
			if !sameFood(it.name, in.Name) || it.level == "" || short(it.level) {
				continue
			}
			switch it.level {
			case "plenty":
				it.level = "some"
				lower = append(lower, it.name)
			case "some":
				it.level = "low"
				low = append(low, it.name)
			}
			it.used = true
			if it.count > 0 && in.Unit == "" && in.Quantity > 0 {
				it.count = max(it.count-int(in.Quantity), 0)
			}
		}
	}
	if len(low)+len(lower) == 0 {
		return nil, nil
	}
	return append(low, lower...), p.savePantry(pa)
}

// sameFood: a stored name and an ingredient's name are the same food (one's words all in the other's: "eggs" and
// "large eggs").
func sameFood(stored, named string) bool {
	a, b := strings.Fields(key(stored)), strings.Fields(key(named))
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	for _, w := range a {
		found := false
		for _, v := range b {
			if key(v) == key(w) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// ── its own shopping list (when neither Mealie nor Grocy keeps one) ──

func (p *Plugin) ownItems() error {
	pa, err := p.loadPantry()
	if err != nil {
		return err
	}
	o := appendStr(append(p.out[:0], `{"list":`...), ownList)
	o = append(o, `,"items":[`...)
	for i, e := range pa.list {
		if i > 0 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"id":`...), e.id)
		o = appendStr(append(o, `,"name":`...), e.name)
		if e.quantity > 0 {
			o = strconv.AppendFloat(append(o, `,"quantity":`...), e.quantity, 'f', -1, 64)
		}
		o = optStr(o, "note", e.note)
		if e.checked {
			o = append(o, `,"checked":true`...)
		}
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), ownSource)
	p.out = append(o, '}')
	return nil
}

// ownAdd: an entry on its own list; one already there and not yet bought is not added twice.
func (p *Plugin) ownAdd(args []byte) error {
	name := p.str(args, "name")
	if name == "" || len(name) > 80 {
		return errors.New("name: what, in the person's words")
	}
	var q float64
	if v := p.str(args, "quantity"); v != "" {
		q, _ = strconv.ParseFloat(v, 64)
	}
	name, q = listEntry(name, q) // "two lemons": lemons, 2
	pa, err := p.loadPantry()
	if err != nil {
		return err
	}
	for _, e := range pa.list {
		if !e.checked && key(e.name) == key(name) {
			p.ownDone(name + " is already on the shopping list")
			return nil
		}
	}
	e := entry{id: strconv.Itoa(pa.nextID), name: name, note: clip(p.str(args, "note"), 120), quantity: q}
	pa.nextID++
	pa.list = append(pa.list, e)
	if err := p.savePantry(pa); err != nil {
		return err
	}
	p.ownDone("added " + name + " to the shopping list")
	return nil
}

// ownRemove: an entry checked off (bought, or no longer wanted). Bought: the food of that name is back (some),
// as the person would say "I bought milk".
func (p *Plugin) ownRemove(args []byte) error {
	id := p.str(args, "item")
	pa, err := p.loadPantry()
	if err != nil {
		return err
	}
	for i := range pa.list {
		e := &pa.list[i]
		if e.id != id || e.checked {
			continue
		}
		e.checked = true
		what := "checked off " + e.name
		if j := pa.find(e.name); j >= 0 && short(pa.items[j].level) {
			pa.items[j].level, pa.items[j].used = "some", false
			what += "; " + pa.items[j].name + " is in again"
		}
		if err := p.savePantry(pa); err != nil {
			return err
		}
		p.ownDone(what)
		return nil
	}
	return errors.New("item: an unchecked item's id on the shopping list (kitchen_items)")
}

func (p *Plugin) ownDone(what string) {
	o := appendStr(append(p.out[:0], `{"done":`...), what)
	o = appendStr(append(o, `,"source":`...), ownSource)
	p.out = append(o, '}')
}

// ── a calorie estimate ──

// estimateTool: kitchen_estimate {"lines": [...], "servings"}: about how many calories, per serving and in all, and
// how it was reached; the lines it could not count named (partial). An estimate, never advice.
func (p *Plugin) estimateTool(args []byte) error {
	var lines []string
	for i, n := 0, p.count(args, "lines"); i < n && i < 80; i++ {
		if l, ok := p.get(args, "lines."+strconv.Itoa(i)); ok && strings.TrimSpace(l) != "" {
			lines = append(lines, clip(l, 200))
		}
	}
	if len(lines) == 0 {
		return errors.New("lines: the recipe's ingredient lines, as written")
	}
	servings := p.kitchen.household
	if v := p.str(args, "servings"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 100 {
			servings = n
		}
	}
	e := estimateOf(lines, servings, p.kitchen.staples)
	o := append(p.out[:0], `{"estimate":`...)
	if len(e.Counted) == 0 {
		o = appendStr(o, "none: no line has a weight and a food I know")
	} else {
		o = appendStr(o, "about "+about(e.PerServing)+" calories a serving ("+about(e.Calories)+" in all, "+
			strconv.Itoa(e.Servings)+" servings)")
		o = strconv.AppendFloat(append(o, `,"calories":`...), float64(int(e.Calories+0.5)), 'f', -1, 64)
		o = strconv.AppendFloat(append(o, `,"per_serving":`...), float64(int(e.PerServing+0.5)), 'f', -1, 64)
	}
	o = appendStr(append(o, `,"basis":`...), "each line's weight (as written, or a usual weight for a piece or a "+
		"spoon) times a food energy table (USDA FoodData Central, rounded): an estimate, not advice")
	o = append(o, `,"partial":[`...)
	for i, l := range e.Partial {
		if i > 0 {
			o = append(o, ',')
		}
		o = appendStr(o, l)
	}
	o = appendStr(append(o, `],"source":`...), ownSource)
	p.out = append(o, '}')
	return nil
}
