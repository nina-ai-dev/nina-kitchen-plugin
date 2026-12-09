package plugin

import (
	"errors"
	"strconv"
	"strings"
)

// Grocy's API (its stock, what runs short, its shopping lists), as Grocy 4 serves it.

const grocySource = "Grocy (the person's own)"

// products: Grocy's products (id → name), read into p.aux.
func (p *Plugin) products() (map[string]string, error) {
	doc, err := p.ask(p.grocy, "GET", "/api/objects/products", nil, p.aux)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i, n := 0, p.count(doc, ""); i < n; i++ {
		m := strconv.Itoa(i) + "."
		id, _ := p.get(doc, m+"id")
		name, _ := p.get(doc, m+"name")
		out[id] = name
	}
	return out, nil
}

// grocyItems: a Grocy shopping list's lines, each named by its product or its note.
func (p *Plugin) grocyItems(list string) error {
	if _, err := strconv.Atoi(list); err != nil {
		return errors.New("list: not a Grocy list's id")
	}
	names, err := p.products()
	if err != nil {
		return err
	}
	doc, err := p.ask(p.grocy, "GET", "/api/objects/shopping_list?query%5B%5D="+queryEscape("shopping_list_id="+list), nil, p.buf)
	if err != nil {
		return err
	}
	o := append(p.out[:0], `{"items":[`...)
	for i, n := 0, p.count(doc, ""); i < n; i++ {
		m := strconv.Itoa(i) + "."
		if i > 0 {
			o = append(o, ',')
		}
		id, _ := p.get(doc, m+"id")
		o = appendStr(append(o, `{"id":`...), id)
		pid, _ := p.get(doc, m+"product_id")
		note, _ := p.get(doc, m+"note")
		name := names[pid]
		if name == "" {
			name, note = note, ""
		}
		o = appendStr(append(o, `,"name":`...), name)
		o = p.num(o, doc, m+"amount", "quantity")
		if note != "" {
			o = appendStr(append(o, `,"note":`...), note)
		}
		if v, _ := p.get(doc, m+"done"); v == "1" || v == "true" {
			o = append(o, `,"checked":true`...)
		}
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), grocySource)
	p.out = append(o, '}')
	return nil
}

// grocyAdd: a product Grocy knows by that name added to its list; another thing as a line in words.
func (p *Plugin) grocyAdd(list, name string, q float64, note string) error {
	lid, err := strconv.Atoi(list)
	if err != nil {
		return errors.New("list: not a Grocy list's id")
	}
	names, err := p.products()
	if err != nil {
		return err
	}
	pid := ""
	for id, n := range names {
		if strings.EqualFold(strings.TrimSpace(n), name) {
			pid = id
			break
		}
	}
	var b []byte
	path := "/api/objects/shopping_list"
	if pid != "" {
		path = "/api/stock/shoppinglist/add-product"
		b = append([]byte(`{"product_id":`), pid...)
		b = strconv.AppendInt(append(b, `,"list_id":`...), int64(lid), 10)
		b = strconv.AppendFloat(append(b, `,"product_amount":`...), q, 'f', -1, 64)
		b = appendStr(append(b, `,"note":`...), note)
	} else {
		text := name
		if note != "" {
			text += " (" + note + ")"
		}
		b = strconv.AppendInt([]byte(`{"shopping_list_id":`), int64(lid), 10)
		b = appendStr(append(b, `,"note":`...), text)
		b = strconv.AppendFloat(append(b, `,"amount":`...), q, 'f', -1, 64)
	}
	b = append(b, '}')
	if _, err := p.ask(p.grocy, "POST", path, b, p.buf); err != nil {
		return err
	}
	p.done(p.grocy, "added "+name+" to the list")
	return nil
}

// grocyDone: a line of a Grocy list marked done.
func (p *Plugin) grocyDone(item string) error {
	if _, err := strconv.Atoi(item); err != nil {
		return errors.New("item: not a Grocy line's id")
	}
	if _, err := p.ask(p.grocy, "PUT", "/api/objects/shopping_list/"+item, []byte(`{"done":1}`), p.buf); err != nil {
		return err
	}
	p.done(p.grocy, "checked off")
	return nil
}

// stock: provisions_stock {"words"} → {"stock": [{product, amount, best_before}], "short": [{product, missing}],
// "due": [{product, best_before}], "source"}: what is in, what runs short of its minimum, what is due soon.
func (p *Plugin) stock(args []byte) error {
	words := strings.ToLower(p.str(args, "words"))
	match := func(name string) bool { return words == "" || strings.Contains(strings.ToLower(name), words) }
	doc, err := p.ask(p.grocy, "GET", "/api/stock", nil, p.buf)
	if err != nil {
		return err
	}
	o := append(p.out[:0], `{"stock":[`...)
	k := 0
	for i, n := 0, p.count(doc, ""); i < n && k < 60; i++ {
		m := strconv.Itoa(i) + "."
		name, _ := p.get(doc, m+"product.name")
		if !match(name) {
			continue
		}
		if k++; k > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"product":`...), name)
		o = p.num(o, doc, m+"amount", "amount")
		if v, _ := p.get(doc, m+"best_before_date"); v != "" && !strings.HasPrefix(v, "2999") {
			o = appendStr(append(o, `,"best_before":`...), v)
		}
		o = append(o, '}')
	}
	doc, err = p.ask(p.grocy, "GET", "/api/stock/volatile?due_soon_days=3", nil, p.buf)
	if err != nil {
		return err
	}
	o = append(o, `],"short":[`...)
	k = 0
	for i, n := 0, p.count(doc, "missing_products"); i < n; i++ {
		m := "missing_products." + strconv.Itoa(i) + "."
		name, _ := p.get(doc, m+"name")
		if !match(name) {
			continue
		}
		if k++; k > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"product":`...), name)
		o = p.num(o, doc, m+"amount_missing", "missing")
		o = append(o, '}')
	}
	o = append(o, `],"due":[`...)
	k = 0
	for i, n := 0, p.count(doc, "due_products"); i < n; i++ {
		m := "due_products." + strconv.Itoa(i) + "."
		name, _ := p.get(doc, m+"product.name")
		if !match(name) {
			continue
		}
		if k++; k > 1 {
			o = append(o, ',')
		}
		o = appendStr(append(o, `{"product":`...), name)
		o = p.field(o, doc, m+"best_before_date", "best_before")
		o = append(o, '}')
	}
	o = appendStr(append(o, `],"source":`...), grocySource)
	p.out = append(o, '}')
	return nil
}
