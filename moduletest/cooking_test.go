package moduletest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// The kitchen's rules ask this module what they read (kitchen_readings) and tell it what they did (kitchen_told).
// Each of the package's own simulations (domains/kitchen/sim/*.repl, its certified traces) is replayed against the
// module: before each act of COOK or NEXT, the readings the trace asserts are exactly the module's answer, from a
// recipe in Mealie and the stock in Grocy (testdata); after each act the module is told what the kitchen's rules do
// with it (kitchen.llp, as the runtime's link tells it); at the end, a cooking is under way in the module exactly when
// the trace's state (its .out) has one.

func cookingService(stock string) *service {
	s := &service{routes: [][3]string{
		{"GET", "mealie.test/api/recipes?page=1&perPage=1&search=pasta", "kitchen-recipes-pasta.json"},
		{"GET", "mealie.test/api/recipes?page=1&perPage=1&search=eggs", "kitchen-recipes-eggs.json"},
		{"GET", "mealie.test/api/recipes?page=1&perPage=1&search=toast", "kitchen-recipes-toast.json"},
		{"GET", "mealie.test/api/recipes/tomato-pasta", "kitchen-recipe-pasta.json"},
		{"GET", "mealie.test/api/recipes/soft-eggs", "kitchen-recipe-eggs.json"},
		{"GET", "mealie.test/api/recipes/toast", "kitchen-recipe-toast.json"},
		{"GET", "grocy.test/api/objects/products", "kitchen-grocy-products.json"},
		{"GET", "grocy.test/api/stock", stock},
	}}
	return s
}

func loadIn(t *testing.T, out *service, cfg string) (*wasmplug.Plugin, string, *bytes.Buffer) {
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
	return p, data, &log
}

type answer struct {
	Atoms  []string          `json:"atoms"`
	Values map[string]any    `json:"values"`
	extra  map[string]string // nothing else may be there
}

func readings(t *testing.T, p *wasmplug.Plugin, verb, recipe string) answer {
	t.Helper()
	args := `{"verb": "` + verb + `", "frame": {}}`
	if recipe != "" {
		args = `{"verb": "` + verb + `", "frame": {"recipe": "` + recipe + `"}}`
	}
	b, err := p.Tool(context.Background(), []byte("kitchen_readings"), []byte(args))
	if err != nil {
		t.Fatalf("readings %s: %v", verb, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("readings %s: not JSON: %s", verb, b)
	}
	for k := range raw {
		if k != "atoms" && k != "values" {
			t.Errorf("readings %s: %q is neither atoms nor values: %s", verb, k, b)
		}
	}
	var a answer
	json.Unmarshal(b, &a)
	return a
}

// act: what the kitchen's rules do with a command, as the link tells it (kitchen.llp).
type act struct {
	done, refused, advanced bool
	reports                 []string
}

func tell(t *testing.T, p *wasmplug.Plugin, verb, cmd string, a act) {
	t.Helper()
	reports, _ := json.Marshal(append([]string{}, a.reports...))
	args := fmt.Sprintf(`{"verb": %q, "cmd": %q, "done": %v, "refused": %v, "advanced": %v, "reports": %s}`, verb, cmd, a.done, a.refused, a.advanced, reports)
	if _, err := p.Tool(context.Background(), []byte("kitchen_told"), []byte(args)); err != nil {
		t.Fatalf("told %s: %v", verb, err)
	}
}

// trace: a sim's commands, each with the readings asserted before it.
type traced struct {
	cmd      string
	readings []string
}

var readingAtom = regexp.MustCompile(`^(laid_out|supplies|lacking_some|step_is\(\w+\))$`)

func trace(t *testing.T, file string) (steps []traced) {
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var held []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		w := strings.Fields(sc.Text())
		if len(w) != 2 {
			continue
		}
		switch {
		case w[0] == "assert" && readingAtom.MatchString(w[1]):
			held = append(held, w[1])
		case w[0] == "retract" && readingAtom.MatchString(w[1]):
			held = slices.DeleteFunc(held, func(a string) bool { return a == w[1] })
		case w[0] == "assert" && strings.HasPrefix(w[1], "cmd("):
			steps = append(steps, traced{cmd: strings.TrimSuffix(strings.TrimPrefix(w[1], "cmd("), ")"), readings: slices.Clone(held)})
			held = slices.DeleteFunc(held, func(a string) bool { return strings.HasPrefix(a, "step_is(") }) // the step now: read again
		}
	}
	return steps
}

