package plugin

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The kitchen's rules (domains/kitchen, a certified package Nina runs beside her own) decide what happens to a
// cooking; this module is their host. Before an act of COOK or NEXT her link asks kitchen_readings what the rules read
// of the world (host.yaml readings:); after each act it tells kitchen_told what they did (told:). The cooking's
// state (its recipe, its steps, the step now) is kept in the module's data folder, and it moves only by what it was
// told was decided: a step goes on when the rules advanced it, never because a NEXT was asked.

const cookingFile = "kitchen-cooking.json"

type step struct {
	words   string // a few of its words: what her timer is called when it waits
	minutes int    // how long it waits (0: a step of work)
}

type cooking struct {
	recipe string
	steps  []step
	at     int      // the step now, from 1 (0: not begun)
	foods  []string // what it uses (its ingredients' foods): lowered in her own store when it is cooked to its end
}

// state: the cooking under way (nil: none) and the one asked for, waiting for the rules' word (nil: none).
type state struct {
	now, asked *cooking
}

// readings: kitchen_readings {"verb", "frame"} → {"atoms": [...], "values": {...}}: one of the sets host.yaml declares
// for the verb. COOK: the recipe's supplies are there (laid_out, supplies) or some are lacking (lacking_some, with
// their names); NEXT: the kind of the step now (step_is(work|wait|last)), its words, and a wait's minutes.
func (p *Plugin) readings(args []byte) error {
	st, err := p.load()
	if err != nil {
		return err
	}
	switch verb := p.str(args, "verb"); verb {
	case "COOK":
		c, missing, err := p.prepare(args)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			o := append(p.out[:0], `{"atoms":["lacking_some"],"values":{"item":`...)
			p.out = append(appendStr(o, line(strings.Join(missing, ", "), 80)), "}}"...)
			return nil // the rules refuse it and report what is lacking: nothing is kept
		}
		st.asked = c
		p.out = append(p.out[:0], `{"atoms":["laid_out","supplies"]}`...)
		return p.save(st)
	case "NEXT":
		kind, s := "work", step{}
		if c := st.now; c != nil && c.at >= 1 && c.at <= len(c.steps) {
			s = c.steps[c.at-1]
			switch {
			case c.at == len(c.steps):
				kind = "last"
			case s.minutes > 0:
				kind = "wait"
			}
		}
		o := append(append(append(p.out[:0], `{"atoms":["step_is(`...), kind...), `)"],"values":{`...)
		sep := ""
		if kind == "wait" {
			o = strconv.AppendInt(append(o, `"minutes":`...), int64(s.minutes), 10)
			sep = ","
		}
		if s.words != "" {
			o = appendStr(append(append(o, sep...), `"step":`...), s.words)
		}
		p.out = append(o, "}}"...)
		return nil
	default:
		return errors.New("verb: no readings for " + verb)
	}
}

// told: kitchen_told {"verb", "cmd", "done", "refused", "advanced", "reports"}: what the rules did with an act. A
// start done makes the recipe asked for the one under way; advanced moves to the next step; completed or failed ends
// it. A refusal moves nothing.
func (p *Plugin) told(args []byte) error {
	st, err := p.load()
	if err != nil {
		return err
	}
	cmd := p.str(args, "cmd")
	done, _ := p.get(args, "done")
	advanced, _ := p.get(args, "advanced")
	if cmd == "start" {
		if done == "true" && st.asked != nil {
			st.now = st.asked
			st.now.at = 0
		}
		st.asked = nil
	}
	if advanced == "true" && st.now != nil {
		st.now.at++
	}
	for i, n := 0, p.count(args, "reports"); i < n; i++ {
		r, _ := p.get(args, "reports."+strconv.Itoa(i))
		if r == "completed" && st.now != nil { // cooked to its end: what it used may be lower now
			if _, err := p.used(st.now.foods); err != nil {
				return err
			}
		}
		if r == "completed" || r == "failed" {
			st.now = nil
		}
	}
	p.out = append(p.out[:0], "{}"...)
	return p.save(st)
}

// prepare: the recipe the person named (its frame's recipe): a kept one (its id or name), its steps and the foods of
// its ingredients (staples never), and what of them the person said is out in her own store; what she was never told
// of is not lacking. No such recipe: the person's word alone, its steps unknown (each NEXT a step of work, never its
// last: the person says when it is done). Before 0.6.0 the steps came only from the person's Mealie, so a kept
// recipe was cooked with none (emulator, 2026-12-20: its last step never came, and a second COOK was refused).
func (p *Plugin) prepare(args []byte) (*cooking, []string, error) {
	words := p.str(args, "frame.recipe")
	c := &cooking{recipe: words}
	if words == "" {
		return c, nil, nil
	}
	kept, _, err := p.loadRecipes()
	if err != nil {
		return nil, nil, err
	}
	i := p.keptOne(kept, words)
	if i < 0 {
		return c, nil, nil
	}
	r := kept[i]
	c.recipe = r.name
	for _, text := range r.steps {
		if len(c.steps) == 30 {
			break
		}
		if strings.TrimSpace(text) != "" {
			c.steps = append(c.steps, step{words: stepWords(text), minutes: minutesIn(text)})
		}
	}
	for _, l := range r.ingredients {
		if in := parseLine(l, p.kitchen.staples); !in.Staple && strings.TrimSpace(in.Name) != "" {
			c.foods = append(c.foods, strings.TrimSpace(in.Name))
		}
	}
	pa, err := p.loadPantry()
	if err != nil {
		return nil, nil, err
	}
	var missing []string
	for _, f := range c.foods {
		for _, it := range pa.items {
			if it.level == "out" && sameFood(it.name, f) {
				missing = append(missing, f)
				break
			}
		}
	}
	return c, missing, nil
}

