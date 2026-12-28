package plugin

import (
	"errors"
	"strconv"
	"strings"
)

// Recipes found, not typed (docs/design/KITCHEN.md 2, s-e9fa3bef): a recipe page by its address, read from the page's
// own schema.org Recipe (its JSON-LD), and the ones the person keeps, in its data folder (recipes.json). A page with no
// such recipe is refused in words; reading one without it is her extract facility's (step 2c), not guesswork here.

const (
	recipesFile = "recipes.json"
	maxKept     = 200
)

type recipe struct {
	id, name, servings, cuisine, link string
	minutes                           int
	ingredients, steps                []string
}

// page: kitchen_page {"url"}: the page's own recipe, held as the last one read (kitchen_keep keeps it).
func (p *Plugin) page(args []byte) error {
	u := p.str(args, "url")
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") || len(u) > 400 || strings.ContainsAny(u, " \n\r\t") {
		return errors.New("url: a recipe page's address, http(s)")
	}
	st, n, err := p.H.HTTP([]byte("GET "+u+"\nAccept: text/html\n\n"), p.buf)
	if err != nil {
		return errors.New("the page did not answer: " + err.Error())
	}
	if st == 401 || st == 402 || st == 403 || st == 429 { // a site that refuses programs: another site's page will do
		return errors.New("the page answered " + strconv.Itoa(st) + ": " + hostOf(u) + " does not let a program read its pages; take another result's page, from another site")
	}
	if st < 200 || st > 299 {
		return errors.New("the page answered " + strconv.Itoa(st))
	}
	r, ok := p.ldRecipe(p.buf[:n])
	if !ok {
		return errors.New("that page has no recipe I can read (no schema.org Recipe on it); take another result's page")
	}
	r.link = u
	kept, _, err := p.loadRecipes()
	if err != nil {
		return err
	}
	if err := p.saveRecipes(kept, &r); err != nil {
		return err
	}
	p.out = p.recipeJSON(append(p.out[:0], `{"recipe":`...), r, false)
	p.out = appendStr(append(p.out, `,"source":`...), "the page's own recipe (schema.org), "+hostOf(u))
	p.out = append(p.out, '}')
	return nil
}

// ldRecipe: the first schema.org Recipe in a page's JSON-LD (an object, an array, or an @graph).
func (p *Plugin) ldRecipe(html []byte) (recipe, bool) {
	low := strings.ToLower(string(html))
	for at := 0; ; {
		i := strings.Index(low[at:], "application/ld+json")
		if i < 0 {
			return recipe{}, false
		}
		i += at
		gt := strings.IndexByte(low[i:], '>')
		if gt < 0 {
			return recipe{}, false
		}
		start := i + gt + 1
		end := strings.Index(low[start:], "</script")
		if end < 0 {
			return recipe{}, false
		}
		at = start + end
		doc := []byte(strings.TrimSpace(string(html[start : start+end])))
		doc = []byte(strings.TrimSuffix(strings.TrimPrefix(string(doc), "<![CDATA["), "]]>"))
		for _, path := range p.recipeNodes(doc) {
			if r, ok := p.readRecipe(doc, path); ok {
				return r, true
			}
		}
	}
}

// recipeNodes: where in a JSON-LD document a Recipe is ("" the document, "3." a member, "@graph.2.").
func (p *Plugin) recipeNodes(doc []byte) []string {
	isRecipe := func(path string) bool {
		t, _ := p.get(doc, path+"@type")
		return t == "Recipe" || strings.Contains(t, `"Recipe"`)
	}
	var out []string
	if isRecipe("") {
		out = append(out, "")
	}
	for _, base := range []string{"", "@graph."} {
		for i, n := 0, p.count(doc, strings.TrimSuffix(base, ".")); i < n && i < 60; i++ {
			if path := base + strconv.Itoa(i) + "."; isRecipe(path) {
				out = append(out, path)
			}
		}
	}
	return out
}

