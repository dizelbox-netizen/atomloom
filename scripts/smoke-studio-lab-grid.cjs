"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),crypto=require("node:crypto"),path=require("node:path");
const all=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const part=(a,b)=>all.slice(all.indexOf(a),all.indexOf(b));
const code=part("// Third profile:","// Three explicit Lab evidence stages");
const helpers=part("async function servicePackSHA","function servicePackContract")+part("async function readGalleryReply","const MANAGED_GALLERY_FORMS");
const nodes=new Map(),hooks={};
function el(id){if(!nodes.has(id))nodes.set(id,{value:"",hidden:false,disabled:false,textContent:"",listeners:{},children:[],
 addEventListener(k,v){this.listeners[k]=v},replaceChildren(...a){this.children=a},append(...a){this.children.push(...a)}});return nodes.get(id);}
const g=n=>el("lab-grid-"+n),l=n=>el("lab-literal-chain-"+n);
const sha=s=>crypto.createHash("sha256").update(s).digest("hex");
const base='{"schema":1,"inputs":{"x":"int64"},"steps":[]}',contract='{"description":"test","inputs":{"x":"int64"},"outputs":{"r":"int64"},"allow":["integer.add@1.0.0"]}';
const formula=el("formula"),inputs=el("inputs"),profile=el("profile");formula.value=base;profile.value="grid";
let calls=[],mode,opened=0,timeoutCallback,digestHook;
const ctx=vm.createContext({el,Blob,TextEncoder,TextDecoder,AbortController,URL,btoa,crypto:{subtle:{digest:(...args)=>digestHook?digestHook(...args):crypto.webcrypto.subtle.digest(...args)}},revision:0,formula,inputs,
 importer:el("importer"),literalChainProfile:profile,literalChainPanel:el("panel"),literalChainTools:el("tools"),
 literalChainEl:l,literalChainChoice:l("choice"),literalChainGoal:l("goal"),literalChainPin:l("pin"),literalChainReady:null,literalChainRequest:null,
 inspectedPin:{pin:"a".repeat(64)},currentInspectedPin:()=>true,literalChainOpen:()=>true,
 literalChainCapture:()=>({goal:l("goal").value,pin:l("pin").value,profile:profile.value}),literalChainCurrent:v=>v.goal===l("goal").value&&v.pin===l("pin").value&&v.profile===profile.value,
 clearLabLiteralChain(){ctx.literalChainRequest?.abort();ctx.literalChainRequest=null;ctx.literalChainReady=null;l("result").hidden=true;},beginLabLiteralExperiment(){opened++},
 FORMULA_LIMIT:256*1024,REQUEST_LIMIT:1024*1024,STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,literalChainOperation:()=>true,
 isReceiptPin:v=>typeof v==="string"&&/^[0-9a-f]{64}$/.test(v),galleryFields:(v,k)=>v&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 document:{createElement:()=>({value:"",textContent:""})},location:{href:"http://127.0.0.1:7071/#compose"},
 MutationObserver:class{constructor(f){hooks.close=f}observe(){}},window:{setTimeout(fn){timeoutCallback=fn;return 1},clearTimeout(){},addEventListener(k,v){hooks[k]=v}},
 fetch(url,opts){calls.push(JSON.parse(opts.body));return mode()}
});
vm.runInContext(helpers+code,ctx);
const run=vm.runInContext("runStudioGrid",ctx),clear=vm.runInContext("clearGridInventory",ctx);
const response=v=>({ok:true,url:"http://127.0.0.1:7071/api/authoring",body:new Response(JSON.stringify(v)).body});
const slotResult={schema:1,base_sha256:sha(base),contract_sha256:sha(contract),incumbent_plan:"a".repeat(64),
 slots:[{step:"a",port:"right",operation:"integer.add@1.0.0",value:"9223372036854775807"},{step:"b",port:"left",operation:"integer.add@1.0.0",value:"-9223372036854775808"}]};