// load: the state in its data folder (none: nothing under way).
func (p *Plugin) load() (*state, error) {
	st := &state{}
	n, err := p.H.DataGet(cookingFile, p.state)
	if err != nil {
		return nil, errors.New("its state: " + err.Error())
	}
	if n == 0 {
		return st, nil
	}
	doc := p.state[:n]
	read := func(path string) *cooking {
		if _, ok := p.get(doc, path+".recipe"); !ok {
			return nil
		}
		c := &cooking{}
		c.recipe, _ = p.get(doc, path+".recipe")
		at, _ := p.get(doc, path+".at")
		c.at, _ = strconv.Atoi(at)
		for i, k := 0, p.count(doc, path+".steps"); i < k; i++ {
			m := path + ".steps." + strconv.Itoa(i) + "."
			w, _ := p.get(doc, m+"words")
			mins, _ := p.get(doc, m+"minutes")
			s := step{words: w}
			s.minutes, _ = strconv.Atoi(mins)
			c.steps = append(c.steps, s)
		}
		for i, k := 0, p.count(doc, path+".foods"); i < k; i++ {
			f, _ := p.get(doc, path+".foods."+strconv.Itoa(i))
			c.foods = append(c.foods, f)
		}
		return c
	}
	st.now, st.asked = read("now"), read("asked")
	return st, nil
}

// save: the state in its data folder, whole.
func (p *Plugin) save(st *state) error {
	o := append(p.state[:0], '{')
	put := func(key string, c *cooking) {
		if c == nil {
			return
		}
		if len(o) > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(appendStr(o, key), `:{"recipe":`...), c.recipe)
		o = strconv.AppendInt(append(o, `,"at":`...), int64(c.at), 10)
		o = append(o, `,"steps":[`...)
		for i, s := range c.steps {
			if i > 0 {
				o = append(o, ',')
			}
			o = appendStr(append(o, `{"words":`...), s.words)
			o = strconv.AppendInt(append(o, `,"minutes":`...), int64(s.minutes), 10)
			o = append(o, '}')
		}
		o = append(o, ']')
		if len(c.foods) > 0 {
			o = append(o, `,"foods":[`...)
			for i, f := range c.foods {
				if i > 0 {
					o = append(o, ',')
				}
				o = appendStr(o, f)
			}
			o = append(o, ']')
		}
		o = append(o, '}')
	}
	put("now", st.now)
	put("asked", st.asked)
	o = append(o, '}')
	p.state = o[:cap(o)] // its whole length again: data_get reads into it
	if err := p.H.DataSet(cookingFile, o); err != nil {
		return errors.New("its state: " + err.Error())
	}
	return nil
}

// stepWords: a step's first few words (its first clause, at most 40 characters), what a person sees and nothing else.
func stepWords(text string) string {
	if i := strings.IndexAny(text, ".;:,!?\n"); i > 0 {
		text = text[:i]
	}
	s := line(text, 40)
	if r, size := utf8.DecodeRuneInString(s); size > 0 && unicode.IsUpper(r) {
		s = string(unicode.ToLower(r)) + s[size:]
	}
	return s
}

// line: s as one line of at most n characters, of what a person can see (no controls, formats or invisible marks).
func line(s string, n int) string {
	var b strings.Builder
	space := false
	k := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = b.Len() > 0
			continue
		}
		if !unicode.IsPrint(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError {
			continue
		}
		if space {
			if k+1 >= n {
				break
			}
			b.WriteByte(' ')
			k++
			space = false
		}
		if k >= n {
			break
		}
		b.WriteRune(r)
		k++
	}
	return strings.TrimSpace(b.String())
}

// minutesIn: how long a step waits, as its words say ("simmer for 10 minutes", "bake 1 hour"); 0: it does not.
func minutesIn(text string) int {
	f := strings.Fields(strings.ToLower(text))
	for i := 0; i+1 < len(f); i++ {
		n, err := strconv.Atoi(strings.TrimRight(f[i], "-–"))
		if err != nil || n <= 0 {
			continue
		}
		unit := f[i+1]
		switch {
		case strings.HasPrefix(unit, "min"):
			return min(n, 1440)
		case strings.HasPrefix(unit, "hour"), strings.HasPrefix(unit, "hr"):
			return min(n*60, 1440)
		}
	}
	return 0
}
