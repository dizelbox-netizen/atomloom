import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import vm from "node:vm";
const js=readFileSync(process.argv[2]??new URL("../studio/assets/studio.js",import.meta.url),"utf8");
const actions=[],prompts=[],failures=[];let confirmed=false;
function node(value=""){return {files:[],value,listeners:{},addEventListener(k,fn){(this.listeners[k]??=[]).push(fn);},dispatchEvent(e){for(const fn of this.listeners[e.type]??[])fn(e);}};}
const importer=node(),formula=node("dirty old"),inputs=node('{"keep":1}'),workspaceFile=node(),builtinExample=node(),status={textContent:"active result"},location={hash:"#editor"};
const names=["invalidatePreviewModeNotice","clearNextStateTransfer","clearHistoryChanges","resetHistoryCapture","clearListingThumbnail","clearDualCaptureSummary","clearOutputDraft","clearStockSVG","clearLabMaterialization","invalidateSelectedTable","clearGenericCarry","resetListingJPEG","resetSamePhoto","clearRunEvidenceImport","clearLabLiteralChain","clearGridInventory","retireHistoricalLab","clearReceiptInspection","resetSampleBuilder","cancelAuthoring","discardVisualUndo","setKirovMode"];
const context=vm.createContext({importer,formula,inputs,workspaceFile,status,location,el:id=>id==="studio-import-workspace"?workspaceFile:builtinExample,carryRouteEpoch:0,revision:0,inspectedPinRouteEpoch:0,FORMULA_LIMIT:256*1024,TextDecoder,Event:class{constructor(type){this.type=type;}},window:{confirm:p=>{prompts.push(p);return confirmed;}},showError:m=>failures.push(m),cancelCurrent:()=>{actions.push("cancelCurrent");vm.runInContext("revision++",context);},...Object.fromEntries(names.map(n=>[n,()=>actions.push(n)]))});
const ancillary=js.split("\n").filter(line=>line.startsWith('importer.addEventListener("formula-import-accepted",'));assert.equal(ancillary.length,9);
// Exact source inventory: each grouped registration that mentions importer
// is exercised, not just the nine direct listeners. Other targets retain
// their existing input/change events.
const grouped=js.split("\n").flatMap((line,i,lines)=>{
  if(!/^for\s*\(const .*\[.*\bimporter\b/.test(line))return [];
  if(line.includes("addEventListener"))return [line];
  if(line.endsWith("{"))return [[line,lines[i+1],lines[i+2]].join("\n")];
  return [[line,lines[i+1]].join("\n")];
});
assert.equal(grouped.length,8);assert(grouped.every(s=>s.includes("formula-import-accepted")));
const begin=js.indexOf("// A declined/obsolete file choice"),end=js.indexOf("const STUDIO_WORKSPACE_LIMIT",begin);assert(begin>=0&&end>begin);vm.runInContext(ancillary.join("\n")+"\n"+grouped.join("\n")+"\n"+js.slice(begin,end),context);
assert.equal(importer.listeners.change.length,1);assert.equal(importer.listeners.input,undefined);assert.equal(importer.listeners["formula-import-accepted"].length,17);
const rawRefs=js.split("\n").filter(l=>/\bimporter\b/.test(l));assert.equal(rawRefs.filter(l=>l.includes("importer.addEventListener")&&l.includes('"change"')).length,1);
for(const [target,events] of [[formula,{input:5,change:3}],[inputs,{input:3,change:3}],[workspaceFile,{change:5}],[builtinExample,{input:3,change:8}]])for(const [event,count] of Object.entries(events))assert.equal(target.listeners[event].length,count);

const file=text=>({size:Buffer.byteLength(text),arrayBuffer:async()=>new TextEncoder().encode(text).buffer});
const choose=async f=>{importer.files=[f];importer.value="selected";importer.dispatchEvent(new context.Event("input"));await importer.listeners.change[0]();assert.equal(importer.value,"");};
await choose(file("new exact 9223372036854775807\n"));assert.equal(prompts.length,1);assert.equal(formula.value,"dirty old");assert.equal(inputs.value,'{"keep":1}');assert.equal(status.textContent,"active result");assert.deepEqual(actions,[]);
confirmed=true;await choose(file("new exact 9223372036854775807\n"));assert.equal(prompts.length,2);assert.equal(formula.value,"new exact 9223372036854775807\n");assert.equal(inputs.value,'{"keep":1}');assert.equal(actions.filter(x=>x==="cancelCurrent").length,1);assert(actions.includes("clearOutputDraft"));for(const n of ["invalidateSelectedTable","clearGenericCarry","resetListingJPEG","resetSamePhoto","clearRunEvidenceImport","clearLabLiteralChain","clearGridInventory","retireHistoricalLab"])assert.equal(actions.filter(x=>x===n).length,1,n);
// Empty current formula is a clean import; identical source needs no prompt.
actions.length=0;formula.value="";confirmed=false;await choose(file("clean"));assert.equal(formula.value,"clean");assert.equal(prompts.length,2);await choose(file("clean"));assert.equal(prompts.length,2);
// A new selection or route epoch/inputs edit invalidates an unfinished read.
actions.length=0;let release;const pending=choose({size:3,arrayBuffer:()=>new Promise(r=>release=r)});formula.value="edited";vm.runInContext("revision++",context);release(new TextEncoder().encode("old").buffer);await pending;assert.equal(formula.value,"edited");assert.deepEqual(actions,[]);assert.equal(prompts.length,2);
let releaseRoute;const routePending=choose({size:3,arrayBuffer:()=>new Promise(r=>releaseRoute=r)});vm.runInContext("inspectedPinRouteEpoch+=2",context);releaseRoute(new TextEncoder().encode("old").buffer);await routePending;assert.equal(formula.value,"edited");assert.deepEqual(actions,[]);
let releaseOlder;const older=choose({size:3,arrayBuffer:()=>new Promise(r=>releaseOlder=r)});await choose(file("declined later"));releaseOlder(new TextEncoder().encode("old").buffer);await older;assert.equal(formula.value,"edited");assert.deepEqual(actions,[]);assert.equal(prompts.length,3);
await choose({size:1,arrayBuffer:async()=>new Uint8Array([255]).buffer});assert.equal(failures.length,1);assert.deepEqual(actions,[]);
console.log("PASS raw formula import confirmation: decline leaves active state, accept exact bytes, clean/no-op no prompt, stale reads/route refused.");
