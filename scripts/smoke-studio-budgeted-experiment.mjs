import assert from "node:assert/strict";
import {createHash,webcrypto} from "node:crypto";
import {readFileSync} from "node:fs";
import vm from "node:vm";

const base=process.argv[3]?new URL(process.argv[3]):new URL("../",import.meta.url);
const js=readFileSync(process.argv[2]??new URL("studio/assets/studio.js",base),"utf8");
const read=path=>readFileSync(new URL(path,base),"utf8");
const sha=text=>createHash("sha256").update(text).digest("hex");
const spec=read("examples/budgeted-maintenance-lab/spec.json");
const scorer=read("examples/scored-maintenance-lab/scorer.loom.json");
const validation=read("examples/scored-maintenance-lab/validation.json");
const holdout=read("examples/budgeted-maintenance-lab/holdout.json");
const a=read("examples/scored-maintenance-lab/conservative.loom.json");
const b=read("examples/scored-maintenance-lab/restrictive.loom.json");
const e=JSON.parse(spec).experiment;
const path="/api/authoring",home="http://127.0.0.1:7071";
const artifact='{"mock":"fixture only"}',pin=sha(artifact);
const planA="a".repeat(64),planB="b".repeat(64);
const stats=(bytes)=>({native_calls:4,step_budget_used:4,output_byte_budget_used:bytes});
const scores=[
  {id:"conservative",sha256:sha(a),plan_sha256:planA,total_score:38,scored:4,failed:0,counters:stats(74)},
  {id:"restrictive",sha256:sha(b),plan_sha256:planB,total_score:31,scored:4,failed:0,counters:stats(78)},
];
const selection={schema:1,spec_sha256:sha(spec),selection:{status:"selected",cases:4,winner:"conservative",frontier:["conservative"],scores},
  artifact_sha256:pin,artifact_base64:Buffer.from(artifact).toString("base64")};
const identity={schema:1,status:"frozen_budgeted_experiment",winner:"conservative",artifact_sha256:pin,
  plan_sha256:planA,scorer_plan_sha256:e.scorer.plan_sha256,holdout_sha256:e.holdout_sha256};
const evaluation={schema:1,evaluation:{status:"not_passed",winner:"conservative",artifact_sha256:pin,
  plan_sha256:planA,scorer_plan_sha256:e.scorer.plan_sha256,holdout_sha256:e.holdout_sha256,
  cases:4,total_score:29,scored:4,failed:0,counters:stats(76)}};

