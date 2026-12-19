package plugin

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Mealie's API (its households' shopping lists, its recipes, its meal plans), as Mealie 2 and 3 serve it.

const mealieSource = "Mealie (the person's own)"

// lists: kitchen_lists → {"lists": [{id, name, source}]}: Mealie's shopping lists and Grocy's, each service the
// person set up.
func (p *Plugin) lists() error {
	o := append(p.out[:0], `{"lists":[`...)
	if p.ownLists() { // neither Mealie nor Grocy: its own list, one
		o = p.listLine(o, ownList, "Shopping list", ownSource)
		p.out = append(o, ']', '}')
		return nil
	}
	if p.mealie.on() {
		doc, err := p.ask(p.mealie, "GET", "/api/households/shopping/lists?page=1&perPage=50&orderBy=name&orderDirection=asc", nil, p.buf)
		if err != nil {
			return err
		}
		for i, n := 0, p.count(doc, "items"); i < n; i++ {
			m := "items." + strconv.Itoa(i) + "."
			id, _ := p.get(doc, m+"id")
			name, _ := p.get(doc, m+"name")
			o = p.listLine(o, "mealie:"+id, name, "Mealie")
		}
	}
	if p.grocy.on() {
		doc, err := p.ask(p.grocy, "GET", "/api/objects/shopping_lists", nil, p.buf)
		if err != nil {
			return err
		}
		for i, n := 0, p.count(doc, ""); i < n; i++ {
			m := strconv.Itoa(i) + "."
			id, _ := p.get(doc, m+"id")
			name, _ := p.get(doc, m+"name")
			o = p.listLine(o, "grocy:"+id, name, "Grocy")
		}
	}
	p.out = append(o, ']', '}')
	return nil
}

func (p *Plugin) listLine(o []byte, id, name, src string) []byte {
	if o[len(o)-1] != '[' {
		o = append(o, ',')
	}
	o = appendStr(append(o, `{"id":`...), id)
	o = appendStr(append(o, `,"name":`...), name)
	o = appendStr(append(o, `,"source":`...), src)
	return append(o, '}')
}

// items: kitchen_items {"list"} → {"list", "items": [{id, name, quantity, note, checked, recipes}], "source"}.
func (p *Plugin) items(args []byte) error {
	s, id, err := p.listOf(args)
	if err != nil {
		return err
	}
	if s.name == "Grocy" {
		return p.grocyItems(id)
	}
	if !isID(id) {
		return errors.New("list: not a Mealie list's id")
	}
	doc, err := p.ask(s, "GET", "/api/households/shopping/lists/"+id, nil, p.buf)
	if err != nil {
		return err
	}
	name, _ := p.get(doc, "name")
	o := appendStr(append(p.out[:0], `{"list":`...), name)
	o = append(o, `,"items":[`...)
	for i, n := 0, p.count(doc, "listItems"); i < n; i++ {
		m := "listItems." + strconv.Itoa(i) + "."
		if i > 0 {
			o = append(o, ',')
		}
		iid, _ := p.get(doc, m+"id")
		o = appendStr(append(o, `{"id":`...), iid)
		label, _ := p.get(doc, m+"display")
		if label == "" {
			label, _ = p.get(doc, m+"food.name")
		}
		if label == "" {
			label, _ = p.get(doc, m+"note")
		}
		o = appendStr(append(o, `,"name":`...), label)
		o = p.num(o, doc, m+"quantity", "quantity")
		o = p.field(o, doc, m+"unit.name", "unit")
		if v, _ := p.get(doc, m+"checked"); v == "true" {
			o = append(o, `,"checked":true`...)
		}
		if k := p.count(doc, m+"recipeReferences"); k > 0 {
			o = strconv.AppendInt(append(o, `,"from_recipes":`...), int64(k), 10)
		}
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), mealieSource)
	p.out = append(o, '}')
	return nil
}

// add: kitchen_add {"list", "name", "quantity", "note"}: an entry on a list (the deed add entry).
func (p *Plugin) add(args []byte) error {
	s, id, err := p.listOf(args)
	if err != nil {
		return err
	}
	name := p.str(args, "name")
	if name == "" {
		return errors.New("name: what goes on the list")
	}
	q := 1.0
	if v := p.str(args, "quantity"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			q = f
		}
	}
	name, q = listEntry(name, q) // "two lemons": lemons, 2 (Mealie's and Grocy's lists as its own)
	note := p.str(args, "note")
	if s.name == "Grocy" {
		return p.grocyAdd(id, name, q, note)
	}
	if !isID(id) {
		return errors.New("list: not a Mealie list's id")
	}
	text := name
	if note != "" {
		text += " (" + note + ")"
	}
	b := appendStr([]byte(`{"shoppingListId":`), id)
	b = appendStr(append(b, `,"note":`...), text)
	b = strconv.AppendFloat(append(b, `,"quantity":`...), q, 'f', -1, 64)
	b = append(b, `,"checked":false}`...)
	if _, err := p.ask(s, "POST", "/api/households/shopping/items", b, p.buf); err != nil {
		return err
	}
	p.done(s, "added "+name+" to the list")
	return nil
}

