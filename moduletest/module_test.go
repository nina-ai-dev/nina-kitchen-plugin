// The module in Nina's own module host (nina-live wasmplug), on invented answers of Mealie and Grocy.
package moduletest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-kitchen-plugin/plugin"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

var wasm []byte

// TestMain builds the module with plain Go for wasip1 (NINA_TEST_WASM: a module built already, as CI's TinyGo one).
func TestMain(m *testing.M) {
	if f := os.Getenv("NINA_TEST_WASM"); f != "" {
		var err error
		if wasm, err = os.ReadFile(f); err != nil {
			panic(err)
		}
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "npp-wasm")
	if err != nil {
		panic(err)
	}
	out := filepath.Join(dir, "nina-kitchen.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "../cmd/nina-kitchen")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		panic("building the module: " + err.Error())
	}
	if wasm, err = os.ReadFile(out); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

const (
	mealieToken = "mealie-secret-token-123"
	grocyKey    = "grocy-secret-key-456"
	config      = `{"mealie_url": "http://mealie.test/", "mealie_token": "` + mealieToken + `", "grocy_url": "http://grocy.test", "grocy_key": "` + grocyKey + `"}`
)

// service: Mealie's and Grocy's answers from testdata, by method and what the URL contains (the first that matches);
// every request kept with its credential header and its body.
type service struct {
	routes [][3]string // method, part of the URL, file ("" : {})
	code   int
	reqs   []string
	auth   []string
	bodies []string
}

func (s *service) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL.String()
	s.reqs = append(s.reqs, r.Method+" "+u)
	s.auth = append(s.auth, r.Header.Get("Authorization")+r.Header.Get("GROCY-API-KEY"))
	var b []byte
	if r.Body != nil {
		b, _ = io.ReadAll(r.Body)
	}
	s.bodies = append(s.bodies, string(b))
	for _, rt := range s.routes {
		if r.Method == rt[0] && strings.Contains(u, rt[1]) {
			body := []byte("{}")
			if rt[2] != "" {
				var err error
				if body, err = os.ReadFile(filepath.Join("..", "plugin", "testdata", rt[2])); err != nil {
					return nil, err
				}
			}
			code := 200
			if s.code != 0 {
				code = s.code
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
		}
	}
	return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("no such thing")), Header: http.Header{}, Request: r}, nil
}

func invented() *service {
	return &service{routes: [][3]string{
		{"GET", "mealie.test/api/households/shopping/lists?", "mealie-lists.json"},
		{"GET", "mealie.test/api/households/shopping/lists/", "mealie-list.json"},
		{"GET", "mealie.test/api/households/shopping/items/", "mealie-item.json"},
		{"PUT", "mealie.test/api/households/shopping/items/", ""},
		{"POST", "mealie.test/api/households/shopping/items", ""},
		{"POST", "mealie.test/api/households/shopping/lists/", ""},
		{"GET", "mealie.test/api/recipes?", "mealie-recipes.json"},
		{"GET", "mealie.test/api/recipes/", "mealie-recipe.json"},
		{"GET", "mealie.test/api/households/mealplans", "mealie-plans.json"},
		{"POST", "mealie.test/api/households/mealplans", ""},
		{"GET", "grocy.test/api/objects/shopping_lists", "grocy-lists.json"},
		{"GET", "grocy.test/api/objects/shopping_list?", "grocy-shopping.json"},
		{"GET", "grocy.test/api/objects/products", "grocy-products.json"},
		{"POST", "grocy.test/api/", ""},
		{"PUT", "grocy.test/api/objects/shopping_list/", ""},
		{"GET", "grocy.test/api/stock/volatile", "grocy-volatile.json"},
		{"GET", "grocy.test/api/stock", "grocy-stock.json"},
	}}
}

func load(t *testing.T, out http.RoundTripper, cfg string) (*wasmplug.Plugin, *bytes.Buffer) {
	t.Helper()
	data := t.TempDir()
	if cfg != "" {
		os.WriteFile(filepath.Join(data, "config"), []byte(cfg), 0o600)
	}
	var log bytes.Buffer
	p, err := wasmplug.Load(context.Background(), wasm, wasmplug.Config{Name: "kitchen", Data: data, Out: out, Log: &log, Tick: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(context.Background()) })
	return p, &log
}