func (p *Plugin) readRecipe(doc []byte, at string) (recipe, bool) {
	var r recipe
	r.name, _ = p.get(doc, at+"name")
	r.name = clip(strings.TrimSpace(r.name), 120)
	if y, ok := p.get(doc, at+"recipeYield"); ok {
		if p.count(doc, at+"recipeYield") > 0 {
			y, _ = p.get(doc, at+"recipeYield.0")
		}
		r.servings = clip(strings.TrimSpace(y), 40)
	}
	for _, k := range []string{"totalTime", "cookTime", "prepTime"} {
		if v, ok := p.get(doc, at+k); ok {
			if m := isoMinutes(v); m > 0 {
				r.minutes = m
				break
			}
		}
	}
	if c, ok := p.get(doc, at+"recipeCuisine"); ok {
		if p.count(doc, at+"recipeCuisine") > 0 {
			c, _ = p.get(doc, at+"recipeCuisine.0")
		}
		r.cuisine = clip(c, 60)
	}
	for i, n := 0, p.count(doc, at+"recipeIngredient"); i < n && i < 60; i++ {
		if v, _ := p.get(doc, at+"recipeIngredient."+strconv.Itoa(i)); strings.TrimSpace(v) != "" {
			r.ingredients = append(r.ingredients, clip(strings.TrimSpace(v), 200))
		}
	}
	r.steps = p.steps(doc, at+"recipeInstructions", 0)
	return r, r.name != "" && len(r.ingredients) > 0
}

// steps: a recipe's instructions: a text, texts, HowToSteps ({text}), or HowToSections of them.
func (p *Plugin) steps(doc []byte, path string, depth int) []string {
	var out []string
	n := p.count(doc, path)
	if n == 0 {
		if v, ok := p.get(doc, path); ok && !strings.HasPrefix(v, "{") {
			for _, l := range strings.Split(v, "\n") {
				if l = strings.TrimSpace(l); l != "" {
					out = append(out, clip(l, 600))
				}
			}
		} else if t, ok := p.get(doc, path+".text"); ok && strings.TrimSpace(t) != "" {
			out = append(out, clip(strings.TrimSpace(t), 600))
		}
		return out
	}
	for i := 0; i < n && len(out) < 40; i++ {
		m := path + "." + strconv.Itoa(i)
		if t, ok := p.get(doc, m+".text"); ok && strings.TrimSpace(t) != "" {
			out = append(out, clip(strings.TrimSpace(t), 600))
		} else if depth < 2 && p.count(doc, m+".itemListElement") > 0 {
			out = append(out, p.steps(doc, m+".itemListElement", depth+1)...)
		} else if v, ok := p.get(doc, m); ok && !strings.HasPrefix(v, "{") && strings.TrimSpace(v) != "" {
			out = append(out, clip(strings.TrimSpace(v), 600))
		}
	}
	return out
}

// isoMinutes: an ISO 8601 duration's minutes ("PT1H30M" 90, "P0DT45M" 45); 0: not one.
func isoMinutes(s string) int {
	s = strings.ToUpper(strings.TrimSpace(s))
	if !strings.HasPrefix(s, "P") {
		return 0
	}
	total, num := 0, 0
	inTime := false
	for _, c := range s[1:] {
		switch {
		case c >= '0' && c <= '9':
			num = num*10 + int(c-'0')
		case c == 'T':
			inTime = true
		case c == 'D':
			total += num * 24 * 60
			num = 0
		case c == 'H' && inTime:
			total += num * 60
			num = 0
		case c == 'M' && inTime:
			total += num
			num = 0
		case c == 'S' && inTime:
			num = 0
		default:
			return 0
		}
	}
	return total
}

func hostOf(u string) string {
	h := u[strings.Index(u, "//")+2:]
	if i := strings.IndexAny(h, "/?#"); i >= 0 {
		h = h[:i]
	}
	return strings.TrimPrefix(h, "www.")
}

// ── the kept recipes (recipes.json: {"kept": [...], "last": {...}}) ──

