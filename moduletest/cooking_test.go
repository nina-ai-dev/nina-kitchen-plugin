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
// recipe the person kept from a page (testdata's pages) and what they said is out in her own store; after each act
// the module is told what the kitchen's rules do with it (kitchen.llp, as the runtime's link tells it); at the end, a
// cooking is under way in the module exactly when the trace's state (its .out) has one.

func cookingPages() *service {
	return &service{routes: [][3]string{
		{"GET", "pages.test/tomato-pasta", "page-tomato-pasta.html"},
		{"GET", "pages.test/soft-eggs", "page-soft-eggs.html"},
		{"GET", "pages.test/toast", "page-toast.html"},
	}}
}

// kitchenWith: the module with the three recipes kept from their pages, and, short, tomato sauce said to be out.
func kitchenWith(t *testing.T, short bool) (*wasmplug.Plugin, string, *service) {
	t.Helper()
	s := cookingPages()
	p, data, _ := loadIn(t, s, "")
	for _, page := range []string{"tomato-pasta", "soft-eggs", "toast"} {
		call(t, p, "kitchen_page", `{"url": "https://pages.test/`+page+`"}`)
		call(t, p, "kitchen_keep", `{}`)
	}
	if short {
		call(t, p, "kitchen_note", `{"name": "tomato sauce", "level": "out"}`)
	}
	return p, data, s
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
		sim, recipe string
		short       bool
		acts        []act // what the rules do with each of the trace's commands, in order
		words       string
	}{
		{"01-a-recipe-from-start-to-its-wait", "eggs", false,
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"wait_begun"}}}, "simmer the eggs for 6 minutes"},
		{"02-something-is-missing", "pasta", true,
			[]act{{refused: true, reports: []string{"lacking"}}}, ""},
		{"03-stopped-half-way", "pasta", false,
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"failed"}}}, ""},
		{"04-paused-and-taken-up-again", "pasta", false,
			[]act{{done: true, advanced: true}, {done: true}, {refused: true}, {done: true}}, ""},
		{"05-the-wait-is-over", "eggs", false,
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"wait_begun"}}, {done: true, advanced: true}}, ""},
		{"06-the-last-step", "toast", false,
			[]act{{done: true, advanced: true}, {done: true, reports: []string{"completed"}}}, ""},
		{"07-nothing-is-under-way", "", false,
			[]act{{refused: true}, {refused: true}, {refused: true}, {refused: true}}, ""},
	} {
		t.Run(c.sim, func(t *testing.T) {
			steps := trace(t, filepath.Join("..", "domains", "kitchen", "sim", c.sim+".repl"))
			if len(steps) != len(c.acts) {
				t.Fatalf("the trace has %d commands, the test %d", len(steps), len(c.acts))
			}
			p, data, _ := kitchenWith(t, c.short)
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
					if verb == "COOK" && got[0] == "lacking_some" && a.Values["item"] != "tomato sauce" {
						t.Errorf("what is lacking: %v (spaghetti, never said to be out, and salt, a staple, are not)", a.Values)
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
	p, _, _ := kitchenWith(t, false)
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

// A recipe never kept: the person's word is enough (its steps unknown: each a step of work, never its last), and
// nothing is fetched. CONTROL: the same words with the recipe kept give its steps (a wait read from its words), and
// one kept recipe cooked to its last step ends, so a second COOK is laid out again (emulator, 2026-12-20: with no
// steps the last never came, and the second was refused as already under way).
func TestThePersonsWordAndAKeptRecipe(t *testing.T) {
	s := cookingPages()
	p, _, _ := loadIn(t, s, "")
	if a := readings(t, p, "COOK", "pasta"); !slices.Equal(slices.Sorted(slices.Values(a.Atoms)), []string{"laid_out", "supplies"}) {
		t.Fatalf("not kept: %+v", a)
	}
	tell(t, p, "COOK", "start", act{done: true, advanced: true})
	for i := 0; i < 3; i++ {
		if a := readings(t, p, "NEXT", ""); !slices.Equal(a.Atoms, []string{"step_is(work)"}) || len(a.Values) != 0 {
			t.Fatalf("its steps unknown: %+v", a)
		}
		tell(t, p, "NEXT", "next", act{done: true, advanced: true})
	}
	if len(s.reqs) != 0 {
		t.Fatalf("asked: %v", s.reqs)
	}
	p, _, _ = kitchenWith(t, false) // CONTROL: kept
	for round := 1; round <= 2; round++ {
		if a := readings(t, p, "COOK", "toast"); !slices.Contains(a.Atoms, "laid_out") {
			t.Fatalf("round %d: COOK: %+v", round, a)
		}
		tell(t, p, "COOK", "start", act{done: true, advanced: true})
		if a := readings(t, p, "NEXT", ""); !slices.Equal(a.Atoms, []string{"step_is(last)"}) || a.Values["step"] != "toast the bread until golden" {
			t.Fatalf("round %d: its one step is its last: %+v", round, a)
		}
		tell(t, p, "NEXT", "next", act{done: true, reports: []string{"completed"}})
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
// and the list named short, each item a product's name. CONTROL: nothing said of what is in, short is empty.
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
	shortOf := func(p *wasmplug.Plugin) string {
		out, err := p.Tool(context.Background(), []byte(tool), []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		var a map[string]json.RawMessage
		json.Unmarshal(out, &a)
		return string(a[field])
	}
	p, _, _ := loadIn(t, cookingPages(), "")
	if got := shortOf(p); got != "[]" { // CONTROL
		t.Errorf("CONTROL: nothing said: %s", got)
	}
	call(t, p, "kitchen_note", `{"name": "milk", "level": "low"}`)
	var short []struct {
		Product string `json:"product"`
	}
	if err := json.Unmarshal([]byte(shortOf(p)), &short); err != nil || len(short) != 1 || short[0].Product != "milk" {
		t.Fatalf("%s's %s: %v (%v)", tool, field, short, err)
	}
}

// What is planned (host.yaml's coming:) was Mealie's meal plan: gone with it in 0.6.0, so nothing is coming from the
// kitchen. CONTROL: its read tool is no tool of its now.
func TestNothingIsPlannedSinceMealie(t *testing.T) {
	b, err := os.ReadFile("../host.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`(?m)^coming:`).Match(b) {
		t.Error("host.yaml still names a coming: read")
	}
	p, _, _ := loadIn(t, cookingPages(), "")
	if _, err := p.Tool(context.Background(), []byte("kitchen_week"), []byte(`{}`)); err == nil {
		t.Error("CONTROL: kitchen_week answered")
	}
}

// A kept recipe scaled when the person asks (the user, 2026-12-20: "receipts scalable"): the tomato pasta (its page
// says no yield: written for the household's 2) for 4, and doubled, has its quantities worked out again and says by
// how much; what has no number (salt, basil to taste) stays as written. CONTROL: asked with neither, the recipe as
// written, with no "scaled".
func TestARecipeScaled(t *testing.T) {
	p, _, _ := kitchenWith(t, false)
	for _, args := range []string{`{"recipe": "tomato pasta", "servings": 4}`, `{"recipe": "tomato pasta", "times": 2}`} {
		a := call(t, p, "kitchen_recipe", args)
		r := a["recipe"].(map[string]any)
		if got := js(r["ingredients"]); got != `["400 g spaghetti","2 jar tomato sauce","salt","basil, to taste"]` {
			t.Errorf("%s: %s", args, got)
		}
		if s, _ := a["scaled"].(string); !strings.Contains(s, "2") || !strings.Contains(s, "steps keep") {
			t.Errorf("%s: scaled %q", args, a["scaled"])
		}
	}
	a := call(t, p, "kitchen_recipe", `{"recipe": "tomato pasta"}`) // CONTROL
	if got := js(a["recipe"].(map[string]any)["ingredients"]); got != `["200 g spaghetti","1 jar tomato sauce","salt","basil, to taste"]` || a["scaled"] != nil {
		t.Errorf("as written: %s, scaled %v", got, a["scaled"])
	}
}

// No settings since 0.6.1 (the user, 2026-12-20: "delete config from kitchen plugin"): its plugin.yaml offers her
// Settings no card for it.
func TestItHasNoSettings(t *testing.T) {
	b, err := os.ReadFile("../plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "config:") {
			t.Fatalf("plugin.yaml still has settings: %s", l)
		}
	}
}

// kitchen_stock is found by where food is kept (0.6.2; the local tester's run 20261220T172041 on 0.6.1: "What do we have
// in the pantry?" went to home_read, the pantry taken for a room the home's model knows): its description names the
// pantry, cupboard, fridge and freezer. CONTROL: it names no room food is not kept in (the living room, a bedroom), so
// a question about one stays the home's (home_read).
func TestItsStockIsFoundByWhereFoodIsKept(t *testing.T) {
	b, err := os.ReadFile("../plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	desc := ""
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "- name: kitchen_stock" {
			for _, m := range lines[i+1:] {
				if d, ok := strings.CutPrefix(strings.TrimSpace(m), "description:"); ok {
					desc = strings.ToLower(d)
					break
				}
			}
			break
		}
	}
	if desc == "" {
		t.Fatal("no kitchen_stock description in plugin.yaml")
	}
	for _, w := range []string{"pantry", "cupboard", "fridge", "freezer"} {
		if !strings.Contains(desc, w) {
			t.Errorf("kitchen_stock's description does not name the %s: %s", w, desc)
		}
	}
	for _, w := range []string{"living room", "bedroom", "bathroom", "garage"} {
		if strings.Contains(desc, w) {
			t.Errorf("CONTROL: kitchen_stock's description names the %s, a room food is not kept in", w)
		}
	}
}
