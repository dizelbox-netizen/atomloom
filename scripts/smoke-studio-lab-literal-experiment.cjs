"use strict";
const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict"),crypto=require("node:crypto"),path=require("node:path");
const all=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const part=(a,b)=>all.slice(all.indexOf(a),all.indexOf(b));
const code=part("// Three explicit Lab evidence stages","// Resume an independently pinned exact-match experiment");
const helpers=part("async function exactReplayUTF8","function hubReviewKey")+part("async function servicePackSHA","function servicePackContract")+part("async function readGalleryReply","const MANAGED_GALLERY_FORMS");
const nodes=new Map(),hooks={},root="lab-literal-experiment-";
function element(id){
 if(!nodes.has(id)){
  const x={open:true,hidden:true,disabled:false,files:[],selectedOptions:[],children:[],listeners:{},textContent:"",
   addEventListener(k,f){this.listeners[k]=f},replaceChildren(...args){this.children=args},append(...args){this.children.push(...args)}};
  let value="";Object.defineProperty(x,"value",{get(){return value},set(v){value=v;if(v===""&&["spec","validation","holdout"].includes(id.slice(root.length)))x.files=[]}});
  nodes.set(id,x);
 }
 return nodes.get(id);
}
const l=name=>element(root+name),sha=s=>crypto.createHash("sha256").update(s).digest("hex");
const goal='{"literal":9223372036854775807}',validation='{"cases":"validation"}\r\n',holdout='{"cases":9223372036854775807}\r\n';
const spec=JSON.stringify({min_correct:2,validation_sha256:sha(validation),holdout_sha256:sha(holdout)});
const artifact='{"exact":9223372036854775807}';
const candidates=[{id:"candidate3",formula_sha256:"a".repeat(64),plan_sha256:"b".repeat(64),operations:["object.get_string@1.0.0","integer.parse_decimal@1.0.0"]},
 {id:"candidate4",formula_sha256:"c".repeat(64),plan_sha256:"d".repeat(64),operations:["object.get_string@1.0.0","integer.parse_decimal@1.0.0"]}];
