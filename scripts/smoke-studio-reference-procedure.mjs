// From the repository root: node scripts/smoke-studio-reference-procedure.mjs
// Optional first argument: path to an isolated Studio JavaScript draft.
import assert from "node:assert/strict";
import {createHash,webcrypto} from "node:crypto";
import {readFileSync} from "node:fs";
import vm from "node:vm";

const js=readFileSync(process.argv[2]??new URL("../studio/assets/studio.js",import.meta.url),"utf8");
function cut(a,b){const s=js.indexOf(a),t=js.indexOf(b,s);assert(s>=0&&t>s,a);return js.slice(s,t);}
const sha=raw=>createHash("sha256").update(raw).digest("hex"),b64=raw=>Buffer.from(raw).toString("base64");
const home="http://127.0.0.1:7071",path="/api/authoring";
const capsule='{"mock":"synthetic transport only; not a native capsule"}',pin=sha(capsule),plan="a".repeat(64);
// This is deliberately a mocked response document, NOT an admissible
// reference-procedure capsule. Native reference drafts require ref-only
// bindings. Exercise the UI's lossless byte transport with the int64 edge.
const source='{"schema":1,"name":"synthetic","inputs":{"n":"int64"},"steps":[{"id":"edge","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":-9223372036854775808}}}],"outputs":{"n":{"ref":"steps.edge"}}}';
const reply={schema:1,status:"pinned_reference_procedure",id:"archive",version:"1.0.0",
  procedure_sha256:pin,reference_sha256:"b".repeat(64),plan_sha256:plan,catalog_sha256:"c".repeat(64),
  fresh_sha256:"d".repeat(64),fresh_cases:2,inputs:{n:"int64"},outputs:{n:"int64"},
  document_base64:b64(source),document_sha256:sha(source)};
const dirtySource="dirty editor formula",dirtyInputs='{"n":9223372036854775807}',dirtyTrace="old trace sentinel";
const reads=[],calls=[],prompts=[],violations=[],observations=new Map(),windowListeners={};
let accept=false,gate=null,wire=JSON.stringify(reply),responseMutator=null,kirovChanges=0,refreshes=0,trace=dirtyTrace;
let context;
function node(){
  return {listeners:{},files:[],value:"",disabled:false,hidden:false,open:true,textContent:"",
    addEventListener(k,fn){(this.listeners[k]??=[]).push(fn);},
    dispatchEvent(e){for(const fn of this.listeners[e.type]??[])fn(e);return true;},
    removeAttribute(k){assert.equal(k,"placeholder");}
  };
}
const names=["panel","capsule","pin","plan-pin","inspect","open","ready","identity","procedure","plan","catalog","reference","fresh","inputs","outputs","document-pin","source","status","cancel","inspect-form"];
const elements=new Map(names.map(n=>["reference-procedure-"+n,node()]));
for(const id of ["compose-tools","builtin-example","studio-house-prepared-note","studio-house-input-help","studio-house-use-prepared","studio-house-input-file"])elements.set(id,node());
const field=n=>elements.get("reference-procedure-"+n),tools=elements.get("compose-tools");
const formula=node(),inputs=node(),workspaceMessage=node(),previewButton=node();
formula.value=dirtySource;inputs.value=dirtyInputs;workspaceMessage.textContent="old message sentinel";
const editEvents=[];
for(const el of [formula,inputs])el.addEventListener("input",()=>{
  editEvents.push(el===formula?"formula":"inputs");
  vm.runInContext("revision++",context);
  trace="";
});
const location={href:home+"/#compose",hash:"#compose"};
function sourceFile(name,raw,readGate=null){
  const bytes=Buffer.from(raw);
  return {name,size:bytes.length,arrayBuffer:async()=>{
    reads.push(name);
    if(readGate)await readGate;
    return Uint8Array.from(bytes).buffer;
  }};
}
const file=sourceFile("capsule",capsule);
context=vm.createContext({
  Blob,TextEncoder,TextDecoder,URL,AbortController,Response,Buffer,Event,crypto:webcrypto,atob,btoa,
  window:{setTimeout,clearTimeout,addEventListener(n,fn){(windowListeners[n]??=[]).push(fn);},
    confirm(message){prompts.push(message);return accept;}},
  MutationObserver:class {constructor(fn){this.fn=fn;}observe(target,opts){
    assert.deepEqual(Array.from(opts.attributeFilter),["open"]);assert.equal(opts.attributeOldValue,true);
    observations.set(target,this.fn);
  }},
  location,el:id=>elements.get(id),formula,inputs,workspaceMessage,revision:0,
  setKirovMode(on){assert.equal(on,false);kirovChanges++;},
  refreshExampleHelp(){refreshes++;},
  form:{querySelector(k){assert.equal(k,'button[value="preview-stream"]');return previewButton;}},
  fetch:async(url,init)=>{
    const req=JSON.parse(init.body);
    calls.push({url,req,init});
    try{
      assert.equal(url,path);assert.equal(init.method,"POST");assert.equal(init.headers["Content-Type"],"application/json");
      assert.equal(init.credentials,"same-origin");assert.equal(init.redirect,"error");assert.equal(init.referrerPolicy,"same-origin");
      assert.equal(init.signal.aborted,false);
      assert.deepEqual(Object.keys(req).sort(),["action","capsule_base64","expected_plan","expected_procedure"]);
      assert.equal(req.action,"reference_procedure_inspect");
      assert.equal(req.expected_procedure,pin);assert.equal(req.expected_plan,plan);assert.equal(req.capsule_base64,b64(capsule));
    }catch(e){violations.push(e.message);}
    // Snapshot response at dispatch, so late responses are a real stale test.
    const response=wire,mutator=responseMutator;
    if(gate)await gate;
    const value={ok:true,redirected:false,url:home+path,body:new Response(response).body};
    return mutator?mutator(value):value;
  }
});
// Execute actual production lexical/scalar check, digest/codec, strict
// response parser, and shared Workspace replacement logic, not reimplementations.
const helpers=cut("function galleryFields(","function galleryText(")+
  cut("function uniqueCaptureJSON(","const historyChanges =")+
  cut("function scanEditorJSONObject(","function stageDocumentSample(")+
  cut("function replaceWorkspaceEditors(","workspaceFile.addEventListener(")+
  cut("async function exactReplayUTF8(","const HUB_DIFF_FLAGS")+
  cut("async function servicePackSHA(","function servicePackContract(")+
  cut("function budgetedStrictJSON(","function budgetedCounterShape(")+
  cut("function isReceiptPin(","async function encodeReceiptFile(")+
  cut("const STARTER_KINDS =","const STARTER_ID =")+js.match(/^const STARTER_ID =.*;$/m)[0]+"\n"+
  js.match(/^const FORMULA_LIMIT =.*;$/m)[0]+"\n"+
  js.match(/^const INPUT_LIMIT =.*;$/m)[0]+"\n"+
  js.match(/^const REQUEST_LIMIT =.*;$/m)[0]+"\n";
