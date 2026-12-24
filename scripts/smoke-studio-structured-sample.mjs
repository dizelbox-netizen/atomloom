// Isolated focused UI state-machine test. No browser/network/native launch.
import fs from "node:fs";
import vm from "node:vm";
import {webcrypto,createHash} from "node:crypto";
import assert from "node:assert/strict";
const path=process.argv[2];assert(path);
const full=fs.readFileSync(path,"utf8");
const start=full.indexOf('const sampleForm = el("sample-form");');
const end=full.indexOf("function clearMixedInt64()",start);
assert(start>=0&&end>start);
class Field {
 constructor(tag="div"){this.tagName=tag;this.value="";this.textContent="";this.hidden=false;this.disabled=false;this.children=[];this.listeners={};}
 addEventListener(n,f){(this.listeners[n]??=[]).push(f);}
 dispatchEvent(e){if(!e.target)e.target=this;for(const f of this.listeners[e.type]||[])f(e);return true;}
 append(...v){this.children.push(...v);}
 replaceChildren(...v){this.children=v;}
 setAttribute(){}
 focus(){}
}
class LocalEvent{constructor(type){this.type=type;}preventDefault(){}}
const els=new Map();
const el=k=>{if(!els.has(k))els.set(k,new Field());return els.get(k);};
const source='loom 1; formula f; input rows: records; input count: int64; output result=$inputs.count;';
const raw='{"rows":[{"v":9223372036854775807,"lo":-9223372036854775808,"nil":null}],"count":7}';
const candidate=raw.replace('"count":7','"count":8');
const digest=s=>createHash("sha256").update(s).digest("hex");
const plan="a".repeat(64);
const sent=[],confirmations=[],decisions=[];let deferred=null,delay=false;
const formula=new Field(),inputs=new Field();formula.value=source;inputs.value=raw;
const ctx=vm.createContext({
 console,crypto:webcrypto,TextEncoder,TextDecoder,Blob,Event:LocalEvent,AbortController,
 window:{setTimeout,clearTimeout,confirm(msg){confirmations.push(msg);assert(decisions.length);return decisions.shift();}},
 location:{href:"http://127.0.0.1:12345/#editor",hash:"#editor"},URL,
 document:{createElement:t=>new Field(t),createTextNode:s=>s},
 el,formula,inputs,revision:0,inspectedPinRouteEpoch:0,localDocumentStaged:null,
 FORMULA_LIMIT:262144,INPUT_LIMIT:524288,REQUEST_LIMIT:1048576,status:new Field(),
 galleryFields:(v,keys)=>v!==null&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===keys,
 readGalleryReply:async r=>r.payload,addOption(){},code:v=>v,
 cancelAuthoring(){},cancelCurrent(){ctx.revision++;},clearReceiptInspection(){},
 fetch:async(url,opts)=>{
  assert.equal(url,"/api/preview");const body=JSON.parse(opts.body);sent.push(body);assert.equal(body.execute,false);
  const o=body.sample_fragments;assert.equal(o.expected_source,digest(source));assert.equal(o.expected_sample,digest(raw));assert.equal(o.expected_plan,plan);
  const meta={source_sha256:digest(source),sample_sha256:digest(raw),plan_hash:plan};
  let payload;
  if(o.action==="load"){payload={...meta,status:"loaded",fields:{rows:{kind:"records",json:'[{"v":9223372036854775807,"lo":-9223372036854775808,"nil":null}]'},count:{kind:"int64",json:"7"}}};}
  else{assert.deepEqual(o.changes,{count:"8"});payload={...meta,status:"recomposed",candidate_json:candidate,candidate_sha256:digest(candidate)};}
  const response={ok:true,redirected:false,url:"http://127.0.0.1:12345/api/preview",payload};
  if(delay){return await new Promise(resolve=>{deferred=()=>resolve(response);});}
  return response;
 }
});
vm.runInContext(full.slice(start,end),ctx);
const run=s=>vm.runInContext(s,ctx);
run('loadSamplePorts({rows:"records",count:"int64"},"'+plan+'")');
await run("structuredSampleLoad()");
assert.equal(inputs.value,raw);assert.equal(sent.length,1);
assert.equal(run('sampleControls[0].field.value'),'[{"v":9223372036854775807,"lo":-9223372036854775808,"nil":null}]');
const edit=n=>run('sampleControls[1].field.value='+JSON.stringify(n)+';sampleForm.dispatchEvent({type:"input",target:sampleControls[1].field})');
edit("8");
decisions.push(false);await run("structuredSampleApply()");assert.equal(inputs.value,raw);assert.equal(confirmations.length,1);
delay=true;const pending=run("structuredSampleApply()");assert(deferred);edit("9");edit("8");deferred();await pending;delay=false;
assert.equal(inputs.value,raw);assert.equal(confirmations.length,1);assert.equal(sent.length,3);
inputs.value=raw+" ";inputs.dispatchEvent(new LocalEvent("input"));inputs.value=raw;inputs.dispatchEvent(new LocalEvent("input"));
assert.equal(el("sample-apply").disabled,true);
await run("structuredSampleApply()");assert.equal(sent.length,3);
decisions.push(false);await run("structuredSampleLoad()");
assert.equal(sent.length,3);assert.equal(inputs.value,raw);assert.equal(run("sampleControls[1].field.value"),"8");
decisions.push(true);await run("structuredSampleLoad()");edit("8");decisions.push(true);await run("structuredSampleApply()");
assert.equal(inputs.value,candidate);assert.equal(confirmations.length,4);
assert.equal(sent.filter(v=>v.execute).length,0);assert.equal(el("sample-apply").disabled,true);
assert(el("sample-builder-status").textContent.includes("No steps ran"));
console.log("PASS mixed exact fragments, decline, stale edit-revert, raw revision invalidation, dirty reload decline, deliberate apply; no execute requests");
