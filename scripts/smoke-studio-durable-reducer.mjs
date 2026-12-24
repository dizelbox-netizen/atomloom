import assert from "node:assert/strict";
import { createHash, webcrypto } from "node:crypto";
import { readFileSync } from "node:fs";
import vm from "node:vm";
import { pathToFileURL } from "node:url";

const base = process.argv[3] ? pathToFileURL(process.argv[3].replace(/\/?$/,"/")) : new URL("../", import.meta.url);
const read = p => readFileSync(new URL(p,base),"utf8");
const js = readFileSync(process.argv[2]??new URL("studio/assets/studio.js",base),"utf8");
const source=read("examples/durable-reducer-counter/flow.loom"), initial=read("examples/durable-reducer-counter/initial.json");
const sha=v=>createHash("sha256").update(v).digest("hex");
const sourcePin=sha(source),initialPin=sha(initial),planPin="a".repeat(64),home="http://127.0.0.1:7071";
const response={schema:1,profile:"durable-reducer-local-v1",status:"prepared",formula_sha256:sourcePin,initial_sha256:initialPin,plan_sha256:planPin,max_receipts:2,inputs:{request:"object",state:"object"},outputs:{result:"int64",state:"object"},method:"POST",route:"/api/apply",bind:"127.0.0.1:0",auth:"bearer-native-client-only"};
const calls=[],downloads=[],copies=[],choices=[];
let gate=null,reply=response;
function node(){return {value:"",files:[],hidden:true,disabled:false,open:true,textContent:"",listeners:{},setAttribute(){},removeAttribute(){},focus(){},addEventListener(k,fn){this.listeners[k]=fn;}};}
const names=["form","panel","prepare","hash","cancel","result","contract","command","observed","status","initial-mode","initial-file","source-pin","initial-pin","plan-pin","cap","example","download-formula","download-initial","download-receipt","copy"];
const elements=new Map(names.map(n=>[n,node()])),field=n=>elements.get(n),tools=node(),formula={value:source};
const ctx=vm.createContext({Blob,TextEncoder,TextDecoder,URL,AbortController,Response,crypto:webcrypto,btoa,
  window:{setTimeout,clearTimeout,addEventListener(){}},navigator:{clipboard:{writeText:async text=>copies.push(text)}},
  el:id=>id==="compose-tools"?tools:field(id.slice("durable-reducer-".length)),
  location:{href:home+"/#compose",hash:"#compose"},formula,revision:0,kirovMode:false,FORMULA_LIMIT:256*1024,REQUEST_LIMIT:1024*1024,PREVIEW_WAIT_MS:8000,
  STARTER_KINDS:["string","int64","bool","object","array","records","money","null"],
  isReceiptPin:p=>typeof p==="string"&&p.length===64&&/^[0-9a-f]+$/.test(p),
  galleryFields:(v,keys)=>v!==null&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===keys,
  chooseExample:async(k,confirm)=>{choices.push([k,confirm]);},
  readGalleryReply:async r=>r.data,
  downloadBinaryPreview:(bytes,type,name)=>downloads.push({bytes:Buffer.from(bytes),type,name}),
  fetch:async (url,init)=>{assert.equal(url,"/api/authoring");assert.equal(init.credentials,"same-origin");assert.equal(init.redirect,"error");calls.push(JSON.parse(init.body));if(gate)await gate;return {ok:true,redirected:false,url:home+url,data:reply};},
});
const begin=js.indexOf("// Durable reducer: compile-only preparation"),end=js.indexOf("const exportPair =",begin);assert(begin>=0&&end>begin);
vm.runInContext(js.slice(begin,end),ctx);
const work=prepare=>vm.runInContext(`durableReducerWork(${prepare})`,ctx);
const event=(key,type)=>field(key).listeners[type]({preventDefault(){}});
assert.equal(calls.length,0);assert.equal(choices.length,0);assert.equal(downloads.length,0);
await event("example","click");assert.deepEqual(choices,[["durable-counter",true]]);assert.equal(calls.length,0);
field("initial-mode").value="sample";event("initial-mode","change");
field("cap").value="2";
await work(false);assert.equal(calls.length,0);assert(field("observed").textContent.includes(sourcePin));assert(field("observed").textContent.includes(initialPin));
field("source-pin").value=sourcePin;field("initial-pin").value=initialPin;field("plan-pin").value=planPin;
await work(true);assert.equal(calls.length,1);assert.equal(field("result").hidden,false);assert.equal(formula.value,source);assert(field("contract").textContent.includes(sourcePin));assert(field("contract").textContent.includes(initialPin));
assert.deepEqual(calls[0],{action:"prepare_durable_reducer",formula_base64:Buffer.from(source).toString("base64"),initial_base64:Buffer.from(initial).toString("base64"),expected_formula:sourcePin,expected_initial:initialPin,expected_plan:planPin,max_receipts:2});
assert(field("command").textContent.includes("--expect-plan "+planPin));assert(field("command").textContent.includes('"$PRIVATE_TOKEN_FILE"'));assert(field("command").textContent.includes("127.0.0.1:0"));
assert.deepEqual(field("command").textContent.split("\n").map(x=>x.endsWith(String.fromCharCode(92))),[true,true,true,false]);
for(const key of ["formula","initial","receipt"])event("download-"+key,"click");
assert.deepEqual(downloads.map(d=>d.name),["reducer-formula.txt","reducer-initial.json","reducer-review.json"]);
assert.equal(downloads[0].bytes.toString(),source);assert.equal(downloads[1].bytes.toString(),initial);assert.deepEqual(JSON.parse(downloads[2].bytes),response);
await event("copy","click");assert.equal(copies.length,1);
// Stale source prevents a download even if no input listener has run yet.
formula.value=source+"\n";event("download-formula","click");assert.equal(downloads.length,3);
await work(true);assert.equal(calls.length,1);assert.equal(field("result").hidden,true);
formula.value=source;field("plan-pin").value="wrong";await work(true);assert.equal(calls.length,1);
field("plan-pin").value=planPin;field("initial-pin").value="0".repeat(64);await work(true);assert.equal(calls.length,1);
field("initial-pin").value=initialPin;reply={...response,outputs:{state:"object",result:"int64",extra:"string"}};await work(true);assert.equal(calls.length,2);assert.equal(field("result").hidden,true);reply=response;
// A canceled in-flight preparation cannot accept a late reply or download.
let release;gate=new Promise(r=>release=r);const pending=work(true);while(calls.length<3)await new Promise(r=>setTimeout(r,1));event("cancel","click");release();await pending;gate=null;assert.equal(field("result").hidden,true);event("download-formula","click");assert.equal(downloads.length,3);
// An in-flight editor edit also revokes the pending preparation and late reply.
let releaseEdit;gate=new Promise(r=>releaseEdit=r);const editing=work(true);while(calls.length<4)await new Promise(r=>setTimeout(r,1));formula.value=source+"\n";vm.runInContext("revision++; clearDurableReducer(\"\",true)",ctx);releaseEdit();await editing;gate=null;assert.equal(field("result").hidden,true);event("download-formula","click");assert.equal(downloads.length,3);formula.value=source;
// Caller-file bytes are exact, not reserialized; changed initial pin refuses before fetch.
field("initial-mode").value="file";event("initial-mode","change");field("initial-file").files=[{size:initial.length,arrayBuffer:async()=>new TextEncoder().encode(initial).buffer}];
await work(true);assert.equal(calls.length,5);assert.equal(field("result").hidden,false);
field("initial-file").files=[{size:256*1024+1,arrayBuffer(){throw Error("must not read oversized file");}}];event("initial-file","change");await work(true);assert.equal(calls.length,5);assert.equal(field("result").hidden,true);
console.log("PASS durable reducer Studio mock: explicit preparation, exact bytes, stale/refusal/cancel, manual downloads, no run or token read.");