func (p *Plugin) loadRecipes() ([]recipe, *recipe, error) {
	n, err := p.H.DataGet(recipesFile, p.aux)
	if err != nil {
		return nil, nil, errors.New("its recipes could not be read: " + err.Error())
	}
	if n == 0 {
		return nil, nil, nil
	}
	doc := append([]byte(nil), p.aux[:n]...)
	read := func(at string) recipe {
		var r recipe
		r.id, _ = p.get(doc, at+"id")
		r.name, _ = p.get(doc, at+"name")
		r.servings, _ = p.get(doc, at+"servings")
		r.cuisine, _ = p.get(doc, at+"cuisine")
		r.link, _ = p.get(doc, at+"link")
		m, _ := p.get(doc, at+"minutes")
		r.minutes, _ = strconv.Atoi(m)
		for i, k := 0, p.count(doc, at+"ingredients"); i < k; i++ {
			v, _ := p.get(doc, at+"ingredients."+strconv.Itoa(i))
			r.ingredients = append(r.ingredients, v)
		}
		for i, k := 0, p.count(doc, at+"steps"); i < k; i++ {
			v, _ := p.get(doc, at+"steps."+strconv.Itoa(i))
			r.steps = append(r.steps, v)
		}
		return r
	}
	var kept []recipe
	for i, k := 0, p.count(doc, "kept"); i < k; i++ {
		kept = append(kept, read("kept."+strconv.Itoa(i)+"."))
	}
	var last *recipe
	if _, ok := p.get(doc, "last.name"); ok {
		l := read("last.")
		last = &l
	}
	return kept, last, nil
}

func (p *Plugin) saveRecipes(kept []recipe, last *recipe) error {
	o := append([]byte(nil), `{"kept":[`...)
	for i, r := range kept {
		if i > 0 {
			o = append(o, ',')
		}
		o = p.recipeJSON(o, r, true)
	}
	o = append(o, ']')
	if last != nil {
		o = p.recipeJSON(append(o, `,"last":`...), *last, true)
	}
	return p.H.DataSet(recipesFile, append(o, '}'))
}

func (p *Plugin) recipeJSON(o []byte, r recipe, _ bool) []byte {
	o = append(o, '{')
	if r.id != "" {
		o = appendStr(append(o, `"id":`...), r.id)
		o = append(o, ',')
	}
	o = appendStr(append(o, `"name":`...), r.name)
	o = optStr(o, "servings", r.servings)
	if r.minutes > 0 {
		o = strconv.AppendInt(append(o, `,"minutes":`...), int64(r.minutes), 10)
	}
	o = optStr(o, "cuisine", r.cuisine)
	o = optStr(o, "link", r.link)
	for _, l := range []struct {
		k  string
		vs []string
	}{{"ingredients", r.ingredients}, {"steps", r.steps}} {
		o = append(append(append(o, `,"`...), l.k...), `":[`...)
		for i, v := range l.vs {
			if i > 0 {
				o = append(o, ',')
			}
			o = appendStr(o, v)
		}
		o = append(o, ']')
	}
	return append(o, '}')
}

// keep: kitchen_keep {}: the recipe last read from a page, kept (a recipe already kept by its link: kept once).
func (p *Plugin) keep(args []byte) error {
	kept, last, err := p.loadRecipes()
	if err != nil {
		return err
	}
	if last == nil {
		return errors.New("no recipe read to keep: find one first (web_search for recipe pages), read a result's page (kitchen_page with its url), then keep it")
	}
	for _, r := range kept {
		if r.link == last.link {
			p.ownDone(r.name + " is kept already")
			return nil
		}
	}
	if len(kept) >= maxKept {
		return errors.New("its recipes are full (" + strconv.Itoa(maxKept) + "): forget one first")
	}
	next := 1
	for _, r := range kept {
		if n, _ := strconv.Atoi(r.id); n >= next {
			next = n + 1
		}
	}
	r := *last
	r.id = strconv.Itoa(next)
	kept = append(kept, r)
	if err := p.saveRecipes(kept, last); err != nil {
		return err
	}
	p.ownDone("kept " + r.name)
	return nil
}

// forget: kitchen_forget {"recipe": its id or its name}: a kept recipe taken away.
func (p *Plugin) forget(args []byte) error {
	kept, last, err := p.loadRecipes()
	if err != nil {
		return err
	}
	i := p.keptOne(kept, p.str(args, "recipe"))
	if i < 0 {
		return errors.New("recipe: a kept recipe's id or name (kitchen_recipes)")
	}
	name := kept[i].name
	kept = append(kept[:i], kept[i+1:]...)
	if err := p.saveRecipes(kept, last); err != nil {
		return err
	}
	p.ownDone("forgot " + name)
	return nil
}

