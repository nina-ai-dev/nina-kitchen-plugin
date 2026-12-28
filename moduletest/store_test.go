package moduletest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// loadIn: the module on a data folder of the test's (to read its store back, and to load it again on the same).
func ownIn(t *testing.T, data, cfg string) *wasmplug.Plugin {
	t.Helper()
	if cfg != "" {
		os.WriteFile(filepath.Join(data, "config"), []byte(cfg), 0o600)
	}
	p, err := wasmplug.Load(context.Background(), wasm, wasmplug.Config{Name: "kitchen", Data: data, Out: &service{}, Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	return p
}

// A home with nothing set (KITCHEN.md scene 1): "we're out of eggs and the milk is low" is noted in her own store,
// kept across a restart; what runs short is both, what is in is all. A count of 0 is out. CONTROLS: a level that is
// none of a home's words, and a report of nothing, are refused and change nothing; old settings change nothing.
func TestHerOwnStoreKeepsWhatIsIn(t *testing.T) {
	data := t.TempDir()
	p := ownIn(t, data, "")
	a := call(t, p, "kitchen_note", `{"name": "eggs", "count": 0, "store": "fridge"}`)
	if a["noted"] != "eggs" || a["level"] != "out" || a["short"] != true {
		t.Fatalf("eggs: %s", js(a))
	}
	call(t, p, "kitchen_note", `{"name": "Milk", "level": "low", "store": "fridge"}`)
	call(t, p, "kitchen_note", `{"name": "rice", "level": "plenty", "store": "cupboard"}`)
	call(t, p, "kitchen_note", `{"name": "chicken", "level": "some", "good_until": "2026-12-20"}`)
	for _, bad := range []string{`{"name": "flour", "level": "a lot"}`, `{"name": "flour"}`, `{"level": "low"}`, `{"name": "x", "good_until": "Friday"}`} {
		if _, err := p.Tool(context.Background(), []byte("kitchen_note"), []byte(bad)); err == nil {
			t.Errorf("CONTROL: %s taken", bad)
		}
	}
	p = ownIn(t, data, "") // a restart: kept
	a = call(t, p, "kitchen_stock", `{}`)
	if got := js(a["short"]); got != `[{"level":"out","product":"eggs"},{"level":"low","product":"milk"}]` {
		t.Fatalf("short: %s", got)
	}
	if got := js(a["stock"]); !strings.Contains(got, `{"count":0,"level":"out","product":"eggs","store":"fridge"}`) ||
		!strings.Contains(got, `"product":"rice"`) || strings.Contains(got, "flour") {
		t.Fatalf("stock: %s", got)
	}
	if got := js(call(t, p, "kitchen_stock", `{"words": "egg"}`)["stock"]); got != `[{"count":0,"level":"out","product":"eggs","store":"fridge"}]` {
		t.Fatalf("narrowed: %s", got)
	}
	// CONTROL: a card filled in before 0.6.0 (Grocy's address and key): still her own store, the report kept
	g := ownIn(t, t.TempDir(), oldSettings)
	if _, err := g.Tool(context.Background(), []byte("kitchen_note"), []byte(`{"name": "eggs", "level": "out"}`)); err != nil {
		t.Errorf("CONTROL: not noted with old settings: %v", err)
	}
}

// Its own shopping list, one (scene 2), and bought (scene 8): milk checked off is in again, no longer short; the same
// thing is not put on twice. CONTROLS: an item that is not on it is refused; old settings (Mealie's) change nothing.
func TestItsOwnListAndBought(t *testing.T) {
	data := t.TempDir()
	p := ownIn(t, data, "")
	if got := js(call(t, p, "kitchen_lists", `{}`)["lists"]); got != `[{"id":"own:shopping","name":"Shopping list","source":"the person's own kitchen, kept by Nina (no server)"}]` {
		t.Fatalf("lists: %s", got)
	}
	call(t, p, "kitchen_note", `{"name": "milk", "level": "low"}`)
	for _, n := range []string{"flour", "lemons", "milk", "Lemons"} {
		call(t, p, "kitchen_add", `{"list": "own:shopping", "name": "`+n+`"}`)
	}
	items := call(t, p, "kitchen_items", `{"list": "own:shopping"}`)
	if got := js(items["items"]); got != `[{"id":"1","name":"flour"},{"id":"2","name":"lemons"},{"id":"3","name":"milk"}]` {
		t.Fatalf("items: %s", got)
	}
	a := call(t, p, "kitchen_remove", `{"list": "own:shopping", "item": "3"}`)
	if !strings.Contains(a["done"].(string), "milk is in again") {
		t.Fatalf("bought: %s", js(a))
	}
	if got := js(call(t, p, "kitchen_stock", `{}`)["short"]); got != `[]` {
		t.Fatalf("milk still short: %s", got)
	}
	if _, err := p.Tool(context.Background(), []byte("kitchen_remove"), []byte(`{"list": "own:shopping", "item": "3"}`)); err == nil {
		t.Error("CONTROL: checked off twice")
	}
	// CONTROL: a card filled in before 0.6.0 (Mealie's address and token): its own list, nothing of Mealie's
	m := ownIn(t, t.TempDir(), oldSettings)
	if got := js(call(t, m, "kitchen_lists", `{}`)["lists"]); !strings.Contains(got, "own:shopping") || strings.Contains(got, "mealie") {
		t.Fatalf("CONTROL: lists with old settings: %s", got)
	}
}

// A count in the name is the entry's quantity, on its own list as a person says it ("two lemons" is lemons, 2; "a dozen
// eggs" eggs, 12), and the same thing said again is not put on twice. CONTROL: a name with no count keeps no quantity.
func TestACountSaidInTheNameIsItsQuantity(t *testing.T) {
	p := ownIn(t, t.TempDir(), "")
	for _, n := range []string{"two lemons", "a dozen eggs", "oat milk", "lemons"} {
		call(t, p, "kitchen_add", `{"list": "own:shopping", "name": "`+n+`"}`)
	}
	if got := js(call(t, p, "kitchen_items", `{"list": "own:shopping"}`)["items"]); got != `[{"id":"1","name":"lemons","quantity":2},{"id":"2","name":"eggs","quantity":12},{"id":"3","name":"oat milk"}]` {
		t.Fatalf("items: %s", got)
	}
}

// How many calories: an estimate with its basis, per serving of the household (2 by default); a line it cannot
// count named. CONTROL: lines that name no food it knows: no estimate, said so.
func TestACalorieEstimateSaysItsBasis(t *testing.T) {
	p := ownIn(t, t.TempDir(), "")
	a := call(t, p, "kitchen_estimate", `{"lines": ["200 g spaghetti", "2 eggs", "50g parmesan", "100 g bacon", "salt and pepper to taste", "a dash of hot sauce"]}`)
	if a["estimate"] != "about 820 calories a serving (1640 in all, 2 servings)" || js(a["partial"]) != `["a dash of hot sauce"]` ||
		!strings.Contains(a["basis"].(string), "not advice") {
		t.Fatalf("estimate: %s", js(a))
	}
	if a := call(t, p, "kitchen_estimate", `{"lines": ["200 g spaghetti"], "servings": 4}`); a["per_serving"] != float64(186) {
		t.Errorf("four servings: %s", js(a))
	}
	a = call(t, p, "kitchen_estimate", `{"lines": ["some love", "a dash of mystery"]}`)
	if !strings.HasPrefix(a["estimate"].(string), "none") || a["calories"] != nil {
		t.Errorf("CONTROL: %s", js(a))
	}
}

// Cooking from her own store (a recipe kept from a page): what the person said is out is lacking (the rules
// refuse it and say so); in again, it is laid out; cooked to its end, what it used is lowered one level, her
// observation ("may be"), never the person's word. CONTROLS: a food she was never told of is not lacking; a cooking
// stopped (failed) lowers nothing.
func TestCookingFromHerOwnStore(t *testing.T) {
	p, _, _ := kitchenWith(t, false)
	call(t, p, "kitchen_note", `{"name": "eggs", "level": "out"}`)
	if a := readings(t, p, "COOK", "eggs"); a.Atoms[0] != "lacking_some" || a.Values["item"] != "eggs" {
		t.Fatalf("eggs out: %+v", a)
	}
	if a := readings(t, p, "COOK", "pasta"); a.Atoms[0] != "laid_out" { // CONTROL: nothing of it was said to be out
		t.Fatalf("CONTROL: pasta, never told of: %+v", a)
	}
	call(t, p, "kitchen_note", `{"name": "eggs", "level": "some"}`)
	if a := readings(t, p, "COOK", "eggs"); a.Atoms[0] != "laid_out" {
		t.Fatalf("eggs in: %+v", a)
	}
	tell(t, p, "COOK", "start", act{done: true, advanced: true})
	tell(t, p, "NEXT", "next", act{done: true, advanced: true, reports: []string{"completed"}})
	a := call(t, p, "kitchen_stock", `{}`)
	if got := js(a["stock"]); got != `[{"level":"low","may_be":"lower: used in a recipe cooked, not said","product":"eggs"}]` {
		t.Fatalf("after cooking: %s", got)
	}
	// CONTROL: a cooking that failed lowers nothing
	call(t, p, "kitchen_note", `{"name": "eggs", "level": "plenty"}`)
	readings(t, p, "COOK", "eggs")
	tell(t, p, "COOK", "start", act{done: true, advanced: true})
	tell(t, p, "STOP", "stop", act{done: true, reports: []string{"failed"}})
	if got := js(call(t, p, "kitchen_stock", `{}`)["stock"]); got != `[{"level":"plenty","product":"eggs"}]` {
		t.Fatalf("CONTROL: lowered by a cooking stopped: %s", got)
	}
}

// Its card's routes: its state (what is in, its own list), an item added and ticked off by a tap, a level set; each
// answer its state, and the same state told to her screens. A deed of her voice's tells it too. CONTROLS: a GET, an
// and an unknown route are refused; a card filled in before 0.6.0 changes nothing.
func TestItsCardsRoutes(t *testing.T) {
	var told []string
	p, err := wasmplug.Load(context.Background(), wasm, wasmplug.Config{Name: "kitchen", Data: t.TempDir(), Out: &service{}, Tick: -1,
		Tell: func(action string, arg []byte) error { told = append(told, action+" "+string(arg)); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	ui := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		st, b, err := p.UI(context.Background(), []byte(method), []byte(path), []byte(body))
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		var a map[string]any
		json.Unmarshal(b, &a)
		return st, a
	}
	call(t, p, "kitchen_note", `{"name": "milk", "level": "low", "store": "fridge"}`)
	if len(told) != 1 || !strings.HasPrefix(told[0], `plugin_event {"kind":"kitchen_state","data":{"stock":{"stock":[{"product":"milk"`) {
		t.Fatalf("her voice's deed not told to her screens: %v", told)
	}
	if st, a := ui("POST", "/ui/state", ""); st != 200 || js(a["stock"].(map[string]any)["short"]) != `[{"level":"low","product":"milk"}]` || js(a["list"].(map[string]any)["items"]) != `[]` {
		t.Fatalf("state: %d %s", st, js(a))
	}
	n := len(told)
	_, a := ui("POST", "/ui/add", `{"name": "milk"}`)
	if len(told) != n+1 {
		t.Errorf("a tap's change not told to her screens")
	}
	if js(a["list"].(map[string]any)["items"]) != `[{"id":"1","name":"milk"}]` {
		t.Fatalf("added: %s", js(a))
	}
	_, a = ui("POST", "/ui/tick", `{"item": "1"}`)
	if js(a["stock"].(map[string]any)["short"]) != `[]` {
		t.Fatalf("ticked: %s", js(a))
	}
	if st, _ := ui("POST", "/ui/note", `{"name": "eggs", "level": "out"}`); st != 200 {
		t.Fatalf("note: %d", st)
	}
	for _, bad := range [][3]string{{"GET", "/ui/state", ""}, {"POST", "/ui/nothing", ""}, {"POST", "/ui/note", `{"name": "eggs", "level": "lots"}`}} {
		if st, _ := ui(bad[0], bad[1], bad[2]); st < 400 {
			t.Errorf("CONTROL: %v: %d", bad, st)
		}
	}
	m := ownIn(t, t.TempDir(), oldSettings) // CONTROL: a card filled in before 0.6.0: its own list still takes a tap
	if st, _, _ := m.UI(context.Background(), []byte("POST"), []byte("/ui/add"), []byte(`{"name": "milk"}`)); st != 200 {
		t.Errorf("CONTROL: a tap's add with old settings: %d", st)
	}
}

// A recipe page by its address (scene 5): its own schema.org Recipe read (an @graph, a HowToSection), kept, found by
// words, read whole with what of it is out (staples never) and an estimate; kept once; forgotten. CONTROLS: a page
// with no recipe is refused in words; an address that is not http(s) is refused and nothing is fetched.
func TestARecipePageReadAndKept(t *testing.T) {
	s := &service{routes: [][3]string{{"GET", "pages.test/bean-soup", "page-bean-soup.html"}, {"GET", "pages.test/blog", "page-no-recipe.html"}}}
	p, err := wasmplug.Load(context.Background(), wasm, wasmplug.Config{Name: "kitchen", Data: t.TempDir(), Out: s, Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	a := call(t, p, "kitchen_page", `{"url": "https://pages.test/bean-soup"}`)
	r := a["recipe"].(map[string]any)
	if r["name"] != "Invented bean soup" || r["servings"] != "4" || r["minutes"] != float64(90) || r["cuisine"] != "Romanian" ||
		len(r["ingredients"].([]any)) != 6 || js(r["steps"]) != `["Soak the beans overnight.","Simmer the beans with the vegetables for 60 minutes.","Stir in the tomato paste and season."]` {
		t.Fatalf("page: %s", js(a))
	}
	if !strings.Contains(a["source"].(string), "pages.test") {
		t.Errorf("its source not named: %s", a["source"])
	}
	call(t, p, "kitchen_keep", `{}`)
	if a := call(t, p, "kitchen_keep", `{}`); !strings.Contains(a["done"].(string), "kept already") {
		t.Errorf("kept twice: %s", js(a))
	}
	if got := js(call(t, p, "kitchen_recipes", `{"words": "beans"}`)["recipes"]); got != `[{"id":"1","link":"https://pages.test/bean-soup","minutes":90,"name":"Invented bean soup"}]` {
		t.Fatalf("found: %s", got)
	}
	call(t, p, "kitchen_note", `{"name": "carrots", "level": "out"}`)
	call(t, p, "kitchen_note", `{"name": "salt", "level": "out"}`)
	a = call(t, p, "kitchen_recipe", `{"recipe": "bean soup"}`)
	if js(a["missing"]) != `["2 carrots"]` || a["estimate"] != "about 480 calories a serving (an estimate)" {
		t.Fatalf("recipe: missing %s, estimate %v", js(a["missing"]), a["estimate"])
	}
	call(t, p, "kitchen_forget", `{"recipe": "bean soup"}`)
	if got := js(call(t, p, "kitchen_recipes", `{}`)["recipes"]); got != `[]` {
		t.Fatalf("forgotten: %s", got)
	}
	// CONTROLS
	if _, err := p.Tool(context.Background(), []byte("kitchen_page"), []byte(`{"url": "https://pages.test/blog"}`)); err == nil || !strings.Contains(err.Error(), "no recipe I can read") {
		t.Errorf("CONTROL: a page with no recipe: %v", err)
	}
	s.code = 403 // a site that refuses programs: the task is told to take another site's page
	if _, err := p.Tool(context.Background(), []byte("kitchen_page"), []byte(`{"url": "https://pages.test/bean-soup"}`)); err == nil || !strings.Contains(err.Error(), "take another result's page, from another site") {
		t.Errorf("CONTROL: a site refusing programs: %v", err)
	}
	s.code = 0
	n := len(s.reqs)
	if _, err := p.Tool(context.Background(), []byte("kitchen_page"), []byte(`{"url": "file:///etc/passwd"}`)); err == nil || len(s.reqs) != n {
		t.Errorf("CONTROL: not an http address: %v, %v", err, s.reqs[n:])
	}
}

// A kept recipe's ingredients on its own list (0.6.0: on Mealie's before), each by its food, for the recipe.
// CONTROLS: salt, a staple, is never put on; one already on the list and not bought is not put on twice; a recipe
// never kept is refused and nothing is added.
func TestARecipesIngredientsOnItsOwnList(t *testing.T) {
	p, _, _ := kitchenWith(t, false)
	call(t, p, "kitchen_add", `{"list": "own:shopping", "name": "spaghetti"}`)
	a := call(t, p, "kitchen_recipe_to_list", `{"recipe": "pasta"}`)
	if a["done"] != "added tomato sauce, basil to the shopping list, for Tomato pasta (spaghetti already on it)" {
		t.Fatalf("done: %v", a["done"])
	}
	var names []string
	for _, it := range call(t, p, "kitchen_items", `{"list": "own:shopping"}`)["items"].([]any) {
		names = append(names, it.(map[string]any)["name"].(string))
	}
	if strings.Join(names, "|") != "spaghetti|tomato sauce|basil" {
		t.Fatalf("the list: %v (CONTROLS: salt never, spaghetti once)", names)
	}
	if _, err := p.Tool(context.Background(), []byte("kitchen_recipe_to_list"), []byte(`{"recipe": "goulash"}`)); err == nil {
		t.Error("CONTROL: a recipe never kept")
	}
}
