"use strict";
const assert=require("node:assert/strict"), fs=require("node:fs"), vm=require("node:vm"), crypto=require("node:crypto"), path=require("node:path");
const all=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const part=(a,b)=>all.slice(all.indexOf(a),all.indexOf(b));
const code=part("// Compile-only typed Lab candidate browser","// Third profile:");
const helpers=part("async function servicePackSHA","function servicePackContract")+part("async function readGalleryReply","const MANAGED_GALLERY_FORMS");
const root="lab-literal-chain-", nodes=new Map(), hooks={};
function element(id) {
 if(!nodes.has(id))nodes.set(id,{value:"",open:false,hidden:true,disabled:false,listeners:{},children:[],textContent:"",attributes:{},
  addEventListener(k,v){this.listeners[k]=v},setAttribute(k,v){this.attributes[k]=v},removeAttribute(k){delete this.attributes[k]},
  replaceChildren(...args){this.children=args},append(...args){this.children.push(...args)}});
 return nodes.get(id);
}
const l=name=>element(root+name), formula=element("formula"), inputs=element("inputs");
const sha=s=>crypto.createHash("sha256").update(s).digest("hex");
const calls=[],opened=[];let mode,confirm=true,digestHold;
const context=vm.createContext({STARTER_KINDS:["string","int64","bool","object","array","records","money","null"],STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,syncGridProfile(){},clearLabLiteralExperiment(){},beginLabLiteralExperiment(){},el:element,Blob,TextEncoder,TextDecoder,AbortController,URL,formula,inputs,revision:0,
 importer:element("importer"),workspaceMessage:element("workspace-message"),location:{hash:"#compose",href:"http://127.0.0.1:7071/#compose"},
 crypto:{subtle:{digest(...args){return digestHold?digestHold.promise:crypto.webcrypto.subtle.digest(...args)}}},btoa,
 galleryFields:(v,k)=>v&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 isReceiptPin:s=>typeof s==="string"&&/^[0-9a-f]{64}$/.test(s),
 document:{createElement:()=>({value:"",textContent:""})},
 MutationObserver:class{constructor(f){hooks.close=f}observe(){}},
 window:{addEventListener(k,f){hooks[k]=f},setTimeout,clearTimeout},
 fetch(url,opts){calls.push({url,opts});return mode()},
 replaceWorkspaceEditors(next){opened.push(next);if(!confirm)return false;formula.value=next.formula;inputs.value=next.inputs;context.revision++;return true}
});
vm.runInContext(helpers+code,context);
const clear=vm.runInContext("clearLabLiteralChain",context);
const sample='{"schema":1,"input":"int64","output":"int64","literals":[{"kind":"int64","value":9223372036854775807},{"kind":"string","value":"สวัสดี"}]}\n';
const exact='{"inputs":{"value":"int64"},"steps":[{"with":{"value":{"value":9223372036854775807}}}]}';
const candidates=[{id:"candidate1",formula_json:exact,formula_sha256:sha(exact),plan_sha256:"b".repeat(64),operations:["integer.add@1.0.0"]},
 {id:"candidate2",formula_json:exact+" ",formula_sha256:sha(exact+" "),plan_sha256:"c".repeat(64),operations:["integer.add@1.0.0"]}];