var verbOf = map[string]string{"start": "COOK", "next": "NEXT", "pause": "PAUSE", "resume": "RESUME", "stop": "STOP"}

func TestTheKitchensTracesReplayAgainstItsHost(t *testing.T) {
	for _, c := range []struct {
		sim, recipe, stock string
		acts               []act // what the rules do with each of the trace's commands, in order
		words              string
	}{
		{"01-a-recipe-from-start-to-its-wait", "eggs", "kitchen-grocy-stock.json",
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"wait_begun"}}}, "simmer the eggs for 6 minutes"},
		{"02-something-is-missing", "pasta", "kitchen-grocy-stock-short.json",
			[]act{{refused: true, reports: []string{"lacking"}}}, ""},
		{"03-stopped-half-way", "pasta", "kitchen-grocy-stock.json",
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"failed"}}}, ""},
		{"04-paused-and-taken-up-again", "pasta", "kitchen-grocy-stock.json",
			[]act{{done: true, advanced: true}, {done: true}, {refused: true}, {done: true}}, ""},
		{"05-the-wait-is-over", "eggs", "kitchen-grocy-stock.json",
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"wait_begun"}}, {done: true, advanced: true}}, ""},
		{"06-the-last-step", "toast", "kitchen-grocy-stock.json",
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"completed"}}}, ""},
		{"07-nothing-is-under-way", "", "kitchen-grocy-stock.json",
			[]act{{refused: true}, {refused: true}, {refused: true}, {refused: true}}, ""},
	} {
		t.Run(c.sim, func(t *testing.T) {
			steps := trace(t, filepath.Join("..", "domains", "kitchen", "sim", c.sim+".repl"))
			if len(steps) != len(c.acts) {
				t.Fatalf("the trace has %d commands, the test %d", len(steps), len(c.acts))
			}
			p, data, _ := loadIn(t, cookingService(c.stock), config)
			for i, s := range steps {
				verb := verbOf[s.cmd]
				if verb == "COOK" || verb == "NEXT" {
					a := readings(t, p, verb, c.recipe)
					got := slices.Sorted(slices.Values(a.Atoms))
					want := slices.DeleteFunc(slices.Clone(s.readings), func(r string) bool { // this verb's own (its host.yaml's sets)
						return strings.HasPrefix(r, "step_is(") != (verb == "NEXT")
					})
					if slices.Sort(want); len(want) > 0 && !slices.Equal(got, want) {
						t.Errorf("%s (command %d): the module read %v, the trace %v", verb, i+1, got, want)
					}
					if c.words != "" && verb == "NEXT" && got[0] == "step_is(wait)" {
						if a.Values["step"] != c.words || a.Values["minutes"] != float64(6) {
							t.Errorf("the wait's values: %v", a.Values)
						}
					}
					if verb == "COOK" && got[0] == "lacking_some" && a.Values["item"] != "Tomato sauce" {
						t.Errorf("what is lacking: %v (salt, which Grocy does not keep, is not said to be)", a.Values)
					}
				}
				tell(t, p, verb, s.cmd, c.acts[i])
			}
			out, err := os.ReadFile(filepath.Join("..", "domains", "kitchen", "sim", c.sim+".out"))
			if err != nil {
				t.Fatal(err)
			}
			going := regexp.MustCompile(`(?m)^phase\((under_way|waiting|paused)\) 1$`).Match(out)
			state, _ := os.ReadFile(filepath.Join(data, "kitchen-cooking.json"))
			if has := bytes.Contains(state, []byte(`"now":`)); has != going {
				t.Errorf("a cooking under way: the trace %v, the module %v (%s)", going, has, state)
			}
		})
	}
}

