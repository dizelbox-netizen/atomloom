"use strict";
const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict"),crypto=require("node:crypto"),path=require("node:path");
const all=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const part=(a,b)=>{const x=all.indexOf(a),y=all.indexOf(b,x+1);assert(x>=0&&y>x);return all.slice(x,y)};
const code=part("// Resume an independently pinned exact-match experiment","// Unlike replaying a candidate");
const helpers=part("async function exactReplayUTF8","function hubReviewKey")+part("async function servicePackSHA","function servicePackContract")+part("async function readGalleryReply","const MANAGED_GALLERY_FORMS")+part("function literalExpFile(","function literalExpDecodeB64")+part("function literalExpCounts(","async function literalExpSelectionReply");
const markup=fs.readFileSync(path.join(__dirname,"../studio/assets/index.html"),"utf8");
const nodes=new Map(),hooks={},root="lab-resume-";
function el(id){
 if(!nodes.has(id)){
  assert(markup.includes('id="'+id+'"'),id);
  const n={open:true,hidden:id===root+"ready"||id===root+"evaluation",disabled:[root+"holdout",root+"verify"].includes(id),files:[],listeners:{},textContent:"",
   addEventListener(k,f){this.listeners[k]=f}};
  let value="";Object.defineProperty(n,"value",{get:()=>value,set(v){value=v;if(v===""&&[root+"artifact",root+"holdout"].includes(id))n.files=[]}});
  nodes.set(id,n);
 }
 return nodes.get(id);
}
const l=n=>el(root+n),sha=s=>crypto.createHash("sha256").update(s).digest("hex");
const holdout='{"cases":[{"tick":-9223372036854775808},{"tick":9223372036854775807}]}\r\n';
const artifact='{"schema":1,"type":"formula_experiment","spec":{"holdout_sha256":"'+sha(holdout)+'"},"selection":{"status":"selected","winner":"candidate4","scores":[{"id":"candidate3","plan_sha256":"'+("a".repeat(64))+'"},{"id":"candidate4","plan_sha256":"'+("b".repeat(64))+'"}]},"winner_document":{"literal":9223372036854775807}}';
const id={schema:1,status:"frozen_experiment",artifact_sha256:sha(artifact),winner:"candidate4",plan_sha256:"b".repeat(64),holdout_sha256:sha(holdout)};
const ev={schema:1,evaluation:{status:"passed",artifact_sha256:id.artifact_sha256,winner:id.winner,plan_sha256:id.plan_sha256,holdout_sha256:id.holdout_sha256,cases:2,correct:2,wrong:0,failed:0}};
let calls=[],reads=[],mode,editor="unchanged editor",typedInputs="unchanged inputs";
const location={href:"http://127.0.0.1:7099/#compose",hash:"#compose"};
const ctx=vm.createContext({el,location,Blob,TextEncoder,TextDecoder,URL,AbortController,btoa,crypto:crypto.webcrypto,REQUEST_LIMIT:1024*1024,
 formula:{value:editor},inputs:{value:typedInputs},
 MutationObserver:class{constructor(f){hooks.close=f}observe(){}},window:{setTimeout,clearTimeout,addEventListener(k,f){hooks[k]=f}},
 galleryFields:(v,k)=>v&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 isReceiptPin:s=>typeof s==="string"&&/^[0-9a-f]{64}$/.test(s),
 fetch(url,opts){calls.push({url,opts});assert.equal(url,"/api/authoring");assert.equal(opts.redirect,"error");assert.equal(opts.credentials,"same-origin");return mode()}
});
vm.runInContext(helpers+code,ctx);
const resp=(x,status=200)=>({ok:status===200,status,url:"http://127.0.0.1:7099/api/authoring",body:new Response(JSON.stringify(x)).body});
const file=(name,text,gate=null)=>{const b=new TextEncoder().encode(text);return{size:b.length,async arrayBuffer(){reads.push(name);if(gate)await gate.promise;return b.buffer}}};
const submit=n=>l(n+"-form").listeners.submit({preventDefault(){}});
const tick=()=>new Promise(r=>setTimeout(r,7));
const defer=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {resolve,promise}};
const body=()=>JSON.parse(calls.at(-1).opts.body);
function setup(){
 l("cancel").listeners.click();l("panel").open=true;el("compose-tools").open=true;location.hash="#compose";
 l("artifact").files=[file("artifact",artifact)];l("pin").value=sha(artifact);reads=[];calls=[];
}
async function open(){mode=()=>Promise.resolve(resp(id));await submit("open");assert(!l("ready").hidden&&!l("holdout").disabled);}
(async()=>{
 setup();assert.deepEqual(calls,[]);assert.deepEqual(reads,[]);
 l("holdout").files=[file("holdout",holdout)];await submit("verify");assert.deepEqual(reads,[]);
 l("pin").value="0".repeat(64);await submit("open");assert.equal(calls.length,0);assert(l("holdout").disabled);
 setup();await open();assert.deepEqual(reads,["artifact"]);assert.deepEqual(body(),{action:"lab_literal_experiment_freeze",artifact_base64:Buffer.from(artifact).toString("base64"),expected_artifact:sha(artifact)});
 assert.equal(l("plan-pin").textContent,id.plan_sha256);assert.equal(l("holdout-pin").textContent,id.holdout_sha256);
 l("holdout").files=[file("wrong",holdout+" ")];await submit("verify");assert.equal(calls.length,1);assert(l("evaluation").hidden);
 l("holdout").files=[file("holdout",holdout)];mode=()=>Promise.resolve(resp(ev));await submit("verify");
 assert.equal(calls.length,2);assert(!l("evaluation").hidden);assert.match(l("evaluation").textContent,/Совпало: 2/);
 assert.deepEqual(body(),{action:"lab_literal_experiment_verify",artifact_base64:Buffer.from(artifact).toString("base64"),expected_artifact:sha(artifact),expected_plan:id.plan_sha256,expected_holdout:sha(holdout),holdout_base64:Buffer.from(holdout).toString("base64")});
 assert.equal(ctx.formula.value,editor);assert.equal(ctx.inputs.value,typedInputs);
 for(const bad of [{...id,plan_sha256:"f".repeat(64)},{...id,winner:"other"},{...id,holdout_sha256:"d".repeat(64)}]){
  setup();mode=()=>Promise.resolve(resp(bad));await submit("open");assert(l("holdout").disabled&&l("ready").hidden);
 }
 setup();mode=()=>Promise.resolve(resp({},422));await submit("open");assert(l("holdout").disabled);
 setup();let gate=defer();l("artifact").files=[file("slow",artifact,gate)];const slow=submit("open");await tick();l("pin").listeners.input();gate.resolve();await slow;assert.equal(calls.length,0);assert(l("holdout").disabled);
 setup();let late=defer();mode=()=>late.promise;const old=submit("open");await tick();l("artifact").listeners.change();assert(calls[0].opts.signal.aborted);late.resolve(resp(id));await old;assert(l("ready").hidden);
 setup();await open();gate=defer();l("holdout").files=[file("slow-holdout",holdout,gate)];let pending=submit("verify");await tick();hooks.hashchange();gate.resolve();await pending;assert.equal(calls.length,1);assert(l("ready").hidden&&l("evaluation").hidden);
 setup();await open();l("holdout").files=[file("holdout",holdout)];late=defer();mode=()=>late.promise;pending=submit("verify");await tick();l("cancel").listeners.click();assert(calls[1].opts.signal.aborted);late.resolve(resp(ev));await pending;assert(l("ready").hidden&&l("evaluation").hidden);
 setup();await open();l("holdout").files=[file("holdout",holdout)];mode=()=>Promise.resolve(resp({schema:1,evaluation:{...ev.evaluation,correct:1}}));await submit("verify");assert(l("evaluation").hidden);
 hooks.close([{oldValue:""}]);assert(l("ready").hidden&&l("holdout").disabled);
 console.log("Detached Lab resume: saved exact bytes, explicit preflight, separate pinned verification, int64/CRLF, stale/close/cancel and no editor mutation PASS");
})().catch(e=>{console.error(e);process.exitCode=1});
