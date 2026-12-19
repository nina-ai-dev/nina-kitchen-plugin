package plugin

import (
	"strconv"
	"strings"
)

// An ingredient line, as a page or a person wrote it, and what it names underneath (nina-narratives
// ontology/fields/provisioning.yaml ingredient: text, name, quantity, unit, grams, staple). The line is always kept
// and shown as written; what is parsed is only for matching, scaling and estimating, never shown instead of it.
type ingredient struct {
	Text     string  // the line as written
	Name     string  // what it names ("garlic"), lower case
	Quantity float64 // 0: none said
	Unit     string  // a unit's own name (g, ml, tbsp, clove…), "" for a count
	Grams    float64 // 0: not known (a unit or a piece with no weight here)
	Staple   bool
}

// units: a unit's spellings → its own name, and how much of it is a gram (weights) or a millilitre (volumes, then
// by the food's density), or a piece's usual weight.
var unitNames = map[string]string{
	"g": "g", "gr": "g", "gram": "g", "grams": "g", "gramme": "g", "grammes": "g",
	"kg": "kg", "kilo": "kg", "kilos": "kg", "kilogram": "kg", "kilograms": "kg",
	"mg": "mg",
	"ml": "ml", "millilitre": "ml", "millilitres": "ml", "milliliter": "ml", "milliliters": "ml",
	"l": "l", "litre": "l", "litres": "l", "liter": "l", "liters": "l",
	"dl": "dl", "cl": "cl",
	"tsp": "tsp", "teaspoon": "tsp", "teaspoons": "tsp", "t": "tsp",
	"tbsp": "tbsp", "tablespoon": "tbsp", "tablespoons": "tbsp", "tbs": "tbsp", "tbl": "tbsp",
	"cup": "cup", "cups": "cup",
	"oz": "oz", "ounce": "oz", "ounces": "oz",
	"lb": "lb", "lbs": "lb", "pound": "lb", "pounds": "lb",
	"clove": "clove", "cloves": "clove",
	"pinch": "pinch", "pinches": "pinch",
	"handful": "handful", "handfuls": "handful",
	"slice": "slice", "slices": "slice",
	"can": "can", "cans": "can", "tin": "can", "tins": "can",
	"jar": "jar", "jars": "jar", // "1 jar tomato sauce": tomato sauce (emulator, 2026-12-20: "jar tomato sauce" was said lacking)
	"bunch": "bunch", "bunches": "bunch",
	"stick": "stick", "sticks": "stick",
	"piece": "", "pieces": "", "pcs": "", "pc": "",
}

var gramsPer = map[string]float64{"g": 1, "kg": 1000, "mg": 0.001, "oz": 28.35, "lb": 453.6,
	"clove": 5, "pinch": 0.4, "handful": 30, "slice": 30, "can": 400, "jar": 400, "bunch": 100, "stick": 113}

var mlPer = map[string]float64{"ml": 1, "l": 1000, "dl": 100, "cl": 10, "tsp": 5, "tbsp": 15, "cup": 240}