// Small DOM harness: tests control transitions, request envelopes and exact
// projection. It is not evidence of a native run; native Go/API and browser
// smoke use the real server separately.
function node(tag="div"){
  return {tag,children:[],listeners:{},files:[],disabled:false,hidden:false,open:true,
    _value:"",get value(){return this._value;},set value(v){this._value=v;if(!v&&this.tag==="file")this.files=[];},
    textContent:"",append(...v){this.children.push(...v);for(const x of v)x.parent=this;},
    replaceChildren(...v){this.children=v;},addEventListener(event,fn){this.listeners[event]=fn;},
    remove(){if(this.parent)this.parent.children=this.parent.children.filter(x=>x!==this);}};
}
function candidateRow(){
  const n=node("fieldset"),m=new Map();
  for(const key of ["id","file","pin","hash","remove"])m.set("[data-budgeted-"+key+"]",node(key==="file"?"file":"input"));
  n.querySelector=key=>m.get(key);return n;
}
const names=[
  "panel","candidates","select","spec-hash","add","freeze","download","verify","holdout",
  "verify-form","winner-plan","scorer-plan","holdout-pin","evaluation","result","freeze-form","trusted-pin",
  "summary","scores","artifact","status","row","spec","spec-pin","scorer","validation","select-form","cancel",
];
const resumeNames=["panel","artifact","pin","open","open-form","ready","winner","artifact-pin","plan","scorer","holdout-pin","policy","verify-form","holdout","verify","evaluation","cancel","status"];
const elements=new Map([...names,...resumeNames.map(n=>"resume-"+n)].map(n=>[n,node(["holdout","spec","scorer","validation","resume-artifact","resume-holdout"].includes(n)?"file":"div")]));
elements.get("row").content={firstElementChild:{cloneNode:()=>candidateRow()}};
const field=n=>elements.get(n),tools=node("details"),calls=[],reads=[],downloads=[];
const sourceFile=(name,text)=>({name,size:Buffer.byteLength(text),text});
let selectReply=selection,gate=null;
const reopenReply={schema:1,identity,holdout_policy:{minimum_mean:e.holdout_min_mean,budget:JSON.parse(spec).holdout_budget}};
const observations=new Map(),windowListeners={};
const context=vm.createContext({
  Blob,TextEncoder,TextDecoder,URL,AbortController,Response,Buffer,crypto:webcrypto,atob,btoa,
  window:{setTimeout,clearTimeout,addEventListener(n,fn){(windowListeners[n]??=[]).push(fn);}},document:{createElement:node},
  MutationObserver:class {constructor(fn){this.fn=fn;}observe(target){observations.set(target,this.fn);}},
  location:{href:home+"/#compose",hash:"#compose"},el:id=>id==="compose-tools"?tools:field(id.slice(13)),
  STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,REQUEST_LIMIT:1024*1024,
  isReceiptPin:p=>typeof p==="string"&&p.length===64&&/^[0-9a-f]+$/.test(p),
  galleryFields:(v,keys)=>v!==null&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===keys,
  servicePackSHA:async text=>sha(text),servicePackBase64:text=>Buffer.from(text).toString("base64"),
  exactReplayUTF8:async (f,cap)=>{assert(f&&f.size<=cap);reads.push(f.name);return f.text;},
  downloadBinaryPreview:(bytes,type,name)=>downloads.push({text:new TextDecoder().decode(bytes),type,name}),
  fetch:async (url,init)=>{
    assert.equal(url,path);const req=JSON.parse(init.body);calls.push(req);
    const action=req.action;
    const reply=action==="lab_budgeted_experiment_select"?selectReply:
      action==="lab_budgeted_experiment_freeze"?identity:
      action==="lab_budgeted_experiment_reopen"?reopenReply:
      action==="lab_budgeted_experiment_verify"?evaluation:null;
    assert(reply);
    if(gate)await gate;
    return {ok:true,redirected:false,url:home+path,body:new Response(JSON.stringify(reply)).body};
  },
});
function cut(a,b){const s=js.indexOf(a),t=js.indexOf(b,s);assert(s>=0&&t>s);return js.slice(s,t);}
const helpers=cut("function uniqueCaptureJSON","const historyChanges")+
  cut("function literalExpDecodeB64","function literalExpCounts");
const content=cut("// Budgeted research Lab:","// Resume an independently pinned exact-match experiment");
vm.runInContext(helpers+content,context);
const act=async(fieldName,event)=>await field(fieldName).listeners[event]({preventDefault(){}});
const rows=field("candidates").children;
assert.equal(rows.length,2);assert.equal(field("holdout").disabled,true);
assert.equal(calls.length,0);assert.equal(reads.length,0);
field("spec").files=[sourceFile("spec",spec)];field("spec-pin").value=sha(spec);
field("scorer").files=[sourceFile("scorer",scorer)];field("validation").files=[sourceFile("validation",validation)];
for(const [i,[id,raw]] of [["conservative",a],["restrictive",b]].entries()){
  rows[i].querySelector("[data-budgeted-id]").value=id;
  rows[i].querySelector("[data-budgeted-file]").files=[sourceFile(id,raw)];
  rows[i].querySelector("[data-budgeted-pin]").value=sha(raw);
}
await act("select-form","submit");
assert.deepEqual(reads,["spec","scorer","validation","conservative","restrictive"]);
assert.deepEqual(Object.keys(calls[0]).sort(),["action","candidates","expected_spec","scorer_base64","spec_base64","validation_base64"]);
assert.equal(field("freeze-form").hidden,false);assert.equal(field("holdout").disabled,true);
assert.equal(downloads.length,0);await act("download","click");assert.equal(downloads[0].text,artifact);
field("trusted-pin").value="0".repeat(64);await act("freeze-form","submit");
assert.equal(calls.length,1);assert.equal(field("holdout").disabled,true);
field("trusted-pin").value=pin;await act("freeze-form","submit");
assert.deepEqual(Object.keys(calls[1]).sort(),["action","artifact_base64","expected_artifact"]);
assert.equal(field("holdout").disabled,false);
field("holdout").files=[sourceFile("holdout",holdout)];await act("holdout","change");
assert.equal(reads.includes("holdout"),false);assert.equal(calls.length,2);
await act("verify-form","submit");
assert.equal(reads.at(-1),"holdout");assert.equal(calls[2].action,"lab_budgeted_experiment_verify");
assert.equal(calls[2].expected_artifact,pin);assert.equal(calls[2].expected_scorer,e.scorer.plan_sha256);
assert.equal(field("evaluation").hidden,false);assert.match(field("evaluation").textContent,/29.+76.+не пройдены/);