const reply={schema:1,goal_sha256:sha(sample),report:{schema:1,catalog_sha256:"a".repeat(64),search_states:3,candidates}};
const response=(v=reply,status=200)=>({ok:status===200,status,url:"http://127.0.0.1:7071/api/authoring",body:new Response(JSON.stringify(v)).body});
const setup=()=>{clear();l("profile").value="chain";l("panel").open=true;element("compose-tools").open=true;context.location.hash="#compose";formula.value="previous";inputs.value='{"sample":1}';l("goal").value=sample;l("pin").value=sha(sample);confirm=true};
const run=()=>l("form").listeners.submit({preventDefault(){}});
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {resolve,promise}};
const tick=()=>new Promise(r=>setTimeout(r,5));
const ready=()=>!l("result").hidden;
(async()=>{
 setup();assert.equal(calls.length,0);assert.equal(opened.length,0);
 l("example").listeners.click();assert.equal(calls.length,0);assert.equal(l("pin").value,"");
 await l("hash").listeners.click();assert.equal(l("pin").value,sha(l("goal").value));assert.equal(calls.length,0);
 setup();l("pin").value="0".repeat(64);await run();assert.equal(calls.length,0);assert(!ready());assert.match(l("status").textContent,/не совпал/);
 setup();mode=()=>Promise.resolve(response());await run();assert(ready());assert.equal(calls.length,1);
 assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"lab_literal_chain_candidates",goal_base64:Buffer.from(sample).toString("base64"),expected_goal:sha(sample)});
 assert.equal(calls[0].url,"/api/authoring");assert.equal(calls[0].opts.redirect,"error");assert.equal(l("choice").value,"");
 assert(l("detail").hidden);assert.equal(opened.length,0);assert.equal(formula.value,"previous");
 l("open").listeners.click();assert.equal(opened.length,0);
 l("choice").value="candidate1";l("choice").listeners.change();assert.equal(l("source").value,exact);
 assert.equal(l("plan").textContent,candidates[0].plan_sha256);assert.equal(l("formula-pin").textContent,sha(exact));
 confirm=false;l("open").listeners.click();assert.equal(formula.value,"previous");assert(ready());
 confirm=true;l("open").listeners.click();assert.equal(formula.value,exact);assert.equal(inputs.value,"{}");assert(!ready());assert.equal(calls.length,1);
 assert.equal(opened.length,2);assert.equal(opened[1].formula,exact);assert.equal(opened[1].inputs,"{}");
 // Wrong receipt identity, duplicate plans, invalid shape, unsafe exact byte mismatch, over cap, bad operation.
 for (const mutate of [
  v=>v.goal_sha256="0".repeat(64),v=>v.report.winner="candidate1",v=>v.report.candidates[1].plan_sha256=v.report.candidates[0].plan_sha256,
  v=>v.report.candidates[0].formula_json+=" ",v=>v.report.candidates[0].operations=["integer.add"],v=>v.report.search_states=4097,
  v=>v.report.candidates[0].id="bad",v=>v.report.candidates[0].formula_json="\ud800",v=>v.report.candidates[0].formula_json="x".repeat(65536)
 ]) {
  setup();const v=JSON.parse(JSON.stringify(reply));mutate(v);mode=()=>Promise.resolve(response(v));await run();assert(!ready());
 }
 setup();mode=()=>Promise.resolve(response({error:{code:"limit"}},413));await run();assert(!ready());
 setup();mode=()=>Promise.resolve(response({...reply,report:{...reply.report,candidates:[],search_states:1}}));await run();assert(ready());assert(l("choice").disabled);
 for(const event of ["goal","pin","cancel","close","outer","navigation","workspace","late-read","digest"]) {
  setup();const hold=deferred(),before=calls.length;
  if(event==="digest"){digestHold=deferred();mode=()=>Promise.resolve(response());}
  else if(event==="late-read")mode=()=>Promise.resolve({...response(),body:{getReader:()=>({read:()=>hold.promise,cancel:async()=>{}})}});
  else mode=()=>hold.promise;
  const pending=run();
  for(let j=0;j<40&&calls.length===before&&event!=="digest";j++)await tick();
  if(event==="goal"){l("goal").value+=" ";l("goal").listeners.input();}
  if(event==="pin"){l("pin").value="2".repeat(64);l("pin").listeners.input();}
  if(event==="cancel")l("cancel").listeners.click();
  if(event==="close")hooks.close([{oldValue:""}]);
  if(event==="outer"){element("compose-tools").open=false;hooks.close([{oldValue:""}]);}
  if(event==="navigation"){context.location.hash="#editor";hooks.hashchange();}
  if(event==="workspace"){formula.value="another";context.revision++;clear();}
  if(event==="late-read"){l("goal").value+=" ";l("goal").listeners.input();hold.resolve({done:true});}
  if(event==="digest"){l("goal").value+=" ";l("goal").listeners.input();digestHold.resolve(new Uint8Array(32));digestHold=null;}
  if(event!=="late-read"&&event!=="digest")hold.resolve(response());
  await pending;assert(!ready(),event);assert(l("source").value==="");
  if(event==="digest")assert.equal(calls.length,before);
 }
 setup();digestHold=deferred();const hashPending=l("hash").listeners.click();l("pin").value="f".repeat(64);l("pin").listeners.input();digestHold.resolve(new Uint8Array(32));digestHold=null;await hashPending;assert.equal(l("pin").value,"f".repeat(64));
 // Two-name profile: no raw goal rewriting. Use pinned exact source including
 // signed literal and Unicode, then prove that profile changes retire delayed results
 // and any previous pins. Empty expression reports may legitimately have zero states.
 setup();const oldGoal=l("goal").value;
 l("profile").value="expression";l("profile").listeners.change();
 assert.equal(l("goal").value,oldGoal);assert.equal(l("pin").value,"");assert(!ready());
 l("example").listeners.click();assert.deepEqual(JSON.parse(l("goal").value).inputs,{record:"object",baseline:"string"});
 const expGoal='{"schema":1,"inputs":{"record":"object","baseline":"string"},"output":"int64","literals":[{"kind":"int64","value":9223372036854775807},{"kind":"string","value":"😀"}]}';
 l("goal").value=expGoal;l("pin").value=sha(expGoal);
 const expSource='{"inputs":{"record":"object","baseline":"string"},"steps":[{"with":{"field":{"value":9223372036854775807}}}]}';
 const expReply={schema:1,goal_sha256:sha(expGoal),report:{schema:1,catalog_sha256:"a".repeat(64),search_states:3,
  candidates:[{id:"candidate1",formula_json:expSource,formula_sha256:sha(expSource),plan_sha256:"b".repeat(64),operations:["object.get_string@1.0.0","time.delta@1.0.0"]}]}};
 mode=()=>Promise.resolve(response(expReply));await run();assert(ready());
 assert.match(l("types").textContent,/baseline: string, record: object → result: int64/);
 assert.deepEqual(JSON.parse(calls.at(-1).opts.body),{action:"lab_literal_expression_candidates",goal_base64:Buffer.from(expGoal).toString("base64"),expected_goal:sha(expGoal)});
 l("choice").value="candidate1";l("choice").listeners.change();assert.equal(l("source").value,expSource);
 const invalid=JSON.parse(JSON.stringify(expReply));invalid.report.candidates[0].formula_json=expSource.replace('"baseline":"string"','"baseline":"int64"');
 invalid.report.candidates[0].formula_sha256=sha(invalid.report.candidates[0].formula_json);
 mode=()=>Promise.resolve(response(invalid));await run();assert(!ready());
 mode=()=>Promise.resolve(response({...expReply,report:{...expReply.report,candidates:[],search_states:0}}));await run();assert(ready());assert(l("choice").disabled);
 const lateProfile=deferred(),beforeProfile=calls.length;mode=()=>lateProfile.promise;const profilePending=run();
 for(let j=0;j<40&&calls.length===beforeProfile;j++)await tick();
 l("profile").value="chain";l("profile").listeners.change();lateProfile.resolve(response(expReply));await profilePending;
 assert(!ready()&&l("pin").value==="");
 console.log("PASS pinned compile-only Studio Lab UI; exact signed literal, confirmation/no run, refusals, stale request/digest/stream races");
})().catch(e=>{console.error(e);process.exitCode=1});