const owner={view:{goal,pin:sha(goal),profile:"chain"},report:{candidates}};
let mode,reads=[],calls=[],downloads=[];
const ctx=vm.createContext({el:element,Blob,TextEncoder,TextDecoder,AbortController,URL,btoa,atob,
 literalChainReady:owner,literalChainCurrent:()=>true,location:{href:"http://127.0.0.1:7071/#compose"},REQUEST_LIMIT:1024*1024,
 document:{createElement:()=>({children:[],textContent:"",append(...x){this.children.push(...x)}})},
 MutationObserver:class{constructor(f){hooks.close=f}observe(){}},window:{setTimeout,clearTimeout},
 crypto:crypto.webcrypto,galleryFields:(v,k)=>v&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 isReceiptPin:s=>typeof s==="string"&&/^[0-9a-f]{64}$/.test(s),downloadBinaryPreview:(...a)=>downloads.push(a),
 fetch(url,opts){calls.push({url,opts});return mode()}
});
vm.runInContext(helpers+code,ctx);
const begin=vm.runInContext("beginLabLiteralExperiment",ctx),clear=vm.runInContext("clearLabLiteralExperiment",ctx);
const file=(name,text,hold=null)=>{const bytes=new TextEncoder().encode(text);return {size:bytes.length,async arrayBuffer(){reads.push(name);if(hold)await hold.promise;return bytes.buffer}}};
const score=(c,correct,cases)=>({id:c.id,sha256:c.formula_sha256,plan_sha256:c.plan_sha256,correct,wrong:cases-correct,failed:0});
const tie={schema:1,goal_sha256:sha(goal),spec_sha256:sha(spec),selection:{status:"ambiguous",cases:2,scores:candidates.map(c=>score(c,2,2))}};
const selected={schema:1,goal_sha256:sha(goal),spec_sha256:sha(spec),selection:{status:"selected",cases:4,winner:"candidate4",scores:[score(candidates[0],2,4),score(candidates[1],4,4)]},artifact_sha256:sha(artifact),artifact_base64:Buffer.from(artifact).toString("base64")};
const frozen={schema:1,status:"frozen_experiment",artifact_sha256:sha(artifact),winner:"candidate4",plan_sha256:candidates[1].plan_sha256,holdout_sha256:sha(holdout)};
const evaluated={schema:1,evaluation:{status:"passed",winner:"candidate4",plan_sha256:frozen.plan_sha256,artifact_sha256:frozen.artifact_sha256,holdout_sha256:frozen.holdout_sha256,cases:2,correct:2,wrong:0,failed:0}};
const response=(v,s=200)=>({ok:s===200,status:s,url:"http://127.0.0.1:7071/api/authoring",body:new Response(JSON.stringify(v)).body});
const submit=name=>l(name+"-form").listeners.submit({preventDefault(){}});
const tick=()=>new Promise(r=>setTimeout(r,5));
const defer=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {resolve,promise}};
function setup(){
 reads=[];begin(owner);l("panel").open=true;l("candidates").selectedOptions=candidates.map(c=>({value:c.id}));
 l("spec").files=[file("spec",spec)];l("spec-pin").value=sha(spec);l("validation").files=[file("validation",validation)];
}
async function select(){mode=()=>Promise.resolve(response(selected));await submit("select");assert(!l("freeze-form").hidden);}
async function freeze(){l("artifact-pin").value=sha(artifact);mode=()=>Promise.resolve(response(frozen));await submit("freeze");assert(!l("verify-form").hidden&&!l("holdout").disabled);}
(async()=>{
 setup();assert.deepEqual(reads,[]);assert.equal(calls.length,0);assert(l("holdout").disabled);
 l("holdout").files=[file("holdout",holdout)];await submit("verify");assert.deepEqual(reads,[]);assert.equal(calls.length,0);
 mode=()=>Promise.resolve(response(tie));await submit("select");assert.deepEqual(reads,["spec","validation"]);
 assert(!l("selection").hidden&&l("freeze-form").hidden&&l("holdout").disabled);await submit("freeze");await submit("verify");assert.equal(calls.length,1);
 assert(!Object.hasOwn(JSON.parse(calls[0].opts.body),"holdout_base64"));
 setup();await select();assert(l("holdout").disabled);assert.deepEqual(reads,["spec","validation"]);
 assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{action:"lab_literal_experiment_select",goal_base64:Buffer.from(goal).toString("base64"),expected_goal:sha(goal),
  candidates:candidates.map(({id,formula_sha256,plan_sha256})=>({id,formula_sha256,plan_sha256})),
  spec_base64:Buffer.from(spec).toString("base64"),expected_spec:sha(spec),validation_base64:Buffer.from(validation).toString("base64")});
 assert.equal(downloads.length,0);l("download").listeners.click();assert.equal(Buffer.from(downloads[0][0]).toString(),artifact);
 l("artifact-pin").value="0".repeat(64);let n=calls.length;await submit("freeze");assert.equal(calls.length,n);assert(l("holdout").disabled);
 await freeze();assert.deepEqual(reads,["spec","validation"]);assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{action:"lab_literal_experiment_freeze",artifact_base64:selected.artifact_base64,expected_artifact:sha(artifact)});
 l("holdout").files=[file("wrong",holdout+" ")];n=calls.length;await submit("verify");assert.equal(calls.length,n);assert(l("evaluation").hidden);
 l("holdout").files=[file("holdout",holdout)];mode=()=>Promise.resolve(response(evaluated));await submit("verify");
 assert(!l("evaluation").hidden);assert.match(l("evaluation").textContent,/Совпало: 2/);
 assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{action:"lab_literal_experiment_verify",artifact_base64:selected.artifact_base64,expected_artifact:sha(artifact),expected_plan:frozen.plan_sha256,expected_holdout:frozen.holdout_sha256,holdout_base64:Buffer.from(holdout).toString("base64")});
 // Mismatched score receipts and wrong plan cannot reveal holdout.
 for(const mutate of [x=>x.selection.scores[0].correct=4,x=>x.artifact_sha256="0".repeat(64),x=>x.selection.scores[0].plan_sha256="0".repeat(64)]){
  setup();const x=JSON.parse(JSON.stringify(selected));mutate(x);mode=()=>Promise.resolve(response(x));await submit("select");assert(l("selection").hidden&&l("holdout").disabled);
 }
 setup();await select();l("artifact-pin").value=sha(artifact);mode=()=>Promise.resolve(response({...frozen,plan_sha256:"0".repeat(64)}));await submit("freeze");assert(l("holdout").disabled);
 setup();const gate=defer();l("spec").files=[file("spec",spec,gate)];n=calls.length;mode=()=>Promise.resolve(response(selected));const pending=submit("select");await tick();l("spec-pin").listeners.input();gate.resolve();await pending;assert.equal(calls.length,n);assert(l("selection").hidden);
 setup();await select();l("artifact-pin").value=sha(artifact);const late=defer();mode=()=>late.promise;const pre=submit("freeze");await tick();l("artifact-pin").listeners.input();late.resolve(response(frozen));await pre;assert(l("holdout").disabled);
 setup();await select();await freeze();const hp=defer();l("holdout").files=[file("holdout",holdout,hp)];n=calls.length;const vp=submit("verify");await tick();clear(true);hp.resolve();await vp;assert.equal(calls.length,n);assert(l("holdout").disabled&&l("evaluation").hidden);
 // Profile is explicit in the selection route, while Freeze/Verify
 // continue using exact selected artifact and common pinned identity.
 owner.view.profile="expression";setup();
 mode=()=>Promise.resolve(response(tie));await submit("select");
 assert.equal(JSON.parse(calls.at(-1).opts.body).action,"lab_literal_expression_experiment_select");
 assert(l("holdout").disabled&&l("freeze-form").hidden);
 setup();await select();assert.equal(JSON.parse(calls.at(-1).opts.body).action,"lab_literal_expression_experiment_select");
 await freeze();assert.equal(JSON.parse(calls.at(-1).opts.body).action,"lab_literal_experiment_freeze");
 l("holdout").files=[file("holdout",holdout)];mode=()=>Promise.resolve(response(evaluated));await submit("verify");
 assert.equal(JSON.parse(calls.at(-1).opts.body).action,"lab_literal_experiment_verify");assert(!l("evaluation").hidden);
 clear(true);assert(l("holdout").disabled&&l("evaluation").hidden&&!l("spec").files.length);
 owner.view.profile="grid";owner.view.grid={base:"exact base",bpin:sha("exact base"),raw:goal};setup();
 mode=()=>Promise.resolve(response({...tie,base_sha256:owner.view.grid.bpin}));await submit("select");
 let gridBody=JSON.parse(calls.at(-1).opts.body);assert.equal(gridBody.action,"lab_int_grid_experiment_select");
 assert.equal(gridBody.expected_base,owner.view.grid.bpin);assert.equal(gridBody.expected_request,sha(goal));assert(!Object.hasOwn(gridBody,"goal_base64"));
 assert(l("holdout").disabled&&l("freeze-form").hidden);
 setup();mode=()=>Promise.resolve(response({...selected,base_sha256:owner.view.grid.bpin}));await submit("select");
 assert(!l("freeze-form").hidden);await freeze();l("holdout").files=[file("holdout",holdout)];
 mode=()=>Promise.resolve(response(evaluated));await submit("verify");assert(!l("evaluation").hidden);
 clear(true);assert(l("holdout").disabled&&l("evaluation").hidden);
 console.log("PASS explicit three-stage exact Lab evidence: tie abstains; no holdout read/chooser before freeze; pinned bytes/counts; forged and stale file/response refused");
})().catch(e=>{console.error(e);process.exitCode=1});
