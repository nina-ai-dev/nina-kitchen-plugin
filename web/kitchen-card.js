// nina-kitchen-card: the kitchen plugin's card (cards.json: on her Home page, collapsed: what runs low and how many are
// on the list; opened large, the same in full: what runs low, each with "on the list", and the shopping list, ticked
// off as bought, added to by typing). Only her catalog's elements, no style of its own (nina-live
// docs/design/plugin-cards.md). It talks to the plugin's module through her panel (plugin_call to its /ui/...) and
// follows its kitchen_state events: a change by her voice shows here too.
await customElements.whenDefined("nina-whatsapp-card"); // nina-cards.js loaded: window.Nina is there
const { Base, api, stream } = window.Nina;
const call = (path, body) => api("/api/do", { action: "plugin_call", arg: JSON.stringify({ plugin: "kitchen", path, body: body || {} }) });
const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

class NinaKitchenCard extends Base {
  setConfig(c) {
    this.c = c || {};
    if (this.root) return;
    const el = this.frame("agenda", 2, "mdi:pot-steam", "Kitchen", "");
    el.innerHTML = `
      <div class="low"></div>
      <div class="shopping"></div>
      <div class="row add"><input class="name" maxlength="80" placeholder="Add to the list"><button class="put">Add</button></div>
      <div class="note msg"></div>`;
    const q = (x) => this.root.querySelector(x);
    const add = () => { const n = q(".name").value.trim(); if (n) this.act("/ui/add", { name: n }, () => (q(".name").value = "")); };
    q(".put").addEventListener("click", add);
    q(".name").addEventListener("keydown", (e) => { if (e.key === "Enter") add(); });
    if (!this.c.expanded) q(".add").hidden = true; // collapsed: its head and what runs low
  }
  getCardSize() { return this.c?.expanded ? 6 : 2; }
  async act(path, body, done) {
    const m = this.root.querySelector(".msg");
    m.textContent = "";
    const r = await call(path, body).catch((e) => ({ error: String(e) }));
    if (r?.error) { m.textContent = r.error; return; }
    done?.();
    if (r && r.stock !== undefined) this.take(r);
  }
  connectedCallback() {
    if (this.listening) return;
    this.listening = true;
    stream().addEventListener("ev", (m) => {
      const e = JSON.parse(m.data);
      if (e.ev === "plugin" && e.plugin === "kitchen" && e.event === "kitchen_state") this.take(e.data || e);
    });
    this.act("/ui/state");
  }
  take(st) {
    const q = (x) => this.root.querySelector(x), big = !!this.c.expanded;
    const short = st.stock?.short || [], items = (st.list?.items || []).filter((i) => !i.checked);
    const onList = new Set(items.map((i) => i.name.toLowerCase()));
    q(".sub").textContent = [short.length ? "running low: " + short.map((s) => s.product).join(", ") : "nothing running low",
      st.list ? `${items.length} on the list` : st.lists ? `the list is in ${st.lists}` : ""].filter(Boolean).join(" · ");
    const low = q(".low");
    low.innerHTML = short.length ? `<div class="list">${short.map((s) => `<div class="item" data-name="${esc(s.product)}">
      <div class="when">${esc(s.level)}</div><div class="what">${esc(s.product)}</div>
      ${st.list && !onList.has(s.product.toLowerCase()) ? `<button class="ghost onlist">on the list</button>` : ""}</div>`).join("")}</div>` : "";
    low.querySelectorAll("button.onlist").forEach((b) => b.addEventListener("click", () => this.act("/ui/add", { name: b.closest(".item").dataset.name })));
    const sh = q(".shopping");
    sh.hidden = !big;
    if (!st.list) { sh.innerHTML = st.lists ? `<div class="note">Your shopping list is in ${esc(st.lists)}.</div>` : ""; q(".add").hidden = true; return; }
    sh.innerHTML = items.length ? `<div class="list">${items.map((i) => `<div class="item" data-id="${esc(i.id)}">
      <div class="when">${i.quantity ? esc(i.quantity) : ""}</div><div class="what">${esc(i.name)}</div>
      <button class="ghost tick" title="Bought">✓</button></div>`).join("")}</div>` : `<div class="empty">The shopping list is empty.</div>`;
    sh.querySelectorAll("button.tick").forEach((b) => b.addEventListener("click", () => this.act("/ui/tick", { item: b.closest(".item").dataset.id })));
  }
}
customElements.define("nina-kitchen-card", NinaKitchenCard);