// The step moves only by what the rules decided: asked NEXT and refused, the step stays; told advanced, it moves on.
// CONTROLS: a COOK whose rules refused it leaves what is under way as it was; a verb with no readings is refused.
func TestTheStepFollowsTheRulesNotTheQuestions(t *testing.T) {
	p, _, _ := loadIn(t, cookingService("kitchen-grocy-stock.json"), config)
	readings(t, p, "COOK", "pasta")
	tell(t, p, "COOK", "start", act{done: true, advanced: true})
	for i := 0; i < 3; i++ { // asked three times, refused each time (set aside)
		if a := readings(t, p, "NEXT", ""); !slices.Equal(a.Atoms, []string{"step_is(work)"}) || a.Values["step"] != "bring a large pot of water to a boil" {
			t.Fatalf("step 1: %+v", a)
		}
		tell(t, p, "NEXT", "next", act{refused: true})
	}
	tell(t, p, "NEXT", "next", act{done: true, advanced: true})
	if a := readings(t, p, "NEXT", ""); !slices.Equal(a.Atoms, []string{"step_is(wait)"}) || a.Values["minutes"] != float64(10) || a.Values["step"] != "cook the spaghetti for 10 minutes" {
		t.Fatalf("step 2: %+v", a)
	}
	readings(t, p, "COOK", "eggs") // CONTROL: another cooking asked, refused (one is under way)
	tell(t, p, "COOK", "start", act{refused: true})
	if a := readings(t, p, "NEXT", ""); !slices.Equal(a.Atoms, []string{"step_is(wait)"}) {
		t.Fatalf("CONTROL: a refused COOK changed the step: %+v", a)
	}
	tell(t, p, "RESUME", "resume", act{done: true, advanced: true})
	if a := readings(t, p, "NEXT", ""); !slices.Equal(a.Atoms, []string{"step_is(last)"}) {
		t.Fatalf("step 3: %+v", a)
	}
	if _, err := p.Tool(context.Background(), []byte("kitchen_readings"), []byte(`{"verb": "STOP"}`)); err == nil {
		t.Error("CONTROL: readings for STOP")
	}
}

// Without Mealie the person's word is enough (its steps unknown: each a step of work); without Grocy nothing is
// lacking. Nothing is asked of a service that is not set up.
func TestThePersonsWordWithoutTheServices(t *testing.T) {
	s := cookingService("kitchen-grocy-stock-short.json")
	p, _, _ := loadIn(t, s, "")
	if a := readings(t, p, "COOK", "pasta"); !slices.Equal(slices.Sorted(slices.Values(a.Atoms)), []string{"laid_out", "supplies"}) {
		t.Fatalf("no services: %+v", a)
	}
	tell(t, p, "COOK", "start", act{done: true, advanced: true})
	if a := readings(t, p, "NEXT", ""); !slices.Equal(a.Atoms, []string{"step_is(work)"}) || len(a.Values) != 0 {
		t.Fatalf("its steps unknown: %+v", a)
	}
	if len(s.reqs) != 0 {
		t.Fatalf("asked: %v", s.reqs)
	}
	p, _, _ = loadIn(t, s, `{"mealie_url": "http://mealie.test/", "mealie_token": "`+mealieToken+`"}`)
	if a := readings(t, p, "COOK", "pasta"); !slices.Contains(a.Atoms, "laid_out") {
		t.Fatalf("Mealie only: %+v", a)
	}
	for _, r := range s.reqs {
		if strings.Contains(r, "grocy") {
			t.Errorf("Grocy asked: %s", r)
		}
	}
}