// remove: kitchen_remove {"list", "item"}: an entry checked off (the deed remove entry): Mealie's kept as it is,
// only checked; Grocy's marked done.
func (p *Plugin) remove(args []byte) error {
	s, _, err := p.listOf(args)
	if err != nil {
		return err
	}
	item := p.str(args, "item")
	if !isID(item) {
		return errors.New("item: an item's id from kitchen_items")
	}
	if s.name == "Grocy" {
		return p.grocyDone(item)
	}
	doc, err := p.ask(s, "GET", "/api/households/shopping/items/"+item, nil, p.buf)
	if err != nil {
		return err
	}
	name, _ := p.get(doc, "display")
	if v, _ := p.get(doc, "checked"); v == "true" {
		p.done(s, name+" was checked off already")
		return nil
	}
	body := checkedOff(doc)
	if body == nil {
		return errors.New("Mealie's item does not say whether it is checked")
	}
	if _, err := p.ask(s, "PUT", "/api/households/shopping/items/"+item, body, p.aux); err != nil {
		return err
	}
	p.done(s, "checked off "+name)
	return nil
}

// checkedOff: the item as Mealie gave it, checked (everything else of it kept: its food, unit, label, the recipes that
// asked for it); nil when it has no top-level "checked":false.
func checkedOff(doc []byte) []byte {
	depth, inStr, esc := 0, false, false
	key := []byte(`"checked":false`)
	for i := 0; i < len(doc); i++ {
		c := doc[i]
		switch {
		case esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case c == '"' && depth == 1 && !inStr && bytes.HasPrefix(doc[i:], key):
			out := append(append(append([]byte(nil), doc[:i]...), `"checked":true`...), doc[i+len(key):]...)
			return out
		case c == '"':
			inStr = !inStr
		case !inStr && (c == '{' || c == '['):
			depth++
		case !inStr && (c == '}' || c == ']'):
			depth--
		}
	}
	return nil
}

// recipes: kitchen_recipes {"words", "top"} → {"recipes": [{id, slug, name, description, minutes, servings}]}.
func (p *Plugin) recipes(args []byte) error {
	w := p.str(args, "words")
	u := "/api/recipes?page=1&perPage=" + strconv.Itoa(p.top(args, 5, 20)) + "&orderBy=name&orderDirection=asc"
	if w != "" {
		u += "&search=" + queryEscape(w)
	}
	doc, err := p.ask(p.mealie, "GET", u, nil, p.buf)
	if err != nil {
		return err
	}
	o := append(p.out[:0], `{"recipes":[`...)
	for i, n := 0, p.count(doc, "items"); i < n; i++ {
		m := "items." + strconv.Itoa(i) + "."
		if i > 0 {
			o = append(o, ',')
		}
		id, _ := p.get(doc, m+"id")
		o = appendStr(append(o, `{"id":`...), id)
		o = p.field(o, doc, m+"slug", "slug")
		o = p.field(o, doc, m+"name", "name")
		if v, ok := p.get(doc, m+"description"); ok && v != "" {
			o = appendStr(append(o, `,"description":`...), clip(v, 200))
		}
		o = p.field(o, doc, m+"totalTime", "time")
		o = p.field(o, doc, m+"recipeYield", "servings")
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), mealieSource)
	p.out = append(o, '}')
	return nil
}

// recipe: kitchen_recipe {"recipe": its slug} → {name, servings, time, ingredients, steps, link, "source"}.
func (p *Plugin) recipe(args []byte) error {
	slug := p.str(args, "recipe")
	if !isID(slug) {
		return errors.New("recipe: a recipe's slug from kitchen_recipes")
	}
	doc, err := p.ask(p.mealie, "GET", "/api/recipes/"+slug, nil, p.buf)
	if err != nil {
		return err
	}
	o := append(p.out[:0], '{')
	id, _ := p.get(doc, "id")
	o = appendStr(append(o, `"id":`...), id)
	o = p.field(o, doc, "name", "name")
	o = p.field(o, doc, "recipeYield", "servings")
	o = p.field(o, doc, "totalTime", "time")
	o = append(o, `,"ingredients":[`...)
	for i, n := 0, p.count(doc, "recipeIngredient"); i < n; i++ {
		m := "recipeIngredient." + strconv.Itoa(i) + "."
		v, _ := p.get(doc, m+"display")
		if v == "" {
			v, _ = p.get(doc, m+"note")
		}
		if i > 0 {
			o = append(o, ',')
		}
		o = appendStr(o, v)
	}
	o = append(o, `],"steps":[`...)
	for i, n := 0, min(p.count(doc, "recipeInstructions"), 30); i < n; i++ {
		v, _ := p.get(doc, "recipeInstructions."+strconv.Itoa(i)+".text")
		if i > 0 {
			o = append(o, ',')
		}
		o = appendStr(o, clip(v, 600))
	}
	o = append(o, ']')
	o = p.field(o, doc, "orgURL", "link")
	o = appendStr(append(o, `,"source":`...), mealieSource)
	p.out = append(o, '}')
	return nil
}

