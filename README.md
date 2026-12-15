# nina-kitchen-plugin

Shopping and cooking for [Nina](https://github.com/nina-ai-dev/nina-live), from the person's own
[Mealie](https://mealie.io) (shopping lists, recipes, the week's meals) and [Grocy](https://grocy.info) (what is in
stock, what runs short, its shopping lists). Both are self-hosted: Nina reaches the instance at the address and with
the API token the person sets on this plugin's card in her Settings. Either one may be left out. It buys and orders
nothing.

Built *ontology first* (nina-narratives `methodology/ONTOLOGY-FIRST.md`): her provisioning field
(`ontology/fields/provisioning.yaml`) was written before any provider, and this plugin answers in its terms.

| Tool | The field's operation | Service |
|---|---|---|
| `kitchen_lists` | list lists (read) | Mealie, Grocy |
| `kitchen_items {list}` | list items (read) | Mealie, Grocy |
| `kitchen_add {list, name, quantity, note}` | add an entry (a deed: her rules are asked first) | Mealie, Grocy |
| `kitchen_remove {list, item}` | remove an entry: checked off (a deed) | Mealie, Grocy |
| `kitchen_recipes {words, top}` | find recipes (read) | Mealie |
| `kitchen_recipe {recipe}` | read a recipe (read) | Mealie |
| `kitchen_recipe_to_list {recipe, list}` | a recipe's ingredients on the list (a deed) | Mealie |
| `kitchen_week {from, days}` | read the week's plan (read) | Mealie |
| `kitchen_plan {date, meal, recipe \| title}` | plan a meal (a deed) | Mealie |
| `kitchen_stock {words}` | stock, what runs short, what is due (read) | Grocy |

## 0.3.2: the week's plan, what is coming

Its `host.yaml` names `coming: {cooking: {read: kitchen_week, list: meals, day: date, title: name, args: {from:
$today, days: 1}}}`: Nina reads today's meals from Mealie at the stock's moments (and after a meal planned by her),
and a meal planned today is her reading `coming(cooking)` (nina-live `core/coming.go`). When the pantry is short while
a meal is coming, her rules propose an entry for the shopping list; she does not add it: she tells the person what
runs low and what is planned, and offers to put it on the list. Their yes is a request like any other
(`kitchen_add`). `kitchen_week` gives each meal a `name`: its recipe's, else its title (a note on the plan). Without
Mealie nothing is coming. The rules (`domains/`) are those of 0.3.1: the pin and `package_sha256` are unchanged.

## 0.3.1: the pantry, and the recipe as her class

Its `host.yaml` names `stock: {food: {read: kitchen_stock, short: short}}`: Nina reads `kitchen_stock` when she
starts, at each change of the day's part and after an entry or a cooking of hers, and its `short` list (Grocy's
products under their minimum) is her planner's `short(food)` or `have(food)`, and her rules' edge `short(food)` or
`restocked(food)` when it changes (nina-live `core/stock.go`). Grocy does not say which products are food: a household
supply kept there is read as food too. Without Grocy the stock is not known, neither short nor there. The rules are
pinned again at catalog 2865117 (its bridge: the recipe is her class `recipe`, the procedure the concept `cooking`;
no rule changed, the image is the same), so the listing's `package_sha256` is new.

## 0.3.0: the kitchen's own rules

It brings the kitchen's rules (`domains/kitchen`: nina-narratives `plugins/kitchen`, certified there, its image built
by metisc; pinned in `domains/PIN`). Nina runs them beside her own (nina-live `core/packages.go`) when its digest is
the `package_sha256` its marketplace listing pins, and her card `home_kitchen` (COOK a recipe, NEXT, PAUSE, RESUME,
STOP) asks her rules about each act first. This module is their host, through two tools her host calls (hosted
in `port.llp`, named in `host.yaml`: never a task's):

- `kitchen_readings {verb, frame}`: before COOK, whether the recipe's foods that Grocy keeps are in stock (`laid_out,
  supplies`, or `lacking_some` with their names); without Mealie or Grocy, the person's word is enough. Before NEXT,
  the kind of the step now (`step_is(work|wait|last)`), its first words and a wait's minutes (her timer's name).
- `kitchen_told {verb, cmd, done, refused, advanced, reports}`: what the rules did with an act. The cooking (its
  recipe, its steps, the step now: `kitchen-cooking.json` in its data folder) moves only by that: a refused NEXT moves
  nothing, `advanced` goes to the next step, `completed` or `failed` ends it.

A cooking under way ends when Nina restarts (her rules' state starts empty), and she says so.

## 0.2.0: it was the provisioning plugin

Until 0.1.0 this was `nina-provisioning-plugin` (plugin `provisioning`, tools `provisions_*`). From 0.2.0 it is the
kitchen plugin (`kitchen`, tools `kitchen_*`); its tools do what they did. The kitchen's own rules (a recipe cooked in
steps: nina-narratives `plugins/kitchen`) are to join it (KITCHEN.md). **A Mealie or Grocy address and token saved on
the `provisioning` card are not seen by `kitchen`:** her Settings and its data folder go by the plugin's name. Set them
again on the kitchen plugin's card, and remove the provisioning plugin.

## Its settings

On its card in Nina's Settings: `mealie_url` and `mealie_token` (Mealie: your profile, API Tokens), `grocy_url` and
`grocy_key` (Grocy: the wrench menu, Manage API keys). The tokens stay in Nina's data folder: never in a repository,
never in her log; a refused token is said as such, without it.

## How Nina takes it in

A WASM module in her own process (her contract: nina-live `wasmplug/ABI.md`), the same file on a Pi, a PC and a
phone. Its port (`port.llp`, compiled to `port.rows`) ties each tool to her ontology: the reads are called as they are, the deeds (an entry on a
list, a meal planned) are asked of her rules first.

## Build and test

    CGO_ENABLED=0 go test ./...      # the module in Nina's own module host, on invented answers of Mealie and Grocy;
                                     # the kitchen's traces (domains/kitchen/sim) replayed against it; its digest
    tinygo build -target=wasip1 -buildmode=c-shared -no-debug -opt=z -o nina-kitchen.wasm ./cmd/nina-kitchen

GPL-3.0 (LICENSE).