// The package is the one domains/PIN pins: its digest (as nina-live's ontolink.Digest: the image's four files, then
// port.rows, intent.yaml and host.yaml, each "part/name length\n" and its bytes) is the pin, which the listing carries.
func TestThePackageIsThePinnedOne(t *testing.T) {
	pin, err := os.ReadFile("../domains/PIN")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^package_sha256: ([0-9a-f]{64})$`).FindSubmatch(pin)
	if m == nil {
		t.Fatal("domains/PIN has no package_sha256")
	}
	h := sha256.New()
	for _, f := range [][2]string{{"image", "image.json"}, {"image", "tools.json"}, {"image", "members/kitchen/ground.wire"},
		{"image", "members/kitchen/sidecar.json"}, {"dir", "port.rows"}, {"dir", "intent.yaml"}, {"dir", "host.yaml"}} {
		from := "../domains/kitchen"
		if f[0] == "image" {
			from += "/image"
		}
		b, err := os.ReadFile(filepath.Join(from, f[1]))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(h, "%s/%s %d\n", f[0], f[1], len(b))
		h.Write(b)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != string(m[1]) {
		t.Fatalf("the package's digest is %s, domains/PIN pins %s", got, m[1])
	}
	b, _ := os.ReadFile("../plugin.yaml")
	if !strings.Contains(string(b), "package: {name: kitchen, dir: domains/kitchen, image: domains/kitchen/image}") {
		t.Error("plugin.yaml's module.package is not domains/kitchen")
	}
}

// Nina reads the stock as host.yaml's stock: says (nina-live core/stock.go): its read tool, called with nothing,
// and the list named short, each item a product's name. CONTROL: not set up, the tool fails (the stock not known).
func TestItsStockIsReadAsItsAdapterSays(t *testing.T) {
	b, err := os.ReadFile("../host.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^stock:.*\n\s+food: \{read: (\w+), short: (\w+)\}`).FindSubmatch(b)
	if m == nil {
		t.Fatal("host.yaml has no stock: food entry")
	}
	tool, field := string(m[1]), string(m[2])
	p, _ := load(t, invented(), config)
	out, err := p.Tool(context.Background(), []byte(tool), []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var a map[string]json.RawMessage
	json.Unmarshal(out, &a)
	var short []struct {
		Product string `json:"product"`
	}
	if err := json.Unmarshal(a[field], &short); err != nil || len(short) != 1 || short[0].Product != "Milk" {
		t.Fatalf("%s's %s: %s (%v)", tool, field, a[field], err)
	}
	// CONTROL: no Grocy: her own store answers the same field, and nothing of Grocy's is in it
	p, _ = load(t, invented(), "")
	out, err = p.Tool(context.Background(), []byte(tool), []byte(`{}`))
	a = nil
	json.Unmarshal(out, &a)
	if err != nil || string(a[field]) != "[]" {
		t.Errorf("CONTROL: no Grocy: %s %v", out, err)
	}
}

// Nina reads what is planned as host.yaml's coming: says (nina-live core/coming.go): its read tool with its args
// ($today her local day), the list named, each meal's day and name fields. The name is the recipe's, else the entry's
// title (a note on the plan). CONTROL: not set up, the tool fails (nothing coming).
func TestWhatIsPlannedIsReadAsItsAdapterSays(t *testing.T) {
	b, err := os.ReadFile("../host.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^coming:.*\n\s+cooking: \{read: (\w+), list: (\w+), day: (\w+), title: (\w+), args: \{from: \$today, days: 1\}\}`).FindSubmatch(b)
	if m == nil {
		t.Fatal("host.yaml has no coming: cooking entry as nina-live reads it")
	}
	tool, list, day, title := string(m[1]), string(m[2]), string(m[3]), string(m[4])
	p, _ := load(t, invented(), config)
	out, err := p.Tool(context.Background(), []byte(tool), []byte(`{"from": "2026-12-10", "days": 1}`))
	if err != nil {
		t.Fatal(err)
	}
	var a map[string]json.RawMessage
	json.Unmarshal(out, &a)
	var meals []map[string]any
	if err := json.Unmarshal(a[list], &meals); err != nil || len(meals) != 2 {
		t.Fatalf("%s's %s: %s (%v)", tool, list, a[list], err)
	}
	got := map[string]any{}
	for _, meal := range meals {
		got[fmt.Sprint(meal[day])] = meal[title]
	}
	if got["2026-12-10"] != "Lemon risotto" || got["2026-12-11"] != "Leftovers" { // a recipe's name; a note's title
		t.Errorf("the meals' %s by %s: %v", title, day, got)
	}
	p, _ = load(t, invented(), "")
	if _, err := p.Tool(context.Background(), []byte(tool), []byte(`{"from": "2026-12-10", "days": 1}`)); err == nil {
		t.Error("CONTROL: no Mealie, and an answer")
	}
}
