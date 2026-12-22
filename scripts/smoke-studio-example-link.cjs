"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const asset = fs.readFileSync(path.join(__dirname, "../studio/assets/studio.js"), "utf8");
const routes = asset.slice(asset.indexOf("  const exampleHashes = new Map("), asset.indexOf("\n  function library()"));
const loaderStart = asset.indexOf("  async function loadExampleLink(");
const loaderEnd = asset.indexOf('  search.addEventListener("input", library)', loaderStart);
assert.ok(loaderStart >= 0 && loaderEnd > loaderStart, "Studio's async example-link loader must be present");
const loader = asset.slice(loaderStart, loaderEnd);
const builtIn = {formula: "signed example text", inputs: "{}"};
const sql = {formula: "sqlite text", inputs: '{"limit":2}'};
const events = {formula: "event-sessions text", inputs: '{"ticks":[],"max_gap":3}'};
const columns = {formula: "column audit text", inputs: '{"rows":[],"columns":[]}'};
const lazyKey = "kirov-two-card-replay";
const lazy = {lazy: true};
const selected = {value: "int64"};
const shell = {dataset: {}};
const formula = {value: builtIn.formula};
const inputs = {value: builtIn.inputs};
const location = {hash: "#sqlite-prepare-batch", replace(value) { this.hash = value; }};
const links = ["editor", "catalog"].map((view) => ({
  dataset: {studioNav: view}, setAttribute() {}, removeAttribute() {},
}));
const BUILTIN_EXAMPLES = new Map([["int64", builtIn], ["sqlite-prepare-batch", sql], ["event-sessions", events], ["column-text-audit", columns], [lazyKey, lazy]]);
const available = [["int64"], ["sqlite-prepare-batch"], ["event-sessions"], ["column-text-audit"], [lazyKey]];
const calls = [];
let approve = false;
let onHashChange;
let releaseLazy;
const ctx = vm.createContext({
  available, location, shell, links, formula, inputs, BUILTIN_EXAMPLES, revision: 0,
  el(id) { assert.equal(id, "builtin-example"); return selected; },
  syncHouseRun() {},
  window: {addEventListener(event, fn) { assert.equal(event, "hashchange"); onHashChange = fn; }},
  chooseExample(key, confirm) {
    calls.push([key, confirm]);
    if (confirm && !approve) return false;
    if (key === lazyKey) return new Promise(resolve => { releaseLazy = resolve; });
    const item = BUILTIN_EXAMPLES.get(key);
    formula.value = item.formula;
    inputs.value = item.inputs;
    selected.value = key;
    return true;
  },
});
async function main() {
  await vm.runInContext(routes + loader + "\nroute(); loadExampleLink(false);", ctx);
  assert.deepEqual(calls, [["sqlite-prepare-batch", false]]);
  assert.equal(formula.value, sql.formula);
  assert.equal(shell.dataset.view, "editor");

  // A direct link must not silently discard authored edits in an existing tab.
  formula.value = "my draft";
  location.hash = "#int64";
  await onHashChange();
  assert.equal(formula.value, "my draft");
  assert.deepEqual(calls.at(-1), ["int64", true]);
  assert.equal(location.hash, "#editor");
  assert.equal(shell.dataset.view, "editor");

  approve = true;
  location.hash = "#int64";
  await onHashChange();
  assert.equal(formula.value, builtIn.formula);
  assert.equal(shell.dataset.view, "editor");

  location.hash = "#event-sessions";
  await onHashChange();
  assert.equal(formula.value, events.formula);
  assert.equal(inputs.value, events.inputs);
  assert.equal(shell.dataset.view, "editor");

  location.hash = "#column-text-audit";
  await onHashChange();
  assert.equal(formula.value, columns.formula);
  assert.equal(inputs.value, columns.inputs);
  assert.equal(shell.dataset.view, "editor");

  location.hash = "#unknown-example";
  await onHashChange();
  assert.equal(calls.length, 5);
  assert.equal(shell.dataset.view, "catalog");
  // A deferred choice must not send a delayed failure back to the editor after
  // the user makes another edit, nor report the as-yet-unloaded fixture as loaded.
  formula.value = "draft before lazy selection";
  inputs.value = '{"keep":true}';
  approve = false;
  location.hash = "#" + lazyKey;
  await onHashChange();
  assert.equal(location.hash, "#editor");
  assert.equal(formula.value, "draft before lazy selection");
  assert.equal(releaseLazy, undefined);
  approve = true;
  location.hash = "#" + lazyKey;
  onHashChange();
  assert.equal(typeof releaseLazy, "function");
  assert.equal(formula.value, "draft before lazy selection");
  assert.equal(location.hash, "#" + lazyKey);
  ctx.revision++;
  formula.value = "edited during retrieval";
  releaseLazy(false);
  await Promise.resolve();
  assert.equal(formula.value, "edited during retrieval");
  assert.equal(inputs.value, '{"keep":true}');
  assert.equal(location.hash, "#" + lazyKey);
  console.log("Studio example links: direct open, guarded draft replacement, unknown hash and stale deferred load safe.");
}
main().catch(error => { console.error(error); process.exitCode = 1; });