const content=cut("// Inspect and explicitly open a pinned reference capsule without running it.","// Resume an independently pinned exact-match experiment");
vm.runInContext(helpers+content,context);
async function act(n,event){for(const fn of field(n).listeners[event]??[])await fn({preventDefault(){}});}
async function emit(el,event){for(const fn of el.listeners[event]??[])await fn({preventDefault(){}});}
async function waitFor(pred){for(let i=0;i<1000&&!pred();i++)await new Promise(r=>setTimeout(r,1));assert(pred(),"mock dispatch did not occur");}
const inspect=()=>act("inspect-form","submit"),open=()=>act("open","click");
function unchanged(){
  assert.equal(formula.value,dirtySource);assert.equal(inputs.value,dirtyInputs);assert.equal(trace,dirtyTrace);
  assert.deepEqual(editEvents,[]);assert.equal(kirovChanges,0);assert.equal(refreshes,0);
  assert.equal(workspaceMessage.textContent,"old message sentinel");
}
function disarmed(){
  assert.equal(field("ready").hidden,true);assert.equal(field("open").disabled,true);
  assert.equal(field("source").value,"");
  for(const n of ["identity","procedure","plan","catalog","reference","fresh","inputs","outputs","document-pin"])assert.equal(field(n).textContent,"");
}
async function ready(expectedSource=source){
  await inspect();assert.equal(field("ready").hidden,false);assert.equal(field("open").disabled,false);
  assert.equal(field("source").value,expectedSource);assert.equal(field("identity").textContent,"archive@1.0.0");
  assert.equal(field("inputs").textContent,"n: int64");assert.equal(field("outputs").textContent,"n: int64");
  assert.equal(field("procedure").textContent,pin);assert.equal(field("plan").textContent,plan);
  assert.equal(field("catalog").textContent,reply.catalog_sha256);assert.equal(field("reference").textContent,reply.reference_sha256);
  assert.equal(field("fresh").textContent,"2 · SHA-256 "+reply.fresh_sha256);
  assert.equal(field("document-pin").textContent,sha(expectedSource));
  unchanged();
}
disarmed();assert.deepEqual(calls,[]);assert.deepEqual(reads,[]);unchanged();
field("capsule").files=[file];await act("capsule","change");
field("pin").value=pin;await act("pin","input");
field("plan-pin").value=plan;await act("plan-pin","input");
assert.deepEqual(calls,[]);assert.deepEqual(reads,[]);unchanged();