function setup(){clear();g("base-pin").value=sha(base);g("plan").value="a".repeat(64);g("contract").value=contract;g("contract-pin").value=sha(contract);}
async function inventory(){mode=()=>Promise.resolve(response(slotResult));await g("inventory").listeners.click();assert.equal(g("slot-a").disabled,false);g("slot-a").value="0";g("slot-b").value="1";g("values-a").value="9223372036854775807,0";g("values-b").value="-9223372036854775808,1";g("request").listeners.click();l("pin").value=sha(l("goal").value);}
const defer=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
(async()=>{
 setup();assert.equal(calls.length,0);await inventory();assert.equal(calls.length,1);assert.match(l("goal").value,/9223372036854775807/);
 assert.match(l("goal").value,/-9223372036854775808/);
 const axes=[{step:"a",port:"right",values:["0","9223372036854775807"]},{step:"b",port:"left",values:["-9223372036854775808","1"]}];
 const candidates=[];for(const a of axes[0].values)for(const b of axes[1].values){
  const doc='{"steps":[{"use":"integer.add@1.0.0","with":{"right":{"value":'+a+'},"left":{"value":'+b+'}}}]}';
  candidates.push({id:"candidate"+(candidates.length+1),formula_json:doc,formula_sha256:sha(doc),plan_sha256:String(candidates.length+1).repeat(64),values:[a,b]});
 }
 const report={schema:1,status:"int_literal_grid_candidates",base_sha256:sha(base),request_sha256:sha(l("goal").value),incumbent_plan:"a".repeat(64),axes,candidates};
 mode=()=>Promise.resolve(response(report));await run();assert.equal(calls.length,2);assert.equal(opened,1);assert.equal(ctx.literalChainReady.report.candidates.length,4);
 assert.equal(calls[1].action,"lab_int_grid_candidates");assert.equal(Buffer.from(calls[1].request_base64,"base64").toString(),l("goal").value);
 const n=calls.length;l("goal").value+=" ";await run();assert.equal(calls.length,n);
 setup();await inventory();const held=defer();mode=()=>held.promise;const pending=run();await new Promise(r=>setTimeout(r,10));clear();ctx.clearLabLiteralChain();held.resolve(response(report));await pending;assert.equal(ctx.literalChainReady,null);
 // Timeout after a valid HTTP response, while the first candidate digest is pending.
 setup();await inventory();mode=()=>Promise.resolve(response(report));const digestStarted=defer(),digestHeld=defer();
 digestHook=(...args)=>{const body=new TextDecoder().decode(args[1]);if(body===candidates[0].formula_json){digestStarted.resolve();return digestHeld.promise;}return crypto.webcrypto.subtle.digest(...args);};
 const late=run();await digestStarted.promise;timeoutCallback();digestHook=null;digestHeld.resolve(await crypto.webcrypto.subtle.digest("SHA-256",new TextEncoder().encode(candidates[0].formula_json)));
 await late;assert.equal(ctx.literalChainReady,null);assert.equal(l("result").hidden,true);assert.equal(opened,1);assert.match(l("status").textContent,/отменена/);
 // Explicit Cancel must retire an inventory in flight, even if fetch ignores abort.
 setup();const slotsHeld=defer(),slotsStarted=defer();mode=()=>{slotsStarted.resolve();return slotsHeld.promise;};const slotPending=g("inventory").listeners.click();
 await slotsStarted.promise;assert.equal(l("cancel").disabled,false);ctx.clearLabLiteralChain();l("cancel").listeners.click();
 slotsHeld.resolve(response(slotResult));await slotPending;assert.equal(g("slot-a").disabled,true);assert.equal(g("slot-b").disabled,true);assert.equal(l("cancel").disabled,true);
 setup();await inventory();g("values-a").value="9223372036854775808,1";g("request").listeners.click();assert.match(g("status").textContent,/разных/);
 console.log("PASS grid exact 64-bit inventory/axes/raw pins and stale-response refusal");
})().catch(e=>{console.error(e);process.exitCode=1});
