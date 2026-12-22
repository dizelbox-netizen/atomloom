"use strict";
const assert = require("node:assert/strict");
const path = require("node:path");
const folder = path.resolve(process.argv[2], "webui/assets");
for (const f of ["position_protection.js", "profit_watch.js"]) require(path.join(folder, f));

const {exitHTML} = globalThis.TraderTipPositionProtection;
const watch = globalThis.TraderTipProfitWatch;
const escape = value => value.replaceAll("<", "&lt;").replaceAll(">", "&gt;");
const now = Date.UTC(2026, 11, 21, 8, 0, 0);
const title = "Выход по формуле не завершён";
const view = {exit: {state: "review", remaining: 3, reason: "<x>"}, protection: {state: "formula"}};
const portfolio = {sandbox: true, positions: [{ticker: "SBER", qty: 3}], positionReferences: {SBER: view}};
const line = (current=true) => exitHTML(view, current, escape);
function card(current=true) {
  const el = {dataset: {}};
  watch.render(el, portfolio, true, () => current, now);
  return el.innerHTML;
}
watch.receive({tradeOn: true}, new Map(), now + 5000);
for (const render of [line, card]) {
  for (const n of [3, 5]) {
    portfolio.positions[0].qty = view.exit.remaining = n;
    const html = render();
    assert.ok(html.includes(title + " · осталось " + n + " шт."));
    assert.ok(html.includes("&lt;x&gt;") && !html.includes("<x>"));
    assert.ok(!html.includes("приостановлен") && !html.includes("активных заявок"));
    assert.ok(!render(false).includes(title));
  }
  for (const bad of [0, -1, 1.1, NaN, "3", 2 ** 54]) {
    view.exit.remaining = bad;
    assert.ok(!render().includes(title));
  }
}
view.exit.remaining = 3;
assert.ok(!card().includes(title));
portfolio.positions[0].qty = 3;
view.protection.profitLock = {state: "off"};
assert.ok(card().includes(title));
for (const [state, label] of [["continuing","Автовыход начат"], ["suspended","Автовыход приостановлен"]]) {
  view.exit.state = state;
  assert.ok(line().includes(label));
}
delete view.exit;
assert.equal(line(), "");
assert.ok(!card().includes(title));
console.log("Обе панели проверены на свежих, устаревших и ошибочных данных.");
