"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),path=require("node:path"),vm=require("node:vm"),crypto=require("node:crypto");
const all=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const part=(a,b)=>{const i=all.indexOf(a),j=all.indexOf(b,i);assert(i>=0&&j>i);return all.slice(i,j)};
const code=part("// Inert event-to-Worker route review.","// End inert event-to-Worker route review.");
const helpers=part("async function exactReplayUTF8","function hubReviewKey")+part("async function servicePackSHA","function servicePackContract")+part("function uniqueCaptureJSON","const historyChanges");
const nodes=new Map(),hooks={},observers=[];
function el(id){
 if(!nodes.has(id))nodes.set(id,{value:"",type:id.endsWith("-file")?"file":"text",files:[],open:true,hidden:false,disabled:false,textContent:"",listeners:{},attrs:{},
   addEventListener(k,v){(this.listeners[k]??=[]).push(v)},setAttribute(k,v){this.attrs[k]=v},removeAttribute(k){delete this.attrs[k]}});
 return nodes.get(id);
}
const f=k=>el("event-worker-review-"+k),source=el("formula"),inputs=el("inputs");
source.value="unchanged";inputs.value='{"n":-9223372036854775808}';
let reads=0,mode,downloads=[],calls=[];
const sha=s=>crypto.createHash("sha256").update(s).digest("hex");
function localFile(raw){const bytes=new TextEncoder().encode(raw);return {size:bytes.length,arrayBuffer:async()=>{reads++;return bytes.buffer}}}
const eventRaw='{"value":9223372036854775807}\n',workerRaw='{"value":-9223372036854775808}\r\n';
const ep="a".repeat(64),wp="b".repeat(64),binding="c".repeat(64);
const trigger={source:"urn:example:synthetic",type:"example.review.v1",not_before:"2027-01-01T12:00:00.123456789+03:00",deadline:"2027-01-01T09:05:00Z"};
const spec=JSON.stringify({attempts:2,event_plan_sha256:ep,event_sha256:sha(eventRaw),queue_profile:"local-v1",schema:1,worker_plan_sha256:wp,worker_sha256:sha(workerRaw)});
const reply={schema:1,attempts:2,queue_profile:"local-v1",binding,route_spec_json:spec,route_spec_sha256:sha(spec),trigger,
 event:{document_sha256:sha(eventRaw),plan_sha256:ep,inputs:{event:"object"},outputs:{result:"object"}},
 worker:{document_sha256:sha(workerRaw),plan_sha256:wp,inputs:{rows:"records"},outputs:{result:"int64"}}};
