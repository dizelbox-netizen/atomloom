"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),crypto=require("node:crypto");
const path=require("node:path");
if (!crypto.webcrypto?.subtle || typeof "".isWellFormed !== "function") {
 console.log("SKIP: Studio output draft requires modern Web Crypto and well-formed strings.");
 process.exit(0);
}
const script=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const zone=script.slice(script.indexOf("// A detached output draft"),script.indexOf("function clearChartLayout"));
const fields=new Map(),hooks={};
function element(name){
 if(!fields.has(name))fields.set(name,{value:"",children:[],open:false,hidden:true,disabled:false,
  listeners:{},attrs:{},textContent:"",addEventListener(type,fn){this.listeners[type]=fn},
  replaceChildren(){this.children=[]},setAttribute(k,v){this.attrs[k]=v},removeAttribute(k){delete this.attrs[k]}});
 return fields.get(name);
}
const src="loom 1;\nformula old_name;\n";
const plan="a".repeat(64),pin=crypto.createHash("sha256").update(src).digest("hex");
const draft="loom 1;\nformula new_name;\noutput selected = $steps.s;\n";
const reply={formula:draft,source_sha256:pin,source_plan_sha256:plan,draft_plan_sha256:"b".repeat(64),
 output:"selected",retained_steps:1,removed_steps:1,retained_inputs:1,removed_inputs:0};
const wire=[],saves=[];
let requestMode, digestHold;
const context=vm.createContext({el:element, Blob,TextEncoder,AbortController,URL,
 crypto:{subtle:{digest(...a){return digestHold ? digestHold.promise : crypto.webcrypto.subtle.digest(...a)}}},
 formula:{value:src}, inputs:{value:'{"sentinel":"PRIVATE"}'},importer:element("importer"),revision:1,kirovMode:false,
 location:{hash:"#caption-timing-summary",href:"http://127.0.0.1:7071/#caption-timing-summary"},
 newPromise:Promise,window:{addEventListener(k,fn){hooks[k]=fn},setTimeout,clearTimeout},
 MutationObserver:class{constructor(fn){hooks.close=fn}observe(){}},FORMULA_LIMIT:262144,REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:3000,
 STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,isReceiptPin:x=>typeof x==="string"&&x.length===64&&/^[0-9a-f]+$/.test(x),
 addOption:(el,value,label)=>el.children.push({value,label}),galleryFields:(x,k)=>x&&typeof x==="object"&&!Array.isArray(x)&&Object.keys(x).sort().join(",")===k,
 downloadBinaryPreview:(...a)=>saves.push(a),
 fetch(url,options){wire.push({url,options});return requestMode()},
});
vm.runInContext(zone,context);
const inspect=vm.runInContext("inspectOutputDraft",context);
const l=name=>element("studio-output-draft-"+name), panel=l("panel"),result=l("result"),build=l("build"),save=l("download");
const data={hash:plan,graph:{inputs:{x:"int64"},steps:[
 {id:"s",effect:"pure",implementation:"native"},{id:"extra",effect:"pure",implementation:"native"}],
 outputs:{selected:"int64",direct:"int64",literal:"int64"},output_refs:{selected:"steps.s",direct:"inputs.x",literal:""}}};
const response=obj=>Promise.resolve({ok:true,url:"http://127.0.0.1:7071/api/authoring",text:async()=>JSON.stringify(obj)});
const setup=async()=>{
 await inspect(data);panel.open=true;hooks.close([{oldValue:null}]);l("output").value="selected";l("output").listeners.change();
 l("name").value="new_name";l("name").listeners.input();
 assert.equal(build.disabled,false);
};
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
(async()=>{
 await setup(); assert.equal(panel.hidden,false);
 assert.deepEqual(l("output").children.map(x=>x.value),["","selected"]);
 requestMode=()=>response(reply); await build.listeners.click();
 assert.equal(result.hidden,false);assert.equal(saves.length,0);
 assert.equal(l("text").textContent,draft);assert.match(l("counts").textContent,/сохранено 1, исключено 1/);
 assert.deepEqual(JSON.parse(wire[0].options.body),{action:"derive_output_draft",formula:src,expected_source:pin,
   expected_plan:plan,output:"selected",name:"new_name"});
 assert.equal(wire[0].options.referrerPolicy,"same-origin");
 save.listeners.click();assert.deepEqual(saves,[ [draft,"application/octet-stream","atomloom-output-draft.loom"] ]);
 assert.equal(context.formula.value,src);assert.equal(context.inputs.value,'{"sentinel":"PRIVATE"}');
 for(const mismatch of [{output:"direct"},{source_sha256:"c".repeat(64)},{retained_steps:10},{formula:"not loom"},{extra:"a"}]){
  requestMode=()=>response({...reply,...mismatch}); await build.listeners.click();assert.equal(result.hidden,true);
 }
 for(const invalidation of [()=>{l("name").value="other";l("name").listeners.input()},
    ()=>{l("output").value="";l("output").listeners.change()},
    ()=>hooks.close([{oldValue:""}]),
    ()=>hooks.hashchange(),
    ()=>element("importer").listeners.change(),
    ()=>{context.revision++;vm.runInContext("clearOutputDraft()",context)}]){
   await setup();const held=deferred();requestMode=()=>held.promise;const inFlight=build.listeners.click();
   invalidation(); held.resolve(await response(reply));await inFlight;
   assert.equal(result.hidden,true);save.listeners.click();assert.equal(saves.length,1);
 }
 hooks.hashchange();
 digestHold=deferred();const delayed=inspect(data);hooks.hashchange();
 digestHold.resolve(new Uint8Array(32));await delayed;assert.equal(panel.hidden,true);digestHold=null;
 for(const single of [{...data,bundle:true},{...data,graph:{...data.graph,steps:[{...data.graph.steps[0],effect:"read"}]}}]){
  await inspect(single);assert.equal(panel.hidden,true);
 }
 console.log("Exact compile wire/artifact/button, closed counts, no samples, held digest/HTTP refusal and explicit download.");
})().catch(e=>{console.error(e);process.exitCode=1});