func (p *Plugin) keptOne(kept []recipe, w string) int {
	if w == "" {
		return -1
	}
	for i, r := range kept {
		if r.id == w {
			return i
		}
	}
	k := key(w)
	for i, r := range kept {
		if strings.Contains(key(r.name), k) {
			return i
		}
	}
	return -1
}

// ownRecipes: kitchen_recipes: the kept ones, by words.
func (p *Plugin) ownRecipes(args []byte) error {
	kept, _, err := p.loadRecipes()
	if err != nil {
		return err
	}
	w := key(p.str(args, "words"))
	o := append(p.out[:0], `{"recipes":[`...)
	k := 0
	for _, r := range kept {
		if w != "" && !strings.Contains(key(r.name+" "+r.cuisine+" "+strings.Join(r.ingredients, " ")), w) {
			continue
		}
		if k++; k > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"id":`...), r.id)
		o = appendStr(append(o, `,"name":`...), r.name)
		if r.minutes > 0 {
			o = strconv.AppendInt(append(o, `,"minutes":`...), int64(r.minutes), 10)
		}
		o = optStr(o, "link", r.link)
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), ownSource)
	p.out = append(o, '}')
	return nil
}

// ownRecipe: kitchen_recipe: a kept recipe whole (its id or name), with what of it is out in her store
// (staples never) and a calorie estimate a serving; for servings or times asked, its ingredients scaled (scale.go).
func (p *Plugin) ownRecipe(args []byte) error {
	kept, _, err := p.loadRecipes()
	if err != nil {
		return err
	}
	i := p.keptOne(kept, p.str(args, "recipe"))
	if i < 0 {
		return errors.New("recipe: a kept recipe's id or name (kitchen_recipes)")
	}
	r := kept[i]
	pa, err := p.loadPantry()
	if err != nil {
		return err
	}
	var missing []string
	for _, l := range r.ingredients {
		in := parseLine(l, p.kitchen.staples)
		if in.Staple {
			continue
		}
		for _, it := range pa.items {
			if it.level == "out" && sameFood(it.name, in.Name) {
				missing = append(missing, l)
				break
			}
		}
	}
	shown := r
	servings, _ := strconv.ParseFloat(p.str(args, "servings"), 64)
	times, _ := strconv.ParseFloat(p.str(args, "times"), 64)
	f := 1.0
	if servings > 0 || times > 0 {
		f = scaleFactor(servings, times, r.servings, p.kitchen.household)
		shown.ingredients = make([]string, len(r.ingredients))
		for j, l := range r.ingredients {
			shown.ingredients[j] = scaleLine(l, f)
		}
	}
	o := p.recipeJSON(append(p.out[:0], `{"recipe":`...), shown, false)
	if f != 1 {
		said := "×" + amount(f, "") + " its own quantities"
		if servings > 0 && times <= 0 {
			said = "for " + trim(servings, 1) + " (written for " + strconv.Itoa(servingsOf(r.servings, p.kitchen.household)) + "): ×" + trim(f, 2)
		}
		o = appendStr(append(o, `,"scaled":`...), said+"; its steps keep the recipe's own quantities")
	}
	o = append(o, `,"missing":[`...)
	for j, m := range missing {
		if j > 0 {
			o = append(o, ',')
		}
		o = appendStr(o, m)
	}
	o = append(o, ']')
	e := estimateOf(r.ingredients, servingsOf(r.servings, p.kitchen.household), p.kitchen.staples)
	if len(e.Counted) > 0 {
		o = appendStr(append(o, `,"estimate":`...), "about "+about(e.PerServing)+" calories a serving (an estimate)")
	}
	o = appendStr(append(o, `,"source":`...), ownSource)
	p.out = append(o, '}')
	return nil
}

// servingsOf: a yield's number ("4 servings" 4), else the household's.
func servingsOf(y string, household int) int {
	for _, w := range strings.Fields(y) {
		if n, err := strconv.Atoi(w); err == nil && n > 0 && n < 100 {
			return n
		}
	}
	return household
}