const location={hash:"#compose",href:"http://127.0.0.1:7071/#compose"};
const context=vm.createContext({el,formula:source,inputs,importer:el("importer"),revision:1,location,URL,Blob,AbortController,TextEncoder,TextDecoder,btoa,crypto:crypto.webcrypto,REQUEST_LIMIT:1<<20,
 STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,STARTER_KINDS:["int64","object","records","array","string","bool","money","null"],
 isReceiptPin:s=>typeof s==="string"&&/^[0-9a-f]{64}$/.test(s),
 galleryFields:(v,k)=>v!==null&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 MutationObserver:class{constructor(cb){observers.push(cb)}observe(){}},
 window:{setTimeout,clearTimeout,addEventListener(k,cb){hooks[k]=cb}},
 downloadBinaryPreview:(...args)=>downloads.push(args),
 fetch(url,opts){assert.equal(url,"/api/authoring");assert.equal(opts.redirect,"error");assert.equal(opts.credentials,"same-origin");calls.push(JSON.parse(opts.body));return mode()}
});
function fire(node,type="click"){return Promise.all((node.listeners[type]??[]).map(cb=>cb({preventDefault(){}})))}
function setup(){
 f("panel").open=true;el("compose-tools").open=true;location.hash="#compose";
 f("event-file").files=[localFile(eventRaw)];f("event-document").value=sha(eventRaw);f("event-plan").value=ep;
 f("worker-file").files=[localFile(workerRaw)];f("worker-document").value=sha(workerRaw);f("worker-plan").value=wp;
 f("attempts").value="2";for(const [k,v] of Object.entries(trigger))f(k.replaceAll("_","-")).value=v;
 mode=()=>Promise.resolve(response());
}
function rawResponse(raw,contentType="application/json"){return {ok:true,redirected:false,url:"http://127.0.0.1:7071/api/authoring",headers:new Headers(contentType===null?{}:{"Content-Type":contentType}),body:new Response(raw).body}}
function response(v=reply){return rawResponse(JSON.stringify(v))}
const submit=()=>fire(f("form"),"submit"),tick=()=>new Promise(resolve=>setImmediate(resolve));
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {resolve,promise}};
setup();vm.runInContext(helpers+code,context);
(async()=>{
 assert.equal(reads,0);assert.equal(calls.length,0);await fire(f("download"));assert.equal(downloads.length,0);
 await submit();assert.equal(reads,2);assert.equal(calls.length,1);assert(!f("result").hidden);assert.equal(downloads.length,0);
 assert.deepEqual(calls[0],{action:"event_worker_review",
 event_document:{document_base64:Buffer.from(eventRaw).toString("base64"),expected_document:sha(eventRaw),expected_plan:ep},
 worker_document:{document_base64:Buffer.from(workerRaw).toString("base64"),expected_document:sha(workerRaw),expected_plan:wp},attempts:2,trigger});
 assert.match(f("contracts").textContent,/"event":"object"/);assert.match(f("contracts").textContent,/"rows":"records"/);
 assert.equal(f("spec").value,spec);assert.equal(f("binding").textContent,binding);
 assert.equal(source.value,"unchanged");assert.equal(inputs.value,'{"n":-9223372036854775808}');
 await fire(f("download"));await fire(f("download-trigger"));assert.equal(downloads.length,2);
 assert.deepEqual(downloads[0],[spec,"application/json;charset=utf-8","route.json"]);
 assert.equal(downloads[1][2],"event-trigger-draft.json");assert.deepEqual(JSON.parse(downloads[1][0]),{schema:1,kind:"event-worker-trigger-draft",trigger});
 assert.match(f("command").value,/^atomloom event-worker-review --event-document event-plan.json --worker-document worker-plan.json --route-spec route.json --expect-route-spec [0-9a-f]{64}$/);
 for(const mutate of [
  r=>r.binding="bad",r=>r.worker.plan_sha256=ep,r=>r.event.outputs={wrong:"object"},
  r=>r.event.inputs={event:"unknown"},r=>r.worker.document_sha256="f".repeat(64),
  r=>r.route_spec_sha256="f".repeat(64),r=>r.route_spec_json="{}",
  r=>r.trigger.source="other",r=>r.additional=true,r=>r.attempts=3,
  r=>{r.route_spec_json=spec.replace('"schema":1','"schema":1,"schema":1');r.route_spec_sha256=sha(r.route_spec_json)}
 ]) {
   setup();const bad=JSON.parse(JSON.stringify(reply));mutate(bad);mode=()=>Promise.resolve(response(bad));await submit();assert(f("result").hidden);assert(f("download").disabled);
 }
 // Exercise the actual bounded read loop and actual shared strict JSON
 // scanner on raw bytes (not objects which have already lost duplicate keys).
 const raw=JSON.stringify(reply);
 const replacements=[
  ['"schema":1','"schema":1,"schema":1'],
  ['"schema":1','"schema":1.0000000000000000000001'],
  ['"schema":1','"schema":9007199254740993'],
  ['"attempts":2','"attempts":2e0'],
  ['"attempts":2','"attempts":2.0000000000000000001'],
  ['"schema":1','"schema":1,"sch\\u0065ma":1'],
  ['"event":{','"event":null,"event":{'],
  ['"document_sha256":"'+sha(eventRaw)+'"','"document_sha256":"bad","document_sha256":"'+sha(eventRaw)+'"'],
  ['"plan_sha256":"'+wp+'"','"plan_sha256":"bad","plan_sha256":"'+wp+'"'],
  ['"source":"'+trigger.source+'"','"source":"bad","source":"'+trigger.source+'"'],
  ['"rows":"records"','"rows":"unknown","r\\u006fws":"records"'],
  ['"rows":"records"','"rows":"rec\\ud800ords"'],
  ['"rows":"records"','"row\\udc00s":"records"'],
  ['"type":"'+trigger.type+'"','"type":"\\ud800"']
 ];
 const invalid=[
  ...replacements.map(([a,b])=>{assert(raw.includes(a));const v=raw.replace(a,b);assert.notEqual(v,raw);return v;}),
  raw.slice(0,-1),raw+"x","\ufeff"+raw,Buffer.concat([Buffer.from(raw),Buffer.from([0xff])]),
  raw+" ".repeat(65537-Buffer.byteLength(raw))
 ];
 for(const bad of invalid){
   setup();mode=()=>Promise.resolve(rawResponse(bad));await submit();assert(f("result").hidden);assert(f("download").disabled);assert(f("download-trigger").disabled);
 }
 for(const media of [null,"text/html","application/jsonx","application/json; charset=latin1","application/json; charset=utf-8; extra=yes","application/json, text/plain"]){
   setup();mode=()=>Promise.resolve(rawResponse(raw,media));await submit();assert(f("result").hidden);assert(f("download").disabled);
 }
 for(const media of ["application/json","application/json; charset=utf-8",'Application/JSON; Charset="UTF-8"']){
   setup();mode=()=>Promise.resolve(rawResponse(raw,media));await submit();assert(!f("result").hidden);
 }
 // Exact byte limit is admitted; valid escaped spelling of an outer key
 // and a valid surrogate pair in caller-provided declaration are admitted.
 setup();mode=()=>Promise.resolve(rawResponse(raw+" ".repeat(65536-Buffer.byteLength(raw))));await submit();assert(!f("result").hidden);
 setup();mode=()=>Promise.resolve(rawResponse(raw.replace('"schema":1','"sch\\u0065ma":1')));await submit();assert(!f("result").hidden);
 setup();const originalType=f("type").value;f("type").value="example.\ud83d\ude00";
 const emoji=JSON.parse(raw);emoji.trigger.type=f("type").value;
 mode=()=>Promise.resolve(rawResponse(JSON.stringify(emoji).replace("😀","\\ud83d\\ude00")));await submit();assert(!f("result").hidden);
 f("type").value=originalType;
 setup();f("worker-document").value="f".repeat(64);let n=calls.length;await submit();assert.equal(calls.length,n);
 setup();f("event-file").files=[{size:262145,arrayBuffer(){throw Error("oversize read")}}];await submit();assert.equal(calls.length,n);
 setup();f("attempts").value="17";await submit();assert.equal(calls.length,n);
 setup();f("deadline").value="2027-01-01";await submit();assert.equal(calls.length,n);
 // Held response must not repopulate after close/reopen, route, revision or file/pin/trigger edit and revert.
 for(const name of ["close","route","editor","file","pin","trigger","cancel"]){
  setup();const held=deferred(),arrived=deferred(),before=calls.length;mode=()=>{arrived.resolve();return held.promise;};
  const promise=submit();let timeout;
  try{await Promise.race([arrived.promise,new Promise((_,reject)=>{timeout=setTimeout(()=>reject(Error("no actual fetch dispatch: "+name)),5000);})]);}
  finally{clearTimeout(timeout);}
  assert.equal(calls.length,before+1,name);
  if(name==="close"){f("panel").open=false;observers[0]([{oldValue:""}]);f("panel").open=true;}
  if(name==="route"){location.hash="#catalog";hooks.hashchange();location.hash="#compose";}
  if(name==="editor"){context.revision++;await fire(source,"input");}
  if(name==="file"){await fire(f("event-file"),"change");}
  if(name==="pin"){await fire(f("event-plan"),"input");}
  if(name==="trigger"){await fire(f("source"),"input");}
  if(name==="cancel"){await fire(f("cancel"));}
  held.resolve(response());await promise;assert(f("result").hidden,name);assert(f("download").disabled);
 }
 setup();await submit();const old=downloads.length;await fire(f("source"),"input");await fire(f("download"));assert.equal(downloads.length,old);
 assert(calls.every(x=>x.action==="event_worker_review"));assert.equal(source.value,"unchanged");
 console.log("PASS inert event-worker explicit exact file/pin review, canonical spec/typed ports, separate trigger download, closed JSON media type/raw UTF-8 response, exact number tokens, duplicate/escaped keys, malformed scalars and exact 64KiB, stale/route guards, zero execution");
})().catch(e=>{console.error(e);process.exitCode=1});