// Invalid independent pin forms refuse before reading bytes, valid wrong
// digest refuses before dispatch, and actual file size/codec is gated.
field("plan-pin").value="X".repeat(64);await inspect();assert.deepEqual(reads,[]);disarmed();
field("plan-pin").value=plan;
field("pin").value="0".repeat(64);await inspect();assert.deepEqual(reads,["capsule"]);assert.deepEqual(calls,[]);disarmed();
field("pin").value=pin;
field("capsule").files=[{size:80*1024+1,arrayBuffer(){throw Error("must not read oversize");}}];
await inspect();assert.deepEqual(reads,["capsule"]);assert.deepEqual(calls,[]);disarmed();
field("capsule").files=[sourceFile("bad-utf8",Buffer.from([0xff]))];await inspect();
assert.deepEqual(reads,["capsule","bad-utf8"]);assert.deepEqual(calls,[]);disarmed();
field("capsule").files=[file];await ready();assert.equal(calls.length,1);assert.deepEqual(violations,[]);

// Dirty decline: shared replacement logic must not mutate anything.
await open();assert.equal(prompts.length,1);unchanged();assert.equal(field("ready").hidden,false);

// Corrupt or non-closed response metadata and document must each disarm,
// even though the local capsule digest and the response's plan pins match.
const malformed=[
  {...reply,extra:"x"}, {...reply,fresh:[]}, {...reply,document:JSON.parse(source)},
  {...reply,schema:2}, {...reply,status:"executed"}, {...reply,id:"with.dot"}, {...reply,id:""}, {...reply,version:"01.0.0"},
  {...reply,procedure_sha256:"0".repeat(64)}, {...reply,plan_sha256:"0".repeat(64)},
  {...reply,reference_sha256:"invalid"}, {...reply,catalog_sha256:"invalid"}, {...reply,fresh_sha256:"invalid"},
  {...reply,fresh_cases:1}, {...reply,fresh_cases:65}, {...reply,inputs:[]}, {...reply,outputs:{}}, {...reply,outputs:{"bad.port":"int64"}},
  {...reply,inputs:{n:"untyped"}}, {...reply,document_sha256:"0".repeat(64)},
  {...reply,document_base64:reply.document_base64.slice(0,4)+"\n"+reply.document_base64.slice(4)},
  {...reply,document_base64:"AB=="}, {...reply,document_base64:"/w==",document_sha256:sha(Buffer.from([0xff]))},
];
for(const invalid of malformed){
  wire=JSON.stringify(invalid);const before=calls.length;
  await inspect();assert.equal(calls.length,before+1);disarmed();await open();unchanged();assert.equal(prompts.length,1);
}
for(const invalidSource of ['{"n":9223372036854775808}', '{"n":-9223372036854775809}', '{"n":1.0}', '{"n":1e0}', '{"a":1,"\\u0061":2}', '[1]', "{\"n\":\"\\ud800\"}", "{\"n\":\"\\udc00\"}", "{\"n\":\"\\uD800\\u0061\"}", "{\"\\ud800\":1}", "{\"n\":\"\\ud800x\"}"]){
  wire=JSON.stringify({...reply,document_base64:b64(invalidSource),document_sha256:sha(invalidSource)});
  await inspect();disarmed();unchanged();
}
for(const invalidWire of [JSON.stringify(reply).replace('"schema":1','"schema":1,"schema":1'),
  JSON.stringify(reply).replace('"fresh_cases":2','"fresh_cases":2.0'),
  JSON.stringify(reply).replace('"fresh_cases":2','"fresh_cases":9007199254740993')]){
  wire=invalidWire;await inspect();disarmed();unchanged();
}
wire=JSON.stringify(reply);
for(const mutate of [r=>({...r,redirected:true}),r=>({...r,url:home+"/api/other"}),r=>({...r,ok:false})]){
  responseMutator=mutate;await inspect();disarmed();unchanged();
}
responseMutator=null;

