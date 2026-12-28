# The kitchen plugin: a design (2026-12-10, for review; nothing renamed, nothing released)

> **0.6.6 (2026-12-28): what the person tells of their kitchen is her task's** (kitchen_stock says so: "we have two
> litres of milk in the fridge" had gone to home_told, her note of the person).
>
> **0.6.5 (2026-12-28): keeping a recipe is her task's** (kitchen_recipes says so: "keep that one" had gone to home_kitchen,
> which starts cooking, and was refused).
>
> **0.6.4 (2026-12-28): kitchen_keep with nothing read names the way** (find one with web_search, read its page with
> kitchen_page, then keep it: a task that called kitchen_keep first gave up on "read its page first").
>
> **0.6.3 (2026-12-28): a site that refuses programs** (kitchen_page on 401, 402, 403 or 429 tells her task the site
> does not let a program read its pages and to take another result's page, from another site; a task given only "the
> page answered 403" gave up on the first result).
>
> **0.6.2 (2026-12-20): her stock found by where food is kept** (kitchen_stock names the pantry, cupboard, fridge and
> freezer: "what do we have in the pantry" had gone to the home's rooms).
>
> **0.6.1 (2026-12-20): no settings; recipes scaled when asked** (README.md, "No settings").
>
> **0.6.0 (2026-12-20): Mealie and Grocy are taken out.** The user: "We deprecated those in design ... Both are replaced
> by web search approach and storing grocery locally in the table on Google Documents." What follows about Mealie
> and Grocy is the design as it was reviewed on 2026-12-10, kept as the record. Now: README.md; the Google Doc table:
> s-e9fa3bef step 3.

**Built in 0.3.0** (route A below): `domains/kitchen` and `domains/PIN`, the host tools `kitchen_readings` and
`kitchen_told` (README.md), Nina's side in nina-live `core/packages.go` (design: nina-live
`docs/design/module-hosts.md`). What follows is the design as it was reviewed.

The maintainer (2026-12-10): one plugin with the kitchen, not two. This repo's module (the person's Mealie and
Grocy) and nina-narratives `plugins/kitchen` (the cooking procedure's rules, no provider) become one plugin,
`kitchen`, kind `full`: the WASM module and the kitchen's rule package beside it.

## What there is today

| Part | Where | What it does |
|---|---|---|
| The module | this repo, 0.1.0 | ten tools over Mealie (lists, recipes, the week's meals) and Grocy (stock, what runs short), tied by its port (`port.llp`) |
| The kitchen's rules | nina-narratives `plugins/kitchen` (`kitchen.llp`, `port.llp`, `port.rows`, `host.yaml`, `intent.yaml`, `domain.yaml`, `joint.py`, `sim/`) | a procedure in steps: `start next pause resume stop`; readings in: `laid_out`, `lacking_some`, `supplies`, `step_is(work\|wait\|last)`, `cmd`; reports out: `wait_begun` (a timer idea), `lacking` (edges `short(food)`, readings `coming(cooking)`), `completed`, `failed` |
| Its composition | nina-narratives `workspaces/persona-kitchen/domains/kitchen` (a member copy with `kitchen_domain.llp`) | certified there (`kitchen 7 traces`, `joint.py`); **not** in the home's composition (`devices/`) |
| Its host | `nina_world.host:kitchen`, the SITL's (Python); the readings come from the person's report (`cognition/interfaces/world/kitchen.yaml`) | **nina-live has no kitchen host**: in her home today the package would run with nobody writing its readings or acting on its reports |

How Home Assistant ships its packages is the other way round from the brief's "a pinned copy as HA does": in
nina-ha-plugin, `domains/<pkg>` is the source, with `domains/images.golden`, and nina-narratives `devices/<pkg>` are
links into it. Two ways for the kitchen:

- **A (the brief's): the catalog is the reference.** nina-narratives `plugins/kitchen` stays where the rules are
  written and certified. This repo carries `domains/kitchen/` copied at a nina-narratives commit, with `PIN`
  (that commit) and `image.golden`. Its CI checks that the copy is byte-for-byte the pinned commit's and builds the
  image against the golden. A rule change is made there, then the pin is moved here.
- **B (Home Assistant's): the plugin is the source**, and nina-narratives links it.

**Recommended: A**, while the rules are still yours to change week by week. Moving to B later is one move with its
history, as Home Assistant's packages were.

## The joins that make one plugin worth it

### 1. A Mealie recipe is what COOK starts

`provisions_recipe` gives the recipe's ingredients and its steps (text). `COOK {recipe}` is `begin cooking` about
`recipe` (its port). The kitchen then needs, per step, `step_is(work|wait|last)`, and `advanced` and `wait_begun`
acted on.

- **Works with `kitchen.llp` unchanged.** The rules say nothing of what a step is ("what the steps, the supplies
  and the tools ARE is the host's"). The host reads the recipe's steps and gives the kind of each: the last one is
  `last`; one that names a time to wait ("simmer 18 minutes") is `wait`, with its minutes as `wait_begun`'s frame;
  any other is `work`.
- **Missing, and not rules: a host in her process.** nina-live routes a rule package's host to a module only for
  `home: true` modules (`app/remotehome.go`, `nina_home_host`: Home Assistant's glow). The kitchen needs that route
  for any module that declares a package (nina-live), or a kitchen host in nina-live itself. Recommended: the
  general route. The module then holds the recipe being cooked and its step pointer.
- Classifying a step as `wait` from its text is a heuristic: a recipe step "leave to rest overnight" is a wait
  her timers should not run. The host gives `wait` only for minutes it can read (at most a few hours); any other
  step is `work`.

### 2. The kitchen's `lacking` gives `short(food)`, and an entry is added by the module's tool

`start_lacking` refuses `start` and reports `lacking`, frame `[item]`. Its port turns it into the edges
`short(food)` and the reading `coming(cooking)`. Her planner then plans `add entry`.

- **Works unchanged, seen live tonight** (the plan gate, nina-live 5542619). For "dinner, food short" her plan's
  answer named `add entry: home_agenda (intent TODO), provisions_add (provisioning), provisions_recipe_to_list
  (provisioning)`, and said cooking is the person's own to do.
- **What the add needs and the rules do not carry: which food.** `short(food)` is the class, and the item names
  are the report's frame. They reach the voice with the report, and the add tool takes them from there.
  `provisions_recipe_to_list` sidesteps it: the recipe's own ingredients, one deed. To check in the live gate, not a
  rule change.

### 3. Grocy's stock is the kitchen's `supplies`, and the source of short and restocked

- **Works unchanged: `lacking_some`.** The host compares the recipe's ingredients with Grocy's stock
  (`provisions_stock`). An ingredient Grocy has none of is `lacking_some`, with the missing names as the frame.
- **Needs a decision: `laid_out` is not "in stock".** `laid_out` means the supplies are out on the counter (the
  person's report today), and `start` consumes `laid_out * supplies`. Grocy can say "it is in the house"; it cannot
  say "it is laid out". Either the person still says it (unchanged), or the rules gain a reading `in_stock` that
  `start` accepts in place of `laid_out`, which would be a rule change.
- **Short and restocked outside cooking** (Grocy's "below its minimum", a product bought again): edges for her
  ontology from a provider, not the kitchen's rules. This is your alignment step 5 ("Grocy restocked: do not
  code it"). Listed, not designed here.

### The rule changes this needs (yours; none made)

1. **The kitchen in the home's composition** (`devices/`), with its image re-pinned and certified. Today it is
   only in `workspaces/persona-kitchen`.
2. **The bridge's `recipe`.** `bridge.yaml` ties `recipe` as `{match: broad, class: cooking}`. The provisioning
   field (2026-12-09) has the class `recipe`, and this module's adapter uses it. Should COOK's `about: recipe` be
   `{match: exact, class: recipe}`?
3. **`in_stock` beside `laid_out`** (join 3), if Grocy is to let a recipe start without the person's word.
4. **Short and restocked from Grocy** (join 3): alignment step 5.

Not rules, but needed:

5. **nina-live:** a module's rule package hosted by the module (join 1).
6. **This repo:** the host's code, which is recipe steps to `step_is` and `wait_begun`, stock to `lacking_some`,
   and the procedure's state, with tests against `plugins/kitchen/sim`'s traces.

## Tool names: keep `provisions_*` or rename to `kitchen_*`

| | Keep `provisions_*` | Rename to `kitchen_*` |
|---|---|---|
| Adapter (`port.llp`, `host.yaml`) | none | 37 lines |
| Manifest (`plugin.yaml`) | none | 10 names; descriptions unchanged |
| Module (`plugin/*.go`) | none | the dispatch and error texts: 25 uses in 3 files |
| Module tests | none | 23 uses in 1 file |
| README | none | 10 uses |
| nina-live | none | 2 uses in `app/adapter_test.go` (a fixture; it would still pass) |
| nina-narratives, marketplace | none | none use them |
| Her skill text | none | this plugin has no `skill/`; her tasks see the tools' own descriptions |
| A deployment | none | none runs 0.1.0 with a Mealie or Grocy set up (listed yesterday) |

**Recommended: rename now** (`kitchen_lists`, `kitchen_items`, `kitchen_add`, `kitchen_remove`,
`kitchen_recipes`, `kitchen_recipe`, `kitchen_recipe_to_list`, `kitchen_week`, `kitchen_plan`, `kitchen_stock`).
It is mechanical and about 80 lines today, and it only grows. Her plan answers name the tool beside the plugin
("`provisions_add` (kitchen)"), so one name for both reads better to her and to the person. Steps match tools by
the adapter's pair, never by name, so the planner is unaffected.

## Renaming the repository and the listing (steps; none taken)

1. GitHub: rename `nina-ai-dev/nina-provisioning-plugin` to `nina-kitchen-plugin` (the maintainer or you).
   GitHub redirects the old address. Releases and their assets stay.
2. This repo:
   - `go.mod`'s module path and its imports;
   - `cmd/nina-provisioning` to `cmd/nina-kitchen`;
   - `plugin.yaml` `name: kitchen`, `kind: full`, `wasm: nina-kitchen.wasm`, `domains: [kitchen]`;
   - `release.yml`'s artifact name;
   - the README and NOTICE;
   - version 0.2.0 (a new name and a new kind).
3. **Her saved settings:** her plugin data folder (`plugins-data/<name>`) and her Settings card are keyed by the
   plugin's name. A Mealie or Grocy address and token saved as `provisioning` are not seen by `kitchen`. Say so in
   the release notes; nobody has one saved yet, as far as I know.
4. nina-plugins: the `provisioning` entry becomes `kitchen` (repo, sha, version, kind `full`, description).
   `check.py --fetch --ontology` should then be all ok. A Nina that installed `provisioning` keeps it until it is
   removed.
5. nina-narratives: `plugins/kitchen/README.md` ("here until it has a repository of its own") names the repository.
   The field `ontology/fields/provisioning.yaml` keeps its name: a field is not a plugin.
6. nina-live: the harness's `PROVISIONING=1` (scripts/harness/office.sh) becomes `KITCHEN=1`.