func call(t *testing.T, p *wasmplug.Plugin, tool, args string) map[string]any {
	t.Helper()
	b, err := p.Tool(context.Background(), []byte(tool), []byte(args))
	if err != nil {
		t.Fatalf("%s %s: %v", tool, args, err)
	}
	var a map[string]any
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatalf("%s: not JSON: %v: %s", tool, err, b)
	}
	if s, _ := a["source"].(string); tool != "kitchen_lists" && tool != "kitchen_page" && !strings.Contains(s, "the person's own") {
		t.Errorf("%s: its source not named: %q", tool, s)
	}
	return a
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

// The lists of both services, a Mealie list's items, one checked off (kept as it was, only checked: its food and the
// recipes that asked for it stay), one added; each request with that service's own credential, never the other's,
// and no token in her log. CONTROLS: a list id of neither service, an item id that is not one, nothing sent.
func TestMealiesListsAndItems(t *testing.T) {
	s := invented()
	p, log := load(t, s, config)
	a := call(t, p, "kitchen_lists", `{}`)
	if got := js(a["lists"]); got != `[{"id":"mealie:a1b2c3d4-0000-4000-8000-000000000001","name":"Groceries","source":"Mealie"},{"id":"mealie:a1b2c3d4-0000-4000-8000-000000000002","name":"Hardware","source":"Mealie"},{"id":"grocy:1","name":"Shopping list","source":"Grocy"}]` {
		t.Fatalf("lists: %s", got)
	}
	for i, r := range s.reqs {
		want := "Bearer " + mealieToken
		if strings.Contains(r, "grocy.test") {
			want = grocyKey
		}
		if s.auth[i] != want {
			t.Errorf("%s with %q", r, s.auth[i])
		}
	}
	a = call(t, p, "kitchen_items", `{"list": "mealie:a1b2c3d4-0000-4000-8000-000000000001"}`)
	if got := js(a["items"]); got != `[{"from_recipes":1,"id":"i0000000-0000-4000-8000-000000000001","name":"2 lemons","quantity":2},{"checked":true,"id":"i0000000-0000-4000-8000-000000000002","name":"oat milk","quantity":1}]` {
		t.Fatalf("items: %s", got)
	}
	call(t, p, "kitchen_remove", `{"list": "mealie:a1b2c3d4-0000-4000-8000-000000000001", "item": "i0000000-0000-4000-8000-000000000001"}`)
	put := s.bodies[len(s.bodies)-1]
	if !strings.HasPrefix(s.reqs[len(s.reqs)-1], "PUT http://mealie.test/api/households/shopping/items/i0000000") ||
		!strings.Contains(put, `"display":"2 lemons","shoppingListId":"a1b2c3d4-0000-4000-8000-000000000001","checked":true`) ||
		!strings.Contains(put, `"extras":{"checked":false}`) || !strings.Contains(put, `"recipeReferences":[{"recipeId":"r1"`) {
		t.Fatalf("checked off: %s", put)
	}
	call(t, p, "kitchen_add", `{"list": "mealie:a1b2c3d4-0000-4000-8000-000000000001", "name": "basil", "quantity": 2, "note": "fresh"}`)
	if b := s.bodies[len(s.bodies)-1]; b != `{"shoppingListId":"a1b2c3d4-0000-4000-8000-000000000001","note":"basil (fresh)","quantity":2,"checked":false}` {
		t.Fatalf("added: %s", b)
	}
	n := len(s.reqs)
	for _, bad := range [][2]string{{"kitchen_items", `{"list": "a1b2"}`}, {"kitchen_items", `{"list": "mealie:../users"}`},
		{"kitchen_remove", `{"list": "mealie:x", "item": "../../admin"}`}, {"kitchen_add", `{"list": "grocy:1"}`}} {
		if _, err := p.Tool(context.Background(), []byte(bad[0]), []byte(bad[1])); err == nil {
			t.Errorf("CONTROL: %s %s taken", bad[0], bad[1])
		}
	}
	if len(s.reqs) != n {
		t.Errorf("CONTROL: sent for a refused request: %v", s.reqs[n:])
	}
	if strings.Contains(log.String(), mealieToken) || strings.Contains(log.String(), grocyKey) {
		t.Fatalf("a token in her log: %s", log)
	}
}