// recipeToList: kitchen_recipe_to_list {"recipe": its id, "list"}: a recipe's ingredients on a Mealie list (the
// deed add entry: one deed, its entries).
func (p *Plugin) recipeToList(args []byte) error {
	s, id, err := p.listOf(args)
	if err != nil {
		return err
	}
	if s.name != "Mealie" || !isID(id) {
		return errors.New("list: a Mealie list (a recipe's ingredients go on Mealie's lists)")
	}
	r := p.str(args, "recipe")
	if !isID(r) {
		return errors.New("recipe: a recipe's id from kitchen_recipes")
	}
	b := appendStr([]byte(`[{"recipeId":`), r)
	b = append(b, `,"recipeIncrementQuantity":1}]`...)
	if _, err := p.ask(s, "POST", "/api/households/shopping/lists/"+id+"/recipe", b, p.buf); err != nil {
		return err
	}
	p.done(s, "the recipe's ingredients are on the list")
	return nil
}

// week: kitchen_week {"from": a day, "days"} → {"meals": [{date, meal, title, recipe}]}.
func (p *Plugin) week(args []byte) error {
	from := p.H.Now()
	if v := p.str(args, "from"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return errors.New("from: a day as 2026-12-10")
		}
		from = t
	}
	days := 7
	if v := p.str(args, "days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			days = min(n, 31)
		}
	}
	to := from.AddDate(0, 0, days-1)
	doc, err := p.ask(p.mealie, "GET", "/api/households/mealplans?page=1&perPage=100&start_date="+from.Format("2006-01-02")+
		"&end_date="+to.Format("2006-01-02"), nil, p.buf)
	if err != nil {
		return err
	}
	o := append(p.out[:0], `{"meals":[`...)
	for i, n := 0, p.count(doc, "items"); i < n; i++ {
		m := "items." + strconv.Itoa(i) + "."
		if i > 0 {
			o = append(o, ',')
		}
		d, _ := p.get(doc, m+"date")
		o = appendStr(append(o, `{"date":`...), d)
		o = p.field(o, doc, m+"entryType", "meal")
		o = p.field(o, doc, m+"title", "title")
		o = p.field(o, doc, m+"recipe.name", "recipe")
		o = p.field(o, doc, m+"recipe.slug", "slug")
		if n, ok := p.get(doc, m+"recipe.name"); ok && n != "" { // name: what is planned, the recipe's name else the title
			o = appendStr(append(o, `,"name":`...), n)
		} else {
			o = p.field(o, doc, m+"title", "name")
		}
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), mealieSource)
	p.out = append(o, '}')
	return nil
}

var meals = []string{"breakfast", "lunch", "dinner", "side", "snack", "drink", "dessert"}

// plan: kitchen_plan {"date", "meal", "recipe": its id | "title"}: a meal on the week's plan (the deed set plan).
func (p *Plugin) plan(args []byte) error {
	d := p.str(args, "date")
	if _, err := time.Parse("2006-01-02", d); err != nil {
		return errors.New("date: a day as 2026-12-10")
	}
	meal := strings.ToLower(p.str(args, "meal"))
	if meal == "" {
		meal = "dinner"
	}
	ok := false
	for _, m := range meals {
		ok = ok || m == meal
	}
	if !ok {
		return errors.New("meal: one of " + strings.Join(meals, ", "))
	}
	r, title := p.str(args, "recipe"), p.str(args, "title")
	if r == "" && title == "" || r != "" && !isID(r) {
		return errors.New("recipe: a recipe's id from kitchen_recipes, or title: the meal in words")
	}
	b := appendStr([]byte(`{"date":`), d)
	b = appendStr(append(b, `,"entryType":`...), meal)
	if r != "" {
		b = appendStr(append(b, `,"recipeId":`...), r)
	}
	b = appendStr(append(b, `,"title":`...), title)
	b = append(b, '}')
	if _, err := p.ask(p.mealie, "POST", "/api/households/mealplans", b, p.buf); err != nil {
		return err
	}
	p.done(p.mealie, meal+" on "+d+" is planned")
	return nil
}
