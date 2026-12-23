"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const {webcrypto,createHash} = require("node:crypto");
const asset = fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const html = fs.readFileSync(path.join(__dirname,"../studio/assets/index.html"),"utf8");
assert.match(html,/id="download-run-evidence" hidden disabled/);
assert.match(asset,/runEvidenceTicket = requested === "preview" && wantsCompletion/);
assert.match(asset,/armRunEvidence\(data,runEvidenceTicket\);/);
assert.match(asset,/function clearResult\(\) \{\s*clearRunEvidence\(\)/);
const handlers = {}, downloads = [];
const button = {hidden:true,disabled:true,addEventListener(event,cb){handlers[event]=cb;}};
const rawSource = "loom 1;\nformula proof;\n# Кириллица 🧪\n";
const rawInput = '{"n":-9223372036854775808, "m":9223372036854775807}';
const rawOutput = '{\n  "max": 9223372036854775807, "min": -9223372036854775808\n}';
const pin = "a".repeat(64);
const result = {hidden:false,textContent:rawOutput};
const context = {
  runEvidenceDownload:button,runEvidenceStatus:{textContent:""},runEvidenceCapture:null,
  revision:1,routeEpoch:2,location:{hash:"#editor"},formula:{value:rawSource},inputs:{value:rawInput},
  result,special:false,TextEncoder,crypto:webcrypto,hash:pin,
  currentInspectorRunTicket(ticket) {return ticket.route===context.location.hash && ticket.routeEpoch===context.routeEpoch;},
  genericCarrySpecialScope() {return context.special;},
  window:{addEventListener(event,cb){handlers[event]=cb;}},
  el(id){assert.equal(id,"hash");return {textContent:context.hash};},
  downloadBinaryPreview(bytes,type,filename){downloads.push({bytes,type,filename});},
};
const eStart=asset.indexOf("function completedDependencyEvidence(");
const eEnd=asset.indexOf("function renderCompletedGraphLinks(",eStart);
const start=asset.indexOf("function clearRunEvidence(");
const end=asset.indexOf('downloadPreview.addEventListener("click",',start);
assert(eStart>=0 && eEnd>eStart && start>=0 && end>start);
vm.createContext(context);
vm.runInContext(asset.slice(eStart,eEnd)+asset.slice(start,end),context);
const fixture = () => ({hash:pin,trace_pure:true,outputs:rawOutput,
  graph:{steps:[{id:"a",output:"int64",dependencies:[]},{id:"b",output:"int64",dependencies:["a"]}]},
  trace:{scope:"top_level",steps:[{id:"a",output_kind:"int64",state:"completed"},{id:"b",output_kind:"int64",state:"completed"}]}});
const ticket = () => ({revision:context.revision,source:context.formula.value,sample:context.inputs.value,route:context.location.hash,routeEpoch:context.routeEpoch});
const arm = (data=fixture(),t=ticket())=>context.armRunEvidence(data,t);
const clear = ()=>context.clearRunEvidence();
async function main() {
  arm();
  assert.equal(button.hidden,false);assert.equal(downloads.length,0);
  await handlers.click();
  assert.equal(downloads.length,1);assert.equal(downloads[0].filename,"atomloom-preview-evidence.json");
  const saved=JSON.parse(downloads[0].bytes);
  assert.equal(saved.source,rawSource);assert.equal(saved.inputs_json,rawInput);assert.equal(saved.outputs_json,rawOutput);
  for (const [key,raw] of [["source",rawSource],["inputs",rawInput],["outputs",rawOutput]])
    assert.equal(saved[key+"_sha256"],createHash("sha256").update(raw,"utf8").digest("hex"));
  assert.equal(saved.plan_sha256,pin);
  assert.deepEqual(saved.trace,fixture().trace);assert.equal(saved.profile,"studio_preview_top_level_v1");
  assert.equal(Object.keys(saved).length,10);
  // No eligible trace / malformed completion / nonpure markers / oversized / hidden overlay.
  for (const data of [
    {...fixture(),trace_pure:undefined},{...fixture(),trace_pure:false},{...fixture(),trace:undefined},
    {...fixture(),trace:{scope:"top_level",steps:fixture().trace.steps.slice(0,1)}},
    {...fixture(),trace:{scope:"top_level",steps:[fixture().trace.steps[0],fixture().trace.steps[0]]}},
    {...fixture(),trace:{scope:"top_level",steps:[{...fixture().trace.steps[0],state:"running"},fixture().trace.steps[1]]}},
    {...fixture(),trace:{scope:"top_level",steps:[{...fixture().trace.steps[0],output_kind:"object"},fixture().trace.steps[1]]}},
    {...fixture(),outputs:"x".repeat(768*1024)},{...fixture(),outputs:"\ud800"},
  ]) {clear();arm(data);assert(button.hidden);await handlers.click();}
  context.special=true;clear();arm();assert(button.hidden);context.special=false;
  assert.equal(downloads.length,1);
  // Late response and stale route/source/sample.
  let t=ticket();context.revision++;arm(fixture(),t);assert(button.hidden);
  clear();arm();context.inputs.value="{}";await handlers.click();assert.equal(downloads.length,1);context.inputs.value=rawInput;
  clear();arm();context.formula.value+=" ";await handlers.click();assert.equal(downloads.length,1);context.formula.value=rawSource;
  clear();arm();context.location.hash="#compose";handlers.hashchange();assert(button.hidden);await handlers.click();assert.equal(downloads.length,1);
  context.location.hash="#editor";context.routeEpoch++;
  // Late async checksum cannot trigger a download even if stale values are restored after revision change.
  clear();arm();
  let release;
  let wait=new Promise(resolve=>release=resolve);
  context.crypto={subtle:{async digest(...args){await wait;return webcrypto.subtle.digest(...args);}}};
  const pending=handlers.click();
  assert(button.disabled);
  context.revision++;clear();release();await pending;assert.equal(downloads.length,1);assert(button.hidden);
  context.crypto=webcrypto;
  clear();arm();context.result.hidden=true;await handlers.click();context.result.hidden=false;assert.equal(downloads.length,1);
  // Quotes and backslashes can expand the exported bound even if source texts fit.
  clear();const large='"'.repeat(590000);context.result.textContent=large;
  arm({...fixture(),outputs:large});assert(!button.hidden);await handlers.click();assert.equal(downloads.length,1);
  assert.match(context.runEvidenceStatus.textContent,/1 МиБ/);
  console.log("Studio run evidence: exact UTF-8 + Min/Max raw JSON, independent hashes, complete pure trace, explicit download, stale/edit/navigation/digest races, bounds, no network.");
}
main().catch(error=>{console.error(error);process.exitCode=1;});