// Recipes by words, one read whole, its ingredients put on a list; the week's meals; a meal planned. CONTROL: a meal
// that is not one of Mealie's, nothing sent.
func TestRecipesAndTheWeek(t *testing.T) {
	s := invented()
	p, _ := load(t, s, config)
	a := call(t, p, "kitchen_recipes", `{"words": "lemon risotto", "top": 3}`)
	if got := js(a["recipes"]); got != `[{"description":"A quick risotto with lemon and parmesan.","id":"r0000000-0000-4000-8000-000000000001","name":"Lemon risotto","servings":"4 servings","slug":"lemon-risotto","time":"35 minutes"}]` ||
		!strings.Contains(s.reqs[0], "perPage=3") || !strings.Contains(s.reqs[0], "search=lemon%20risotto") {
		t.Fatalf("recipes: %s %v", got, s.reqs)
	}
	a = call(t, p, "kitchen_recipe", `{"recipe": "lemon-risotto"}`)
	if js(a["ingredients"]) != `["300 g arborio rice","2 lemons","parmesan, to taste"]` || js(a["steps"]) != `["Toast the rice.","Add stock a ladle at a time."]` || a["link"] != "https://example.org/lemon-risotto" {
		t.Fatalf("recipe: %s", js(a))
	}
	call(t, p, "kitchen_recipe_to_list", `{"recipe": "r0000000-0000-4000-8000-000000000001", "list": "mealie:a1b2c3d4-0000-4000-8000-000000000001"}`)
	if r, b := s.reqs[len(s.reqs)-1], s.bodies[len(s.bodies)-1]; r != "POST http://mealie.test/api/households/shopping/lists/a1b2c3d4-0000-4000-8000-000000000001/recipe" ||
		b != `[{"recipeId":"r0000000-0000-4000-8000-000000000001","recipeIncrementQuantity":1}]` {
		t.Fatalf("to the list: %s %s", r, b)
	}
	a = call(t, p, "kitchen_week", `{"from": "2026-12-10", "days": 3}`)
	if js(a["meals"]) != `[{"date":"2026-12-10","meal":"dinner","name":"Lemon risotto","recipe":"Lemon risotto","slug":"lemon-risotto"},{"date":"2026-12-11","meal":"lunch","name":"Leftovers","title":"Leftovers"}]` ||
		!strings.Contains(s.reqs[len(s.reqs)-1], "start_date=2026-12-10&end_date=2026-12-12") {
		t.Fatalf("week: %s %s", js(a), s.reqs[len(s.reqs)-1])
	}
	call(t, p, "kitchen_plan", `{"date": "2026-12-12", "meal": "Dinner", "recipe": "r0000000-0000-4000-8000-000000000001"}`)
	if b := s.bodies[len(s.bodies)-1]; b != `{"date":"2026-12-12","entryType":"dinner","recipeId":"r0000000-0000-4000-8000-000000000001","title":""}` {
		t.Fatalf("planned: %s", b)
	}
	n := len(s.reqs)
	for _, bad := range []string{`{"date": "2026-12-12", "meal": "brunch", "title": "x"}`, `{"date": "tomorrow", "title": "x"}`, `{"date": "2026-12-12"}`} {
		if _, err := p.Tool(context.Background(), []byte("kitchen_plan"), []byte(bad)); err == nil {
			t.Errorf("CONTROL: planned %s", bad)
		}
	}
	if len(s.reqs) != n {
		t.Errorf("CONTROL: sent: %v", s.reqs[n:])
	}
}

