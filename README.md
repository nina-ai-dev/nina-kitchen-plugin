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
phone. Its `ontology.yaml` ties each tool to her ontology: the reads are called as they are, the deeds (an entry on a
list, a meal planned) are asked of her rules first.

## Build and test

    CGO_ENABLED=0 go test ./...      # the module in Nina's own module host, on invented answers of Mealie and Grocy
    tinygo build -target=wasip1 -buildmode=c-shared -no-debug -opt=z -o nina-kitchen.wasm ./cmd/nina-kitchen

GPL-3.0 (LICENSE).
