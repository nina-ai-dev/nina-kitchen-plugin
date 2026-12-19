package plugin

import (
	"math"
	"testing"
)

var testStaples = []string{"salt", "pepper", "oil", "water", "sugar"}

// A line as written is kept, and what it names is read underneath: its quantity, its unit, its weight. CONTROL: a
// line that does not parse keeps its text and has no weight.
func TestAnIngredientLineIsReadUnderneath(t *testing.T) {
	for _, c := range []struct {
		line, name, unit string
		q, g             float64
		staple           bool
	}{
		{"2 cloves garlic, crushed", "garlic", "clove", 2, 10, false},
		{"200g plain flour", "plain flour", "g", 200, 200, false},
		{"1 ½ tbsp olive oil", "olive oil", "tbsp", 1.5, 1.5 * 15 * 0.92, true},
		{"1/2 cup milk", "milk", "cup", 0.5, 0.5 * 240 * 1.03, false},
		{"3 large eggs", "large eggs", "", 3, 150, false},
		{"two onions (chopped)", "onions", "", 2, 300, false},
		{"1,5 kg potatoes", "potatoes", "kg", 1.5, 1500, false},
		{"a pinch of salt", "salt", "pinch", 1, 0.4, true},
		{"1 red bell pepper", "red bell pepper", "", 1, 150, false},
		{"freshly ground black pepper", "freshly ground black pepper", "", 0, 0, true},
		{"a handful of something wild", "something wild", "handful", 1, 30, false},
		{"1 jar tomato sauce", "tomato sauce", "jar", 1, 400, false},
		{"2 jars of honey", "honey", "jar", 2, 800, false},
	} {
		in := parseLine(c.line, testStaples)
		if in.Text != c.line || in.Name != c.name || in.Unit != c.unit || math.Abs(in.Quantity-c.q) > 1e-9 ||
			math.Abs(in.Grams-c.g) > 1e-6 || in.Staple != c.staple {
			t.Errorf("%q: %+v", c.line, in)
		}
	}
	// CONTROL: nothing to read, kept whole
	if in := parseLine("Serve with love", testStaples); in.Text != "Serve with love" || in.Grams != 0 || in.Quantity != 0 {
		t.Errorf("CONTROL: %+v", in)
	}
	for name, want := range map[string]bool{"salt to taste": true, "sugar snap peas": false, "green pepper": false,
		"sunflower oil": true, "salted butter": false, "cold water": true, "watermelon": false} {
		if got := isStaple(name, testStaples); got != want {
			t.Errorf("staple %q: %v", name, got)
		}
	}
	for a, b := range map[string]string{"Eggs": "egg", "tomatoes": "tomato", "cherries": "cherry", "glass": "glass", "peaches": "peach"} {
		if key(a) != b {
			t.Errorf("key(%q) = %q", a, key(a))
		}
	}
}

// A recipe's energy: an estimate with its basis, per serving; a line with no weight here leaves it partial and is
// named; salt and pepper to taste count for nothing and miss nothing. CONTROL: a recipe of lines that do not parse
// has no estimate, only partial lines.
func TestAnEstimateOfCaloriesHasItsBasis(t *testing.T) {
	e := estimateOf([]string{"200 g spaghetti", "2 eggs", "50g parmesan", "100 g bacon", "salt and pepper to taste",
		"a dash of hot sauce"}, 2, testStaples)
	want := 200*3.71 + 100*1.43 + 50*4.31 + 100*5.41
	if math.Abs(e.Calories-want) > 0.5 || math.Abs(e.PerServing-want/2) > 0.5 || len(e.Counted) != 4 {
		t.Fatalf("estimate: %.1f (%v), want %.1f", e.Calories, e.Counted, want)
	}
	if len(e.Partial) != 1 || e.Partial[0] != "a dash of hot sauce" {
		t.Errorf("partial: %v", e.Partial)
	}
	if about(e.PerServing) != "820" {
		t.Errorf("said: %s", about(e.PerServing))
	}
	// CONTROL
	if e := estimateOf([]string{"some love", "a dash of mystery"}, 4, testStaples); e.Calories != 0 || len(e.Partial) != 2 {
		t.Errorf("CONTROL: %+v", e)
	}
	// the longest name wins: a bell pepper is no black pepper
	if f, _ := foodOf("red bell peppers"); f.kcal != 31 {
		t.Errorf("bell pepper as %v", f)
	}
}

// A count said in a shopping list entry's name is its quantity (nina-controller, 2026-12-19: "two lemons" was kept as
// a name; "two, a dozen, half: a quantity, not a name"). CONTROLs: no count, a measure, a quantity given apart, a
// hyphenated word, the person's comma, a count alone: kept as said.
func TestACountInANameIsAQuantity(t *testing.T) {
	for _, c := range []struct {
		name  string
		q     float64
		want  string
		wantQ float64
	}{
		{"two lemons", 0, "lemons", 2},
		{"Two Lemons", 1, "Lemons", 2}, // 1 is the default of a call that said none; the person's spelling kept
		{"a dozen eggs", 0, "eggs", 12},
		{"half a dozen eggs", 0, "eggs", 6},
		{"two dozen eggs", 0, "eggs", 24},
		{"half a melon", 0, "melon", 0.5},
		{"3 avocados", 0, "avocados", 3},
		{"a lemon", 0, "lemon", 1},
		{"two lemons, organic", 0, "lemons, organic", 2},     // what follows the person's comma kept
		{"oat milk", 0, "oat milk", 0},                       // CONTROL: no count
		{"500 g flour", 0, "500 g flour", 0},                 // CONTROL: a measure is a line
		{"two lemons", 3, "two lemons", 3},                   // CONTROL: a quantity given apart
		{"seven-up cans", 0, "seven-up cans", 0},             // CONTROL: a hyphenated first word
		{"lemons, two of them", 0, "lemons, two of them", 0}, // CONTROL: no count first
		{"dozen", 0, "dozen", 0},                             // CONTROL: a count alone
	} {
		got, q := listEntry(c.name, c.q)
		if got != c.want || q != c.wantQ {
			t.Errorf("%q (%v): %q %v, want %q %v", c.name, c.q, got, q, c.want, c.wantQ)
		}
	}
}
