package plugin

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Recipes scalable (the user, 2026-12-20: "receipts scalable"): a kept recipe read for another number of servings
// (kitchen_recipe's servings: in the recipe's own yield, servings or pieces) or a number of times its own (times:
// "double it"). Each ingredient line keeps its words; only its leading quantity is worked out again ("100g plain
// flour" for twice: "200g plain flour"; "1 1/2 cups milk" "3 cups milk"; "2-3 tbsp oil" "4-6 tbsp oil"). A line with
// no number of its own is kept as written ("lemon wedges to serve"), and one counted in words ("a pinch of salt",
// "two lemons") says the factor after it, "(×2)", rather than its words rewritten. Steps are not scaled: their
// quantities are the recipe's own.

// scaleFactor: the factor for a recipe of this yield: times, else servings over its yield's number (none said: the
// household's), else 1. Bounded: a recipe for 100 times its yield is no recipe.
func scaleFactor(servings, times float64, yield string, household int) float64 {
	f := 1.0
	switch {
	case times > 0:
		f = times
	case servings > 0:
		f = servings / float64(servingsOf(yield, household))
	}
	return math.Min(math.Max(f, 0.05), 50)
}

// lead: a line's leading quantity as written: a number, a decimal, a fraction, a mixed number, a range of them, a
// number joined to its unit ("200g"); its unicode fractions read first.
var lead = regexp.MustCompile(`^(\d+/\d+|\d+(?:[.,]\d+)?(?:\s+\d+/\d+)?)(?:\s*(?:-|–|to)\s*(\d+/\d+|\d+(?:[.,]\d+)?(?:\s+\d+/\d+)?))?`) // a fraction first: "1/2" is not 1

var unicodeFractions = strings.NewReplacer("½", " 1/2", "¼", " 1/4", "¾", " 3/4", "⅓", " 1/3", "⅔", " 2/3", "⅛", " 1/8")

// scaleLine: one ingredient line for factor f.
func scaleLine(text string, f float64) string {
	if f == 1 {
		return text
	}
	t := strings.TrimSpace(unicodeFractions.Replace(text))
	m := lead.FindStringSubmatchIndex(t)
	if m == nil {
		if in := parseLine(text, nil); in.Quantity > 0 { // counted in words: "a pinch of salt", "two lemons"
			return text + " (×" + amount(f, "") + ")"
		}
		return text
	}
	rest := t[m[1]:]
	unit := unitAfter(rest)
	a := amount(mixed(t[m[2]:m[3]])*f, unit)
	if m[4] >= 0 {
		a += "-" + amount(mixed(t[m[4]:m[5]])*f, unit)
	}
	return a + rest
}

// mixed: "1 1/2" 1.5, "3/4" .75, "1,5" 1.5.
func mixed(s string) float64 {
	q := 0.0
	for _, w := range strings.Fields(s) {
		if n, ok := number(w); ok {
			q += n
		}
	}
	return q
}

// unitAfter: the unit a quantity is in, written next ("200g", "2 tbsp"): its own name, "" for a count.
func unitAfter(rest string) string {
	w := strings.Fields(strings.ToLower(rest))
	if len(w) == 0 {
		return ""
	}
	u, _ := unitNames[strings.TrimSuffix(w[0], ".")]
	return u
}

// amount: a quantity as a cook writes it: grams and millilitres to a round 5 (a round 1 under 20), a spoon or a cup or
// a count in halves, quarters and thirds, anything else to two places.
func amount(q float64, unit string) string {
	switch unit {
	case "g", "ml":
		if q >= 20 {
			return strconv.Itoa(int(math.Round(q/5) * 5))
		}
		return strconv.Itoa(int(math.Max(1, math.Round(q))))
	case "kg", "l":
		return trim(q, 2)
	}
	whole, part := math.Floor(q), q-math.Floor(q)
	for _, fr := range []struct {
		v float64
		s string
	}{{0, ""}, {0.25, "1/4"}, {1.0 / 3, "1/3"}, {0.5, "1/2"}, {2.0 / 3, "2/3"}, {0.75, "3/4"}, {1, ""}} {
		if math.Abs(part-fr.v) < 0.06 {
			if fr.v == 1 {
				whole++
			}
			switch {
			case fr.s == "":
				return strconv.Itoa(int(whole))
			case whole == 0:
				return fr.s
			}
			return strconv.Itoa(int(whole)) + " " + fr.s
		}
	}
	return trim(q, 2)
}

func trim(q float64, places int) string {
	s := strconv.FormatFloat(q, 'f', places, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" {
		return "0"
	}
	return s
}