// Input mutation aborts stale selection, hides old artifacts and holdout.
let release;gate=new Promise(r=>{release=r;});
const stale=act("select-form","submit");
while(calls.length<4)await new Promise(r=>setTimeout(r,0));
await act("select-form","input");release();await stale;gate=null;
assert.equal(field("result").hidden,true);assert.equal(field("holdout").disabled,true);

// Stale freeze replies cannot unlock a holdout. A changed independently
// retained pin cancels the previously submitted exact artifact.
await act("select-form","submit");
field("trusted-pin").value=pin;
gate=new Promise(r=>{release=r;});
let count=calls.length;
const staleFreeze=act("freeze-form","submit");
while(calls.length===count)await new Promise(r=>setTimeout(r,0));
field("trusted-pin").value="0".repeat(64);await act("trusted-pin","input");
release();await staleFreeze;gate=null;
assert.equal(field("holdout").disabled,true);assert.equal(field("verify-form").hidden,true);
field("trusted-pin").value=pin;await act("freeze-form","submit");
assert.equal(field("holdout").disabled,false);

// A malformed held-out pin is rejected locally without a verification
// request; selecting a replacement file does not automatically read it.
field("holdout").files=[sourceFile("wrong-holdout","wrong bytes")];await act("holdout","change");
count=calls.length;await act("verify-form","submit");
assert.equal(calls.length,count);assert.equal(field("evaluation").hidden,true);

// A stale verification reply cannot display a result after file change.
field("holdout").files=[sourceFile("holdout",holdout)];await act("holdout","change");
gate=new Promise(r=>{release=r;});count=calls.length;
const staleVerify=act("verify-form","submit");
while(calls.length===count)await new Promise(r=>setTimeout(r,0));
field("holdout").files=[sourceFile("wrong-holdout","changed during request")];await act("holdout","change");
release();await staleVerify;gate=null;
assert.equal(field("evaluation").hidden,true);

// Every candidate file fits its own bound; the serialized aggregate
// nevertheless exceeds one MiB. No request may be dispatched.
await act("add","click");await act("add","click");
for(const [i,row] of field("candidates").children.entries()){
  const text="x".repeat(240*1024)+i;
  row.querySelector("[data-budgeted-id]").value="large"+i;
  row.querySelector("[data-budgeted-file]").files=[sourceFile("large"+i,text)];
  row.querySelector("[data-budgeted-pin]").value=sha(text);
}
count=calls.length;await act("select-form","submit");
assert.equal(calls.length,count);assert.equal(field("result").hidden,true);assert.equal(field("holdout").disabled,true);
for(const row of field("candidates").children.slice(2))row.querySelector("[data-budgeted-remove]").listeners.click();
for(const [i,[id,text]] of [["conservative",a],["restrictive",b]].entries()){
  rows[i].querySelector("[data-budgeted-id]").value=id;
  rows[i].querySelector("[data-budgeted-file]").files=[sourceFile(id,text)];
  rows[i].querySelector("[data-budgeted-pin]").value=sha(text);
}

// Real no-selection projection: all work completed at 4 calls, but a
// declared ceiling of 3 excludes both candidates. No artifact is accepted.
const constrained=JSON.parse(spec);constrained.validation_budget.native_calls=3;
const constrainedRaw=JSON.stringify(constrained),constrainedPin=sha(constrainedRaw);
field("spec").files=[sourceFile("constrained",constrainedRaw)];field("spec-pin").value=constrainedPin;
selectReply={schema:1,spec_sha256:constrainedPin,selection:{status:"no_selection",cases:4,frontier:[],scores}};
await act("select-form","submit");
assert.equal(field("result").hidden,false);assert.equal(field("freeze-form").hidden,true);assert.equal(field("holdout").disabled,true);
assert.match(field("summary").textContent,/Ни один вариант/);
field("spec").files=[sourceFile("spec",spec)];field("spec-pin").value=sha(spec);

