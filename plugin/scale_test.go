package plugin

import "testing"

// Recipes scalable (the user, 2026-12-20: "receipts scalable"): each line's leading quantity worked out again, its
// words kept; a line with no number kept as written; one counted in words says the factor after it. CONTROL: a factor
// of 1 leaves every line as written.
func TestScaleLine(t *testing.T) {
	for _, c := range []struct {
		in   string
		f    float64
		want string
	}{
		{"100g plain flour", 2, "200g plain flour"},
		{"2 large eggs", 2, "4 large eggs"},
		{"300ml milk", 2, "600ml milk"},
		{"1 tbsp sunflower or vegetable oil plus a little extra for frying", 2, "2 tbsp sunflower or vegetable oil plus a little extra for frying"},
		{"1 1/2 cups milk", 2, "3 cups milk"},
		{"½ tsp salt", 3, "1 1/2 tsp salt"},
		{"2-3 tbsp oil", 2, "4-6 tbsp oil"},
		{"2 large eggs", 1.0 / 3, "2/3 large eggs"},
		{"100g plain flour", 1.0 / 3, "35g plain flour"},
		{"200 g spaghetti", 1.5, "300 g spaghetti"},
		{"1 jar tomato sauce", 0.5, "1/2 jar tomato sauce"},
		{"1.5 kg potatoes", 2, "3 kg potatoes"},
		{"a pinch of salt", 2, "a pinch of salt (×2)"},
		{"two lemons", 1.5, "two lemons (×1 1/2)"},
		{"lemon wedges to serve (optional)", 2, "lemon wedges to serve (optional)"},
		{"basil, to taste", 2, "basil, to taste"},
		{"100g plain flour", 1, "100g plain flour"}, // CONTROL
		{"a pinch of salt", 1, "a pinch of salt"},   // CONTROL
	} {
		if got := scaleLine(c.in, c.f); got != c.want {
			t.Errorf("%q ×%v: %q, want %q", c.in, c.f, got, c.want)
		}
	}
}

// The factor: times as said; servings over the recipe's own yield (its number; none: the household's); bounded.
func TestScaleFactor(t *testing.T) {
	for _, c := range []struct {
		servings, times float64
		yield           string
		want            float64
	}{
		{4, 0, "Makes 12", 4.0 / 12},
		{6, 0, "4 servings", 1.5},
		{4, 0, "", 2}, // no yield said: the household's 2
		{0, 2, "Makes 12", 2},
		{8, 0.5, "4 servings", 0.5}, // times said: it wins
		{0, 0, "4 servings", 1},
		{0, 1000, "", 50},
	} {
		if got := scaleFactor(c.servings, c.times, c.yield, 2); got != c.want {
			t.Errorf("servings %v times %v of %q: %v, want %v", c.servings, c.times, c.yield, got, c.want)
		}
	}
}
