package plugin

import (
	"math"
	"strconv"
	"strings"
)

// A small energy table: kcal per 100 g, the density of what is measured by volume (g per ml), and the usual weight of
// one piece. The energies are rounded from USDA FoodData Central (public domain), as raw or dry unless the name says
// otherwise; a home's estimate, never a diet's. Names in the singular; the longest name found in a line wins ("bell
// pepper" before "pepper").
type food struct {
	kcal, density, piece float64
}

var foods = map[string]food{
	"egg": {143, 0, 50}, "egg yolk": {322, 0, 17}, "egg white": {52, 0, 33},
	"milk": {61, 1.03, 0}, "butter": {717, 0.96, 0}, "cream": {340, 1.0, 0}, "sour cream": {198, 1.0, 0},
	"yogurt": {61, 1.03, 0}, "cheese": {402, 0, 0}, "parmesan": {431, 0, 0}, "mozzarella": {280, 0, 0},
	"feta": {264, 0, 0}, "cottage cheese": {98, 0, 0},
	"flour": {364, 0.53, 0}, "sugar": {387, 0.85, 0}, "brown sugar": {380, 0.83, 0}, "honey": {304, 1.42, 0},
	"rice": {365, 0.85, 0}, "pasta": {371, 0, 0}, "spaghetti": {371, 0, 0}, "noodle": {384, 0, 0},
	"oat": {389, 0.41, 0}, "cornmeal": {370, 0.65, 0}, "polenta": {370, 0.65, 0}, "semolina": {360, 0.67, 0},
	"bread": {265, 0, 30}, "breadcrumb": {395, 0.45, 0},
	"oil": {884, 0.92, 0}, "olive oil": {884, 0.92, 0}, "sunflower oil": {884, 0.92, 0},
	"salt": {0, 1.2, 0}, "pepper": {251, 0.46, 0}, "water": {0, 1, 0}, "vinegar": {18, 1.01, 0},
	"onion": {40, 0, 150}, "red onion": {40, 0, 150}, "garlic": {149, 0, 40}, "garlic clove": {149, 0, 5},
	"carrot": {41, 0, 60}, "potato": {77, 0, 170}, "sweet potato": {86, 0, 130}, "tomato": {18, 0, 120},
	"tomato paste": {82, 1.1, 0}, "bell pepper": {31, 0, 150}, "cabbage": {25, 0, 900}, "celery": {16, 0, 40},
	"leek": {61, 0, 90}, "mushroom": {22, 0, 18}, "spinach": {23, 0, 0}, "zucchini": {17, 0, 200},
	"courgette": {17, 0, 200}, "eggplant": {25, 0, 450}, "aubergine": {25, 0, 450}, "cucumber": {15, 0, 300},
	"lettuce": {15, 0, 0}, "pea": {81, 0.6, 0}, "corn": {86, 0.6, 0}, "parsley": {36, 0, 0}, "dill": {43, 0, 0},
	"lemon": {29, 0, 100}, "lime": {30, 0, 65}, "apple": {52, 0, 180}, "banana": {89, 0, 120}, "orange": {47, 0, 150},
	"bean": {333, 0.78, 0}, "white bean": {333, 0.78, 0}, "kidney bean": {333, 0.78, 0}, "lentil": {353, 0.8, 0},
	"chickpea": {378, 0.8, 0}, "green bean": {31, 0, 0},
	"chicken": {120, 0, 0}, "chicken breast": {120, 0, 170}, "chicken thigh": {177, 0, 110}, "beef": {250, 0, 0},
	"ground beef": {250, 0, 0}, "pork": {242, 0, 0}, "bacon": {541, 0, 20}, "sausage": {301, 0, 75}, "ham": {145, 0, 30},
	"fish": {130, 0, 0}, "salmon": {208, 0, 0}, "tuna": {132, 0, 0},
	"stock": {6, 1, 0}, "broth": {6, 1, 0}, "wine": {85, 0.99, 0}, "beer": {43, 1.01, 0},
	"walnut": {654, 0.47, 0}, "almond": {579, 0.6, 0}, "chocolate": {546, 0, 0}, "cocoa": {228, 0.42, 0},
	"paprika": {282, 0.46, 0}, "cinnamon": {247, 0.53, 0}, "baking powder": {53, 0.9, 0}, "yeast": {325, 0.6, 0},
	"mayonnaise": {680, 0.91, 0}, "ketchup": {101, 1.15, 0}, "mustard": {66, 1.05, 0}, "jam": {250, 1.33, 0},
}

// foodOf: the table's food a name names (the longest name found in it, by whole words).
func foodOf(name string) (food, bool) {
	words := strings.Fields(key(name))
	best, bestLen, bestAt := food{}, 0, -1
	for k, f := range foods {
		kw := strings.Fields(k)
		for i := 0; i+len(kw) <= len(words); i++ {
			match := true
			for j := range kw {
				if key(words[i+j]) != kw[j] {
					match = false
					break
				}
			}
			if match && (len(kw) > bestLen || len(kw) == bestLen && i >= bestAt) { // longest, then the last: the head noun
				best, bestLen, bestAt = f, len(kw), i
			}
		}
	}
	return best, bestLen > 0
}

// estimate: a recipe's energy from its lines, an estimate with its basis; lines with no weight or no food in the
// table are named, and the estimate is then partial. servings 0: the household's.
type estimate struct {
	Calories, PerServing float64
	Servings             int
	Counted              []ingredient
	Partial              []string // the lines not in it
}

func estimateOf(lines []string, servings int, staples []string) estimate {
	e := estimate{Servings: max(servings, 1)}
	for _, l := range lines {
		in := parseLine(l, staples)
		f, ok := foodOf(in.Name)
		switch {
		case ok && f.kcal == 0: // salt, water: nothing to count, nothing missing
		case ok && in.Grams > 0:
			e.Calories += in.Grams * f.kcal / 100
			e.Counted = append(e.Counted, in)
		case in.Quantity == 0 && (in.Staple || strings.Contains(in.Text, "to taste")): // "salt and pepper to taste"
		default:
			e.Partial = append(e.Partial, in.Text)
		}
	}
	e.PerServing = e.Calories / float64(e.Servings)
	return e
}

// about: a number as said, rounded to tens ("about 450").
func about(x float64) string {
	return strconv.Itoa(int(math.Round(x/10) * 10))
}