// A pending local read belongs to one generation even when the original
// file is restored before it resolves. No stale read may dispatch a request.
let release;const readGate=new Promise(r=>release=r),slowFile=sourceFile("slow-capsule",capsule,readGate);
field("capsule").files=[slowFile];await act("capsule","change");
let before=calls.length,readCount=reads.length;
const lateRead=inspect();await waitFor(()=>reads.length===readCount+1);
field("capsule").files=[file];await act("capsule","change");
field("capsule").files=[slowFile];await act("capsule","change");
release();await lateRead;assert.equal(calls.length,before);disarmed();unchanged();
field("capsule").files=[file];await act("capsule","change");

// Stale network responses cannot rearm or mutate editors. Pin/file changes
// are tested with a revert to the identical original value/object.
async function stale(change,restore=()=>{}){
  let release;gate=new Promise(r=>release=r);
  const before=calls.length,late=inspect();await waitFor(()=>calls.length===before+1);
  const signal=calls.at(-1).init.signal;
  await change();await restore();release();await late;gate=null;
  disarmed();await open();unchanged();assert.equal(prompts.length,1);
  return signal;
}
assert.equal((await stale(async()=>{field("pin").value="0".repeat(64);await act("pin","input");},
  async()=>{field("pin").value=pin;await act("pin","input");})).aborted,true);
assert.equal((await stale(async()=>{field("plan-pin").value="0".repeat(64);await act("plan-pin","input");},
  async()=>{field("plan-pin").value=plan;await act("plan-pin","input");})).aborted,true);
assert.equal((await stale(async()=>{field("capsule").files=[sourceFile("replacement",capsule)];await act("capsule","change");},
  async()=>{field("capsule").files=[file];await act("capsule","change");})).aborted,true);
await stale(()=>vm.runInContext("revision++",context));
assert.equal((await stale(()=>{location.hash="#editor";for(const fn of windowListeners.hashchange)fn();},
  ()=>{location.hash="#compose";for(const fn of windowListeners.hashchange)fn();})).aborted,true);
for(const detail of [field("panel"),tools]){
  assert.equal((await stale(()=>{
    detail.open=false;detail.open=true;
    // Deliver both mutation records when close/reopen coalesce; this
    // independently covers the current panel and its enclosing details.
    observations.get(detail)([{oldValue:""},{oldValue:null}]);
  })).aborted,true);
}
for(const target of [field("panel"),tools]){
  await ready();target.open=false;await emit(target,"toggle");target.open=true;await emit(target,"toggle");
  disarmed();await open();unchanged();
}
await ready();await act("cancel","click");disarmed();await open();unchanged();

// A completed inspection is still bound to the exact editor revision.
// A programmatic revision change without any event cannot use a stale Open.
await ready();vm.runInContext("revision++",context);await open();disarmed();unchanged();
// Valid escaped surrogate pair, actual scalar, escaped backslash, quotation,
// controls, slash and escaped key remain original text, including int64.
// This is still only a synthetic client transport fixture, not a native capsule.
const escapedSource=source.slice(0,-1)+",\"label\":\"\\uD83D\\uDE00\",\"direct\":\"🧪\",\"escaped\":\"\\\\uD800\",\"escaped_quote\":\"\\\"\",\"control\":\"\\n\\t\\r\",\"slash\":\"\\/\",\"\\u006b\":-9223372036854775808}";
assert.equal(JSON.parse(escapedSource).label,"😀");
assert.equal(JSON.parse(escapedSource).escaped,"\\uD800");
wire=JSON.stringify({...reply,document_base64:b64(escapedSource),document_sha256:sha(escapedSource)});
await ready(escapedSource);accept=true;
const count=calls.length,readFinal=reads.length;
await open();assert.equal(prompts.length,2);
assert.equal(formula.value,escapedSource);assert.equal(inputs.value,"{}");
assert.equal(trace,"");assert.deepEqual(editEvents,["formula","inputs"]);assert.equal(kirovChanges,1);assert.equal(refreshes,1);
assert.match(workspaceMessage.textContent,/Запуска не было/);assert.equal(calls.length,count);assert.equal(reads.length,readFinal);
disarmed();assert.deepEqual(violations,[]);
assert(calls.every(x=>x.url===path&&x.req.action==="reference_procedure_inspect"&&!Object.hasOwn(x.req,"execute")));
console.log("PASS Studio reference procedure mock: explicit read/pins, four-field request, strict closed response and Unicode escapes, lossless synthetic MinInt64 bytes, dirty decline and explicit open with {}, stale file/pin/revision/route/disclosure/cancel, no preview/execute/path/fresh. Not a native capsule or browser test.");