// Tie or tradeoff has no artifact and cannot enable a holdout.
selectReply={schema:1,spec_sha256:sha(spec),selection:{status:"ambiguous",cases:4,frontier:["conservative","restrictive"],scores:[scores[0],
  {...scores[1],total_score:38,counters:stats(74)}]}};
await act("select-form","submit");assert.equal(field("result").hidden,false);assert.equal(field("freeze-form").hidden,true);assert.equal(field("holdout").disabled,true);
// Forged unique report with same tie is refused by client Pareto recomputation.
selectReply={...selection,selection:{...selection.selection,scores:selectReply.selection.scores}};
await act("select-form","submit");assert.equal(field("result").hidden,true);assert.equal(field("holdout").disabled,true);

// Strict JSON integer and duplicate refusals from exact text (not JS rounding).
for(const malformed of ['{"n":1e0}','{"n":1.0}','{"n":9007199254740993}','{"n":1,"\\u006e":2}']){
  assert.throws(()=>vm.runInContext("budgetedStrictJSON("+JSON.stringify(malformed)+",1024)",context));
}
assert.equal(vm.runInContext('budgetedStrictJSON(\'{"n":1099511627776}\',1024).n',context),2**40);
console.log("Budgeted Studio mocked controls: explicit select/freeze/holdout only, artifact download, stale cancellation in all stages, oversized no-dispatch, no-selection/tie/refusal, strict integers and duplicates.");

// Fresh-session opener has no selection state and does not parse the embedded
// artifact as JS numeric data. Mock payload above supplies server metadata.
const resume=n=>field("resume-"+n),run=(n,event)=>act("resume-"+n,event);
assert.equal(resume("holdout").disabled,true);
const before=calls.length,readBefore=reads.length;
resume("artifact").files=[sourceFile("resume-artifact",artifact)];
resume("pin").value="0".repeat(64);
await run("open-form","submit");assert.equal(calls.length,before);
assert.equal(resume("holdout").disabled,true);
resume("pin").value=pin;
await run("open-form","submit");
assert.equal(calls.length,before+1);
assert.deepEqual(Object.keys(calls.at(-1)).sort(),["action","artifact_base64","expected_artifact"]);
assert.equal(calls.at(-1).action,"lab_budgeted_experiment_reopen");
assert.deepEqual(reads.slice(readBefore),["resume-artifact","resume-artifact"]);
assert.equal(resume("holdout").disabled,false);assert.match(resume("policy").textContent,/Средняя оценка/);
resume("holdout").files=[sourceFile("resume-wrong","wrong")];await run("holdout","change");
count=calls.length;await run("verify-form","submit");assert.equal(calls.length,count);
resume("holdout").files=[sourceFile("resume-holdout",holdout)];await run("holdout","change");
await run("verify-form","submit");assert.equal(calls.at(-1).action,"lab_budgeted_experiment_verify");
assert.match(resume("evaluation").textContent,/Баллы: 29/);assert.match(resume("evaluation").textContent,/не пройдены/);
// Stale open even if the user restores the same pin.
gate=new Promise(r=>{release=r;});count=calls.length;
const lateOpen=run("open-form","submit");
while(calls.length===count)await new Promise(r=>setTimeout(r,0));
resume("pin").value="0".repeat(64);await run("pin","input");resume("pin").value=pin;await run("pin","input");
release();await lateOpen;gate=null;assert.equal(resume("ready").hidden,true);
await run("open-form","submit");
resume("holdout").files=[sourceFile("resume-holdout",holdout)];await run("holdout","change");
gate=new Promise(r=>{release=r;});count=calls.length;
const lateVerify=run("verify-form","submit");
while(calls.length===count)await new Promise(r=>setTimeout(r,0));
observations.get(resume("panel"))([{oldValue:""},{oldValue:null}]);
release();await lateVerify;gate=null;assert.equal(resume("ready").hidden,true);assert.equal(resume("evaluation").hidden,true);
await run("open-form","submit");for(const fn of windowListeners.hashchange)fn();assert.equal(resume("ready").hidden,true);
console.log("Budgeted reopen mocked controls: explicit independent pin, separate holdout, exact policy/29 refusal, stale pin and disclosure/route revoke.");
