const assert = require("node:assert/strict"), fs = require("node:fs"), vm = require("node:vm");
const src = fs.readFileSync(process.argv[2] ?? "studio/assets/studio.js","utf8");
const html = process.argv[3] ? fs.readFileSync(process.argv[3],"utf8") : null;
if (html) {
  assert.match(html,/id="studio-inspected-pin" lang="ru" hidden/);
  assert.match(html,/id="studio-inspected-pin-value"[^>]* readonly/);
}
const fields = {}, listeners = {};
const input = (value) => ({value,hidden:true,textContent:"",
  focus(){this.focused=true;},select(){this.selected=true;},
  addEventListener(k,cb){this[k]=cb;}});
let count = 0, onCopy, writes = [];
const c = vm.createContext({el:id=>fields[id]??=input(""),navigator:{clipboard:{writeText(pin){
  count++;writes.push(pin);return onCopy(pin);
}}}, window:{addEventListener(k,cb){listeners[k]=cb;}}, location:{hash:"#editor"},
  formula:input("exact source"), inputs:input("{}"), revision:1, kirovMode:false,
  clearPreparedWorkerJob(){},syncPreparedWorkerJob(){},
  isReceiptPin:v=>typeof v==="string" && /^[a-f0-9]{64}$/.test(v)});
vm.runInContext(src.slice(src.indexOf("const inspectedPinPanel"),src.indexOf("  clearInspectedPin();\n});",src.indexOf("const inspectedPinPanel"))+"  clearInspectedPin();\n});".length),c);
const run=(x)=>vm.runInContext(x,c);
const pin="a".repeat(64);
const value=fields["studio-inspected-pin-value"], status=fields["studio-inspected-pin-status"];
const panel=fields["studio-inspected-pin"], copy=fields["studio-inspected-pin-copy"].click;
const ticket=()=>{c.controller={signal:{aborted:false}};return run("({source:formula.value,inputs:inputs.value,route:location.hash,routeEpoch:inspectedPinRouteEpoch})");};
const arm=(t, request=c.controller, stamp=c.revision, hash=pin)=>{Object.assign(c,{t,request,stamp,hash});run("showInspectedPin({hash},t,request,stamp)");};
(async()=>{
  arm(ticket());assert.equal(panel.hidden,false);assert.equal(value.value,pin);assert.equal(count,0);
  onCopy=async()=>{};await copy();assert.deepEqual(writes,[pin]);assert.match(status.textContent,/скопирован/);
  c.navigator.clipboard=undefined;await copy();assert.equal(value.focused,true);assert.equal(value.selected,true);
  assert.match(status.textContent,/выделен/);
  let finish;c.navigator.clipboard={writeText:()=>new Promise(r=>finish=r)};
  const pending=copy();c.formula.value="edited";c.revision++;run("clearInspectedPin()");finish();await pending;
  assert.equal(status.textContent,"");assert.equal(panel.hidden,true);assert.equal(value.value,"");
  const older=ticket(), oldReq=c.controller;
  const fresh=ticket();arm(older,oldReq);assert.equal(panel.hidden,true);
  arm(fresh,c.controller,c.revision,"wrong");assert.equal(panel.hidden,true);
  const departed=ticket();c.location.hash="#compose";listeners.hashchange();c.location.hash="#editor";listeners.hashchange();
  arm(departed);assert.equal(panel.hidden,true);
  c.kirovMode=true;arm(ticket());assert.equal(panel.hidden,true);
  c.kirovMode=false;const canceled=ticket();c.controller.signal.aborted=true;arm(canceled);assert.equal(panel.hidden,true);
  assert.equal((src.match(/showInspectedPin\(data,previewModeTicket,current,requestRevision\);/g)||[]).length,1);
  assert.match(src,/clearCheckpointPreflight\(\);\n  clearInspectedPin\(\);\n  clearListingThumbnail/);
  console.log("PASS exact explicit copy, unavailable clipboard selection, stale edit/replacement/return/cancel, no automatic copy");
})().catch(e=>{console.error(e);process.exitCode=1;});
