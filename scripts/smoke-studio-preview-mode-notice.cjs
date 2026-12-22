"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const js = fs.readFileSync(process.argv[2] ?? path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const begin = js.indexOf("// Explain only host exclusions proven by the compiled entry");
// Only load the preview-advice helpers, not the adjacent transfer UI.
const end = js.indexOf("const selectedTable =",begin);
assert(begin >= 0 && end > begin);
const listeners = new Map();
const status = {hidden:true,textContent:""};
const value = {disabled:false};
const branch = {disabled:false};
const ids = new Map([
  ["studio-preview-mode-notice",status], ["studio-import-workspace",{}], ["builtin-example",{}]
]);
for (const [name,item] of ids) item.addEventListener = (event,fn) => listeners.set(name+":"+event,fn);
const ctx = {
  STARTER_ID: /^[A-Za-z][A-Za-z0-9_-]{0,63}$/,
  window:{addEventListener:(event,fn)=>listeners.set("window:"+event,fn)},
  importer:{addEventListener:(event,fn)=>listeners.set("source-file:"+event,fn)},
  el:id=>ids.get(id),
  form:{querySelector:s=>s.includes("preview-values") ? value : branch},
  formula:{value:"loom 1;"}, inputs:{value:"{}"}, location:{hash:"#editor"}, revision:7, kirovMode:false,
};
const ui = vm.runInNewContext(js.slice(begin,end)+
  "\n({previewModeExclusions,clearPreviewModeNotice,showPreviewModeNotice,"+
  "ticket:()=>({source:formula.value,inputs:inputs.value,route:location.hash,epoch:previewModeEpoch})})",ctx);
const steps = n => Array.from({length:n},(_,i)=>({id:"n"+i,implementation:"native",effect:"pure"}));
const graph = (steps,extra={}) => ({hash:"a".repeat(64),graph:{steps},...extra});
const sixtyFour=graph(steps(64)), sixtyFive=graph(steps(65));
const show=fixture=>ui.showPreviewModeNotice(fixture,ui.ticket(),ctx.revision);
assert.equal(ui.previewModeExclusions(sixtyFour,ctx.formula.value),null);
assert.equal(ui.previewModeExclusions(graph(steps(129)),ctx.formula.value),null);
assert.equal(ui.previewModeExclusions(graph(steps(65),{hash:5}),ctx.formula.value),null);
assert.equal(ui.previewModeExclusions(graph([...steps(64),steps(1)[0]]),ctx.formula.value),null);
show(sixtyFour);
assert(status.hidden && !value.disabled && !branch.disabled);
show(sixtyFive);
assert(!status.hidden && value.disabled && branch.disabled);
assert.match(status.textContent,/65.*64.*Preview/);
assert.match(status.textContent,/выбранного шага/);
ui.clearPreviewModeNotice();
const onlyIF=graph([{id:"if_choice",implementation:"control",control:"if",effect:"pure"}]);
show(onlyIF);
assert(value.disabled && !branch.disabled);
assert(!status.textContent.includes("ветви IF"));
ui.clearPreviewModeNotice();
show(graph([{id:"if_choice",implementation:"control",control:"transform",effect:"pure"}]));
assert(value.disabled && branch.disabled);
ui.clearPreviewModeNotice();
ctx.formula.value="# commentary\nloom bundle 1;";
show(graph(steps(2),{bundle:true}));
assert(value.disabled && branch.disabled && !status.textContent.includes("выбранного шага"));
ui.clearPreviewModeNotice();
ctx.formula.value='{"schema":1,"entry":{}}';
show(graph(steps(2),{bundle:true}));
assert(value.disabled && branch.disabled && status.textContent.includes("исходный пакет .loom"));
ui.clearPreviewModeNotice();
show(graph([{id:"write",implementation:"native",effect:"write"}]));
assert(value.disabled && branch.disabled && status.textContent.includes("чистой формулы"));
ui.clearPreviewModeNotice();
const stale=ui.ticket();
listeners.get("window:hashchange")();
ui.showPreviewModeNotice(sixtyFive,stale,7);
assert(status.hidden && !value.disabled && !branch.disabled);
for (const event of ["builtin-example:change","studio-import-workspace:change","source-file:change"]) {
  show(sixtyFive);
  listeners.get(event)();
  assert(status.hidden && !value.disabled && !branch.disabled);
}
const beforeEdit=ui.ticket();
ctx.inputs.value='{"changed":true}';
ui.showPreviewModeNotice(sixtyFive,beforeEdit,7);
assert(status.hidden);
ctx.kirovMode=true;
show(sixtyFive);
assert(status.hidden && !value.disabled && !branch.disabled);
console.log("Studio preview advice: independent 64/65 boundary, precise negative-only modes, route/import/edit staleness.");