// Grocy: its list's lines named by their products or their notes; a product it knows added as that product, another
// thing as a line in words; a line checked off; its stock, what runs short and what is due, narrowed by words.
func TestGrocysStockAndList(t *testing.T) {
	s := invented()
	p, _ := load(t, s, config)
	a := call(t, p, "kitchen_items", `{"list": "grocy:1"}`)
	if got := js(a["items"]); got != `[{"id":"31","name":"Milk","quantity":2},{"checked":true,"id":"32","name":"birthday candles","quantity":1}]` {
		t.Fatalf("items: %s", got)
	}
	if !strings.Contains(strings.Join(s.reqs, "\n"), "shopping_list?query%5B%5D=shopping_list_id%3D1") {
		t.Errorf("asked: %v", s.reqs)
	}
	call(t, p, "kitchen_add", `{"list": "grocy:1", "name": "coffee beans"}`)
	if r, b := s.reqs[len(s.reqs)-1], s.bodies[len(s.bodies)-1]; r != "POST http://grocy.test/api/stock/shoppinglist/add-product" || b != `{"product_id":8,"list_id":1,"product_amount":1,"note":""}` {
		t.Fatalf("a product: %s %s", r, b)
	}
	call(t, p, "kitchen_add", `{"list": "grocy:1", "name": "matches", "quantity": 3}`)
	if r, b := s.reqs[len(s.reqs)-1], s.bodies[len(s.bodies)-1]; r != "POST http://grocy.test/api/objects/shopping_list" || b != `{"shopping_list_id":1,"note":"matches","amount":3}` {
		t.Fatalf("a line in words: %s %s", r, b)
	}
	call(t, p, "kitchen_remove", `{"list": "grocy:1", "item": "31"}`)
	if r, b := s.reqs[len(s.reqs)-1], s.bodies[len(s.bodies)-1]; r != "PUT http://grocy.test/api/objects/shopping_list/31" || b != `{"done":1}` {
		t.Fatalf("checked off: %s %s", r, b)
	}
	a = call(t, p, "kitchen_stock", `{}`)
	if js(a["stock"]) != `[{"amount":1,"best_before":"2026-12-12","product":"Milk"},{"amount":3,"product":"Coffee beans"}]` ||
		js(a["short"]) != `[{"missing":1,"product":"Milk"}]` || js(a["due"]) != `[{"best_before":"2026-12-12","product":"Milk"}]` {
		t.Fatalf("stock: %s", js(a))
	}
	a = call(t, p, "kitchen_stock", `{"words": "coffee"}`)
	if js(a["stock"]) != `[{"amount":3,"product":"Coffee beans"}]` || js(a["short"]) != `[]` {
		t.Fatalf("narrowed: %s", js(a))
	}
}

// Nothing set up: the lists and what is in are her own store's (0.5, s-e9fa3bef), a service's own tool says where
// its address and token go, and nothing is asked of any service. A token refused is said as such, without the token.
// Only one service set up: the other's tools say so.
func TestWhatIsNotSetUpIsSaid(t *testing.T) {
	s := invented()
	p, _ := load(t, s, "")
	if _, err := p.Tool(context.Background(), []byte("kitchen_week"), []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "card in Nina's Settings") {
		t.Errorf("kitchen_week: %v", err)
	}
	for _, tool := range []string{"kitchen_lists", "kitchen_stock", "kitchen_recipes"} {
		if b, err := p.Tool(context.Background(), []byte(tool), []byte(`{}`)); err != nil || !strings.Contains(string(b), "kept by Nina (no server)") {
			t.Errorf("%s, her own: %s %v", tool, b, err)
		}
	}
	if len(s.reqs) != 0 {
		t.Fatalf("asked: %v", s.reqs)
	}
	s.code = 401
	p, log := load(t, s, config)
	_, err := p.Tool(context.Background(), []byte("kitchen_stock"), []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "Grocy refused its API token (401)") || strings.Contains(err.Error(), grocyKey) || strings.Contains(log.String(), grocyKey) {
		t.Fatalf("refused: %v %s", err, log)
	}
	s.code = 0
	p, _ = load(t, s, `{"grocy_url": "http://grocy.test", "grocy_key": "`+grocyKey+`"}`)
	if _, err := p.Tool(context.Background(), []byte("kitchen_week"), []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "Mealie is not set up") {
		t.Fatalf("Mealie not set up: %v", err)
	}
	a := call(t, p, "kitchen_lists", `{}`)
	if js(a["lists"]) != `[{"id":"grocy:1","name":"Shopping list","source":"Grocy"}]` {
		t.Fatalf("Grocy's only: %s", js(a))
	}
}

// Its version is plugin.yaml's.
func TestItsVersion(t *testing.T) {
	b, err := os.ReadFile("../plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\nversion: "+plugin.Version+"\n") {
		t.Fatalf("plugin.yaml's version is not %s", plugin.Version)
	}
}
