"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const {webcrypto,createHash} = require("node:crypto");
const asset = fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const html = fs.readFileSync(path.join(__dirname,"../studio/assets/index.html"),"utf8");
assert.match(html,/id="studio-evidence-open" type="button" disabled/);
const nodes = {};
function element(id) {
  const handlers={};
  let value="",files=[];
  return {id,handlers,disabled:false,hidden:false,open:true,textContent:"",
    addEventListener(e,fn){handlers[e]=(handlers[e]||[]).concat(fn);},
    async fire(e){await Promise.all((handlers[e]||[]).map(fn=>fn()));},
    get value(){return value;},set value(v){value=v;if(v==="")files=[];},
    get files(){return files;},set files(v){files=v;}};
}
const el=id=>nodes[id] ||= element(id);
const panel=el("studio-evidence-import");panel.parentElement=element("disclosure");
const formula=element("formula"),inputs=element("inputs"),importer=element("importer"),workspaceFile=element("workspace");
formula.value="old formula";inputs.value='{"old":1}';
const picker=el("studio-evidence-file");
const source="loom 1;\nformula exact;\n# Привет 🧪\n";
const sample='{"low":-9223372036854775808,"high":9223372036854775807}';
const outputs='{\n  "high": 9223372036854775807,"low":-9223372036854775808\n}';
const sha=s=>createHash("sha256").update(s).digest("hex");
const pin="c".repeat(64);const trace={scope:"top_level",steps:[{id:"a",output_kind:"int64",state:"completed"},{id:"b",output_kind:"int64",state:"completed"}]};
function item(){return {schema:1,profile:"studio_preview_top_level_v1",source,source_sha256:sha(source),inputs_json:sample,inputs_sha256:sha(sample),outputs_json:outputs,outputs_sha256:sha(outputs),plan_sha256:pin,trace:structuredClone(trace)}}
function reply(){return {hash:pin,graph:{steps:[{id:"a",output:"int64",dependencies:[]},{id:"b",output:"int64",dependencies:["a"]}]}}}
const requests=[],restored=[];let response=reply(),redirected=false,url="http://127.0.0.1:8000/api/preview",allowOpen=true,wait=null;
const win=element("window");win.setTimeout=setTimeout;win.clearTimeout=clearTimeout;
const ctx={el,formula,inputs,workspaceFile,importer,revision:0,workspaceImport:0,location:{href:"http://127.0.0.1:8000/#editor",hash:"#editor"},window:win,
  TextEncoder,TextDecoder,Blob,URL,AbortController,crypto:webcrypto,FORMULA_LIMIT:256*1024,INPUT_LIMIT:512*1024,PREVIEW_WAIT_MS:1000,
  async fetch(route,options){requests.push({route,options});if(wait)await wait;return {ok:true,redirected,url,json:async()=>response}},
  replaceWorkspaceEditors(next){if(!allowOpen)return false;restored.push(next);formula.value=next.formula;inputs.value=next.inputs;return true;}
};
function extract(a,b){let i=asset.indexOf(a),j=asset.indexOf(b,i);assert(i>=0&&j>i);return asset.slice(i,j);}
vm.createContext(ctx);
vm.runInContext(extract("function scanEditorJSONObject(","function stageDocumentSample(")+
  extract("async function exactReplayUTF8(","function hubReviewKey(")+
  extract("function completedDependencyEvidence(","function renderCompletedGraphLinks(")+
  extract('const runEvidenceImportPanel = el("studio-evidence-import");','download.addEventListener("click",'),ctx);
