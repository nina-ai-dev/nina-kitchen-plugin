# nina-kitchen-plugin

Shopping and cooking for [Nina](https://github.com/nina-ai-dev/nina-live), kept by her: nothing to host, nothing to
sign in to. What is in the kitchen and what runs low, one shopping list, the recipes the person keeps from a page's
address, a kept recipe cooked step by step, and a calorie estimate. It buys and orders nothing.

Built *ontology first* (nina-narratives `methodology/ONTOLOGY-FIRST.md`): her provisioning field
(`ontology/fields/provisioning.yaml`) was written before any provider, and this plugin answers in its terms.

| Tool | The field's operation |
|---|---|
| `kitchen_lists` | list lists (read): its own one, `own:shopping` |
| `kitchen_items {list}` | list items (read) |
| `kitchen_add {list, name, quantity, note}` | add an entry (a deed: her rules are asked first); "two lemons" is lemons, 2 |
| `kitchen_remove {list, item}` | remove an entry: checked off (a deed); bought, the food is in again |
| `kitchen_recipe_to_list {recipe}` | a kept recipe's ingredients on the list (a deed), staples never, none twice |
| `kitchen_recipes {words, top}` | find kept recipes (read) |
| `kitchen_recipe {recipe, servings, times}` | read a kept recipe, with what of it is out and an estimate; scaled for servings or times asked (read) |
| `kitchen_page {url}` | read a page's recipe (its schema.org Recipe), held to keep |
| `kitchen_keep` / `kitchen_forget {recipe}` | keep the recipe last read / forget a kept one (deeds) |
| `kitchen_stock {words}` | what is in, what runs short, what is due (read) |
| `kitchen_note {name, level, count, store, good_until}` | the person's report of what is in (a deed) |
| `kitchen_estimate {lines, servings}` | about how many calories (read): an estimate, never advice |

Finding a recipe: her tasks search the web for recipe pages (the search plugin's `web_search`), read one with
`kitchen_page`, and keep it with `kitchen_keep` when the person wants it.

## 0.6.0: Mealie and Grocy taken out

The user, 2026-12-20: "We deprecated those in design ... Both are replaced by web search approach and storing grocery
locally in the table on Google Documents." Its Mealie and Grocy code, their settings, and the Mealie-only tools
(`kitchen_week`, `kitchen_plan`) are gone; `kitchen_recipe_to_list` puts a kept recipe on its own list. A card filled
in before (their addresses and tokens) is read as nothing. Its self-check says `well` from its start (before, with
neither service set, it said `unset`, which her Settings showed as not set up). The groceries' Google Doc table is to
come (s-e9fa3bef, step 3, for review). A cooking now takes its steps and foods from the kept recipe (before, only from
Mealie: a kept recipe was cooked with no steps, its last never came, and a second COOK was refused as under way). The
rules (`domains/`) are unchanged: the pin and `package_sha256` are the same.

## The kitchen's own rules

It brings the kitchen's rules (`domains/kitchen`: nina-narratives `plugins/kitchen`, certified there, its image built
by metisc; pinned in `domains/PIN`). Nina runs them beside her own (nina-live `core/packages.go`) when its digest is
the `package_sha256` its marketplace listing pins, and her card `home_kitchen` (COOK a recipe, NEXT, PAUSE, RESUME,
STOP) asks her rules about each act first. This module is their host, through two tools her host calls (hosted
in `port.llp`, named in `host.yaml`: never a task's):

- `kitchen_readings {verb, frame}`: before COOK, the kept recipe named and whether any of its foods (staples never)
  the person said is out (`laid_out, supplies`, or `lacking_some` with their names); a recipe never kept: the person's
  word is enough, its steps unknown. Before NEXT, the kind of the step now (`step_is(work|wait|last)`), its first
  words and a wait's minutes (her timer's name).
- `kitchen_told {verb, cmd, done, refused, advanced, reports}`: what the rules did with an act. The cooking (its
  recipe, its steps, the step now: `kitchen-cooking.json` in its data folder) moves only by that: a refused NEXT moves
  nothing, `advanced` goes to the next step, `completed` or `failed` ends it; completed, what it used is lowered one
  level in her store, as her observation ("may be"), never the person's word.

Its stock (`host.yaml`'s `stock:`): Nina reads `kitchen_stock`'s `short` list at her moments (nina-live
`core/stock.go`).

## No settings (0.6.1)

It has none since 0.6.1 (the user, 2026-12-20: "delete config from kitchen plugin"). The staples are always salt,
pepper, oil, water and sugar: never put on a list, never missing from a recipe. A recipe is scaled when the person asks:
`kitchen_recipe {recipe, servings}` (how many, in the recipe's own yield: servings, or pieces where it says "Makes 12")
or `{recipe, times}` (2: double, 0.5: half) works each ingredient's leading quantity out again ("100g plain flour" for
twice: "200g plain flour"), keeps a line with no number as written, says the factor after one counted in words ("a
pinch of salt (×2)"), and says by how much (`scaled`); its steps keep the recipe's own quantities. A recipe whose page
says no yield is taken as written for 2. Before 0.6.1 its Settings card had `household` (only this "for 2"), `staples`
and `stores` (shown nowhere: unused).

## How Nina takes it in

A WASM module in her own process (her contract: nina-live `wasmplug/ABI.md`), the same file on a Pi, a PC and a
phone. Its port (`port.llp`, compiled to `port.rows`) ties each tool to her ontology: the reads are called as they
are, the deeds are asked of her rules first.

## Build and test

    CGO_ENABLED=0 go test -count=1 ./...   # the module in Nina's own module host, on invented pages; the kitchen's
                                           # traces (domains/kitchen/sim) replayed against it; its digest
    tinygo build -target=wasip1 -buildmode=c-shared -no-debug -opt=z -o nina-kitchen.wasm ./cmd/nina-kitchen

(`-count=1`: the module tests build the module themselves, which Go's test cache does not see.)

GPL-3.0 (LICENSE).