var numberWords = map[string]float64{"a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6,
	"seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "half": 0.5, "dozen": 12}

var fractions = strings.NewReplacer("½", " 1/2", "¼", " 1/4", "¾", " 3/4", "⅓", " 1/3", "⅔", " 2/3", "⅛", " 1/8")

// parseLine: what a line names. A line that does not parse keeps its text and names what is left of it.
func parseLine(text string, staples []string) ingredient {
	in := ingredient{Text: strings.TrimSpace(text)}
	s := strings.ToLower(fractions.Replace(in.Text))
	// "2 cloves garlic, crushed": what comes after is how, not what (a comma in a number, "1,5 kg", is the number's)
	for _, cut := range []string{", ", "("} {
		if i := strings.Index(s, cut); i > 0 {
			s = s[:i]
		}
	}
	s = strings.TrimSuffix(s, ",")
	words := strings.Fields(strings.NewReplacer("-", " ", "–", " ").Replace(s))
	i := 0
	// the quantity: 2, 1.5, 1,5, 1/2, 1 1/2, a, two, "200g" (a number and its unit together)
	for i < len(words) {
		w := words[i]
		if q, ok := number(w); ok {
			in.Quantity += q
			i++
			continue
		}
		if (w == "a" || w == "an") && i > 0 && words[i-1] == "half" { // "half a lemon", "half a dozen"
			i++
			continue
		}
		if w == "dozen" { // "a dozen", "two dozen", "half a dozen": twelve of what was said, or twelve
			if in.Quantity == 0 {
				in.Quantity = 1
			}
			in.Quantity *= 12
			i++
			continue
		}
		if q, ok := numberWords[w]; ok && (in.Quantity == 0 || w == "half") {
			if w == "half" && in.Quantity > 0 {
				in.Quantity += 0.5
			} else {
				in.Quantity = q
			}
			i++
			continue
		}
		if n, u := splitNumberUnit(w); u != "" {
			in.Quantity += n
			words[i] = u // the unit read next
		}
		break
	}
	if i < len(words) {
		if u, ok := unitNames[strings.TrimSuffix(words[i], ".")]; ok && in.Quantity > 0 {
			in.Unit = u
			i++
		}
	}
	for i < len(words) && (words[i] == "of" || words[i] == "x") {
		i++
	}
	in.Name = strings.Join(words[i:], " ")
	if in.Quantity == 0 && in.Name == "" {
		in.Name = s
	}
	in.Staple = isStaple(in.Name, staples)
	in.Grams = grams(in)
	return in
}

// listEntry: what goes on a shopping list, its count taken out of its name: "two lemons" is lemons, 2; "a dozen eggs"
// eggs, 12; "half a melon" melon, 0.5 (nina-controller, 2026-12-19: "two lemons" was kept as a name, quantity 1; "two,
// a dozen, half: a quantity, not a name"). Kept as said: a quantity given apart from the name (q other than 0 or 1);
// a measure ("500 g flour" is a line, its unit with it); a first word that is no count ("seven-up cans", "lemons, two
// of them"); nothing left after the count. The rest keeps the person's spelling, what follows a comma too.
func listEntry(name string, q float64) (string, float64) {
	f := strings.Fields(name)
	if len(f) < 2 || q != 0 && q != 1 {
		return name, q
	}
	in := parseLine(name, nil)
	if in.Quantity <= 0 || in.Unit != "" {
		return name, q
	}
	i := 0
	for i < len(f) {
		w := strings.ToLower(f[i])
		if _, ok := number(w); ok {
			i++
			continue
		}
		if _, ok := numberWords[w]; ok || w == "of" {
			i++
			continue
		}
		break
	}
	if i == 0 || i == len(f) {
		return name, q
	}
	return strings.Join(f[i:], " "), in.Quantity
}

// number: 2, 1.5, 1,5, 1/2.
func number(w string) (float64, bool) {
	if a, b, ok := strings.Cut(w, "/"); ok {
		x, err1 := strconv.ParseFloat(a, 64)
		y, err2 := strconv.ParseFloat(b, 64)
		if err1 == nil && err2 == nil && y != 0 {
			return x / y, true
		}
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.Replace(w, ",", ".", 1), 64)
	return f, err == nil && f >= 0
}

// splitNumberUnit: "200g" → 200, "g".
func splitNumberUnit(w string) (float64, string) {
	j := 0
	for j < len(w) && (w[j] >= '0' && w[j] <= '9' || w[j] == '.' || w[j] == ',') {
		j++
	}
	if j == 0 || j == len(w) {
		return 0, ""
	}
	n, ok := number(w[:j])
	if _, unit := unitNames[w[j:]]; !ok || !unit {
		return 0, ""
	}
	return n, w[j:]
}

// grams: the line's weight underneath, when its unit or its piece says it (0: not known).
func grams(in ingredient) float64 {
	q := in.Quantity
	if q == 0 {
		return 0
	}
	if g, ok := gramsPer[in.Unit]; ok {
		return q * g
	}
	if ml, ok := mlPer[in.Unit]; ok {
		d := 1.0
		if f, ok := foodOf(in.Name); ok && f.density > 0 {
			d = f.density
		}
		return q * ml * d
	}
	if in.Unit == "" {
		if f, ok := foodOf(in.Name); ok && f.piece > 0 {
			return q * f.piece
		}
	}
	return 0
}

// key: a name for matching: lower case, its last word in the singular ("Eggs" and "egg", "tomatoes" and "tomato").
func key(name string) string {
	s := strings.Join(strings.Fields(strings.ToLower(name)), " ")
	switch {
	case strings.HasSuffix(s, "oes"), strings.HasSuffix(s, "ches"), strings.HasSuffix(s, "shes"):
		return s[:len(s)-2]
	case strings.HasSuffix(s, "ies"):
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "ss"):
		return s
	case strings.HasSuffix(s, "s"):
		return s[:len(s)-1]
	}
	return s
}

// notStaple: words that make a staple's word name something else ("bell pepper" is a vegetable, "sugar snap peas" no
// sugar)
var notStaple = map[string][]string{"pepper": {"bell", "sweet", "chili", "chilli", "jalapeno", "green", "red", "yellow"},
	"sugar": {"snap"}, "water": {"melon", "watermelon", "chestnut", "cress"}}

// isStaple: a staple's words are all whole words of the name ("salt to taste", "black pepper", "olive oil"), and
// none of the words that make it something else.
func isStaple(name string, staples []string) bool {
	words := strings.Fields(key(name))
	has := func(w string) bool {
		for _, x := range words {
			if key(x) == key(w) {
				return true
			}
		}
		return false
	}
	for _, st := range staples {
		sw := strings.Fields(key(st))
		all := len(sw) > 0
		for _, w := range sw {
			all = all && has(w)
		}
		for _, w := range sw {
			for _, x := range notStaple[w] {
				if has(x) {
					all = false
				}
			}
		}
		if all {
			return true
		}
	}
	return false
}