const verify=el("studio-evidence-verify"),open=el("studio-evidence-open"),cancel=el("studio-evidence-cancel");
const dataEl=el("studio-evidence-historical-text"),status=el("studio-evidence-message");
async function pick(raw){picker.files=[new File([raw],"fixture.json",{type:"application/json"})];await picker.fire("change");}
async function review(raw=JSON.stringify(item())){await pick(raw);await verify.fire("click");}
async function main(){
  await pick(JSON.stringify(item()));assert.equal(requests.length,0);assert(open.disabled);
  await verify.fire("click");assert.equal(requests.length,1);assert(!open.disabled);assert.equal(restored.length,0);
  assert.deepEqual(JSON.parse(requests[0].options.body),{formula:source,inputs:"",execute:false,contract:true});
  assert.equal(requests[0].route,"/api/preview");assert.equal(dataEl.textContent,outputs);
  assert.equal(formula.value,"old formula");assert.equal(inputs.value,'{"old":1}');
  allowOpen=false;await open.fire("click");assert.equal(restored.length,0);
  allowOpen=true;await open.fire("click");assert.equal(restored.length,1);
  assert.equal(restored[0].formula,source);assert.equal(restored[0].inputs,sample);
  assert.equal(requests.length,1,"opening cannot execute");
  for(const bad of [
    {...item(),source_sha256:"0".repeat(64)}, {...item(),inputs_sha256:"0".repeat(64)}, {...item(),outputs_sha256:"0".repeat(64)},
    {...item(),extra:"surprise"},{...item(),schema:2},{...item(),profile:"other"},
    {...item(),trace:{scope:"top_level",steps:[trace.steps[0],trace.steps[0]]}},
    {...item(),trace:{scope:"top_level",steps:[{...trace.steps[0],state:"running"}]}},
    {...item(),inputs_json:'{"x":9223372036854775808}',inputs_sha256:sha('{"x":9223372036854775808}')},
    {...item(),inputs_json:'{"x":1,"x":2}',inputs_sha256:sha('{"x":1,"x":2}')},
    {...item(),outputs_json:'{"n":1.0}',outputs_sha256:sha('{"n":1.0}')},
    {...item(),source:"x".repeat(256*1024+1),source_sha256:sha("x".repeat(256*1024+1))}
  ]) {const n=requests.length;await review(JSON.stringify(bad));assert(open.disabled);assert.equal(requests.length,n);}
  for(const raw of [JSON.stringify(item())+"\n",JSON.stringify(item()).replace('"schema":1','"schema":1,"schema":1'),"{"+" ".repeat(1024*1024)+"}"]){
    const n=requests.length;await review(raw);assert(open.disabled);assert.equal(requests.length,n);
  }
  for(const r of [{...reply(),hash:"0".repeat(64)},{...reply(),outputs:outputs},{...reply(),trace},{...reply(),graph:{steps:[{id:"a",output:"object",dependencies:[]},{id:"b",output:"int64",dependencies:[]}]}}]) {
    response=r;await review();assert(open.disabled);assert.equal(dataEl.textContent,"");
  }
  response=reply();redirected=true;await review();assert(open.disabled);redirected=false;
  url="http://example.invalid/api/preview";await review();assert(open.disabled);url="http://127.0.0.1:8000/api/preview";
  // Stale editor after verified review, changed chooser, delayed response/cancel.
  await review();assert(!open.disabled);ctx.revision++;await open.fire("click");assert.equal(restored.length,1);assert(open.disabled);
  await review();assert(!open.disabled);await pick(JSON.stringify(item()));assert(open.disabled);assert.equal(dataEl.textContent,"");
  let release;wait=new Promise(resolve=>release=resolve);await pick(JSON.stringify(item()));
  const beforePending=requests.length,pending=verify.fire("click");
  for(let i=0;i<100 && requests.length===beforePending;i++)await new Promise(resolve=>setTimeout(resolve,2));
  assert.equal(requests.length,beforePending+1,"fetch must actually be in flight");
  const delayedSignal=requests.at(-1).options.signal;
  await cancel.fire("click");assert(delayedSignal.aborted);release();await pending;wait=null;assert(open.disabled);assert.equal(dataEl.textContent,"");
  // A late checksum with a changed editor cannot even submit a compile request.
  let releaseDigest;const digestWait=new Promise(resolve=>releaseDigest=resolve);
  ctx.crypto={subtle:{async digest(...args){await digestWait;return webcrypto.subtle.digest(...args);}}};
  await pick(JSON.stringify(item()));const n=requests.length,hashPending=verify.fire("click");
  ctx.revision++;formula.value+=" ";await formula.fire("input");
  releaseDigest();await hashPending;ctx.crypto=webcrypto;assert.equal(requests.length,n);assert(open.disabled);
  await review();assert(!open.disabled);ctx.location.hash="#compose";await win.fire("hashchange");assert(open.disabled);assert.equal(dataEl.textContent,"");
  assert.equal(restored.length,1);console.log("Studio evidence import: explicit read, exact UTF-8+Min/Max raw strings and pins; source-only compile, strict profile/trace/plan, explicit restore, no run, stale/cancel/route refusal.");
}
main().catch(error=>{console.error(error);process.exitCode=1});
