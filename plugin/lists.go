package plugin

import (
	"errors"
	"strconv"
	"strings"
)

// Its shopping list, its own one (own:shopping, kept in pantry.json beside what is in). The person's Mealie and Grocy
// were taken out (the user, 2026-12-20: "We deprecated those in design ... Both are replaced by web search approach
// and storing grocery locally in the table on Google Documents"); the Google table is to come (s-e9fa3bef step 3).

// lists: kitchen_lists → {"lists": [{id, name, source}]}: its own list, one.
func (p *Plugin) lists() error {
	o := p.listLine(append(p.out[:0], `{"lists":[`...), ownList, "Shopping list", ownSource)
	p.out = append(o, ']', '}')
	return nil
}

func (p *Plugin) listLine(o []byte, id, name, src string) []byte {
	if o[len(o)-1] != '[' {
		o = append(o, ',')
	}
	o = appendStr(append(o, `{"id":`...), id)
	o = appendStr(append(o, `,"name":`...), name)
	o = appendStr(append(o, `,"source":`...), src)
	return append(o, '}')
}

// recipeToList: kitchen_recipe_to_list {"recipe": a kept one's id or name}: its ingredients on its own list (the
// deed add entry: one deed, its entries), each by its food's name; staples never, one already on the list and not
// yet bought not twice.
func (p *Plugin) recipeToList(args []byte) error {
	kept, _, err := p.loadRecipes()
	if err != nil {
		return err
	}
	i := p.keptOne(kept, p.str(args, "recipe"))
	if i < 0 {
		return errors.New("recipe: a kept recipe's id or name (kitchen_recipes)")
	}
	pa, err := p.loadPantry()
	if err != nil {
		return err
	}
	var added, there []string
	for _, l := range kept[i].ingredients {
		in := parseLine(l, p.kitchen.staples)
		name := strings.TrimSpace(in.Name)
		if in.Staple || name == "" || len(name) > 80 {
			continue
		}
		dup := false
		for _, e := range pa.list {
			if !e.checked && key(e.name) == key(name) {
				dup = true
				break
			}
		}
		if dup {
			there = append(there, name)
			continue
		}
		pa.list = append(pa.list, entry{id: strconv.Itoa(pa.nextID), name: name, note: clip("for "+kept[i].name, 120)})
		pa.nextID++
		added = append(added, name)
	}
	if len(added) == 0 {
		what := "nothing to add: its ingredients are staples"
		if len(there) > 0 {
			what = "nothing to add: " + strings.Join(there, ", ") + " already on the shopping list"
		}
		p.ownDone(what)
		return nil
	}
	if err := p.savePantry(pa); err != nil {
		return err
	}
	what := "added " + strings.Join(added, ", ") + " to the shopping list, for " + kept[i].name
	if len(there) > 0 {
		what += " (" + strings.Join(there, ", ") + " already on it)"
	}
	p.ownDone(what)
	return nil
}
