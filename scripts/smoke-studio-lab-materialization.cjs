"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),crypto=require("node:crypto");
const path=require("node:path");
if (!crypto.webcrypto?.subtle) {
 console.log("SKIP: Studio Lab materialization requires Web Crypto.");
 process.exit(0);
}
const all=fs.readFileSync(path.join(__dirname,"../studio/assets/studio.js"),"utf8");
const code=all.slice(all.indexOf("// Unlike replaying a candidate"),all.indexOf("const labPairForm"));
const reader=all.slice(all.indexOf("async function exactReplayUTF8"),all.indexOf("function hubReviewKey"));
const map=new Map(),hooks={},root="lab-materialization-";
const l=name=>element(root+name);
function element(id){
 if(!map.has(id)){
   const type=[root+"input",root+"cases"].includes(id)?"file":"text";
   const node={open:false,files:[],hidden:true,disabled:false,type,listeners:{},attributes:{},textContent:"",
    addEventListener(k,f){this.listeners[k]=f},setAttribute(k,v){this.attributes[k]=v},removeAttribute(k){delete this.attributes[k]},
    reset(){for(const k of ["input","cases","plan","input-pin","cases-pin"])l(k).value=""}};
   let val="";Object.defineProperty(node,"value",{get(){return val},set(v){val=v;if(type==="file"&&v==="")this.files=[]}});
   map.set(id,node);
 }
 return map.get(id);
}
const src='loom 1;\nformula synthetic;\n',sample='{"editor_sample_should_not_send":true}';
const inputs0='{"amount":9223372036854775807,"текст":"тест"}\r\n';
const cases0='[{"case_id":"учебный","input":{"amount":9223372036854775807},"expected":{"ok":true}}]\r\n';
const hash=s=>crypto.createHash('sha256').update(s).digest('hex');
const plan="a".repeat(64),calls=[],reads=[];
let requestMode,digestHold,fileHold;
const ctx=vm.createContext({el:element,Blob,TextEncoder,TextDecoder,AbortController,URL,formula:{value:src},inputs:{value:sample},
 revision:0,kirovMode:false,importer:element('importer'),location:{hash:"#compose",href:"http://127.0.0.1:7071/#compose"},
 crypto:{subtle:{digest(...a){return digestHold?digestHold.promise:crypto.webcrypto.subtle.digest(...a)}}},
 galleryFields:(v,k)=>v&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 isReceiptPin:v=>typeof v==="string"&&v.length===64&&/^[0-9a-f]+$/.test(v),FORMULA_LIMIT:256*1024,REQUEST_LIMIT:1024*1024,
 MutationObserver:class{constructor(f){hooks.close=f}observe(){}},
 window:{addEventListener(k,f){hooks[k]=f},setTimeout,clearTimeout},
 fetch(url,opts){calls.push({url,opts});return requestMode()}})
vm.runInContext(reader+code,ctx);
const panel=l("panel"),form=l("form"),result=l("result"),out=l("status");
const f=(which,raw)=>{const bytes=new TextEncoder().encode(raw);return {size:bytes.length,arrayBuffer:async()=>{
 reads.push(which);if(fileHold)await fileHold.promise; return bytes.buffer}}};
const setup=(a=inputs0,b=cases0)=>{panel.open=true;element("compose-tools").open=true;ctx.location.hash="#compose";ctx.formula.value=src;
 l("input").files=[f("input",a)];l("input").listeners.change();
 l("cases").files=[f("cases",b)];l("cases").listeners.change();
 l("plan").value=plan;l("plan").listeners.input();
 l("input-pin").value=hash(inputs0);l("input-pin").listeners.input();
 l("cases-pin").value=hash(cases0);l("cases-pin").listeners.input();};
const run=()=>form.listeners.submit({preventDefault(){}});
const reply={schema:1,status:"reproduced",case_count:3};
const response=(data=reply,status=200)=>({url:"http://127.0.0.1:7071/api/authoring",status,ok:status===200,text:async()=>JSON.stringify(data)});
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
const tick=()=>new Promise(r=>setTimeout(r,10));
(async()=>{
 setup();assert.equal(reads.length,0);assert.equal(calls.length,0);
 requestMode=()=>Promise.resolve(response());await run();assert.deepEqual(reads,["input","cases"]);
 assert.equal(calls.length,1);assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"lab_verify_case_materialization",
   formula:src,inputs:inputs0,cases:cases0,expected_plan:plan,expected_inputs:hash(inputs0),expected_cases:hash(cases0)});
 assert.equal(calls[0].url,"/api/authoring");assert.equal(calls[0].opts.referrerPolicy,"same-origin");
 assert.equal(result.hidden,false);assert.equal(result.textContent,"Воспроизведено тестов: 3.");
 assert.equal(l("input").files.length+l("cases").files.length,0);
 assert.equal(ctx.formula.value,src);assert.equal(ctx.inputs.value,sample);
 for(const [a,b,part] of [[inputs0+" ",cases0,"входных данных"],[inputs0,cases0+" ","ожидаемых тестов"]]){
   setup(a,b);await run();assert.equal(calls.length,1);assert.equal(result.hidden,true);assert.match(out.textContent,new RegExp(part));
 }
 setup();l("plan").value="not-sha";const before=reads.length;await run();assert.equal(reads.length,before);
 setup();l("input").files=[{size:262145,arrayBuffer:()=>{throw Error("read over cap")}}];await run();assert.equal(reads.length,before);
 for(const bad of [{...reply,case_count:0},{...reply,case_count:65},{...reply,case_count:"3"},{...reply,raw:"never display"},{...reply,status:"ok"}]){
  setup();requestMode=()=>Promise.resolve(response(bad));await run();assert.equal(result.hidden,true);
  assert(!out.textContent.includes("never display"));
 }
 setup();requestMode=()=>Promise.resolve(response({error:{code:"conflict"}},409));await run();
 assert.match(out.textContent,/не совпал/);assert.equal(result.hidden,true);
 const unstage=vm.runInContext("clearLabMaterialization",ctx);
 for(const event of ["files","digest","source-revision","sample","pin","route","panel","outer-panel","cancel","receipt-text"]){
   setup();const oldCalls=calls.length;
   if(event==="files")fileHold=deferred();
   if(event==="digest")digestHold=deferred();
   const held=deferred();
   requestMode=()=>event==="receipt-text"?Promise.resolve({...response(),text:()=>held.promise}):held.promise;
   const pending=run();
   if(!["files","digest"].includes(event)){
    for(let j=0;j<20&&calls.length===oldCalls;j++)await tick();
    assert.equal(calls.length,oldCalls+1);
   } else await tick();
   if(event==="files"){l("input").files=[f("later",inputs0)];l("input").listeners.change();fileHold.resolve();fileHold=null;}
   if(event==="digest"){l("input-pin").value=hash("different");l("input-pin").listeners.input();digestHold.resolve(new Uint8Array(32));digestHold=null;}
   if(event==="source-revision"){ctx.revision++;ctx.formula.value=src+"# edit";unstage();}
   if(event==="sample"){ctx.inputs.value=sample+" ";unstage();ctx.inputs.value=sample;}
   if(event==="pin"){l("plan").value="b".repeat(64);l("plan").listeners.input();}
   if(event==="route"){hooks.hashchange({newURL:"http://127.0.0.1:7071/#editor"});ctx.location.hash="#compose";}
   if(event==="panel")hooks.close([{oldValue:""}]);
   if(event==="outer-panel"){element("compose-tools").open=false;hooks.close([{oldValue:""}]);}
   if(event==="cancel")l("cancel").listeners.click();
   if(event==="receipt-text"){l("cases-pin").value="b".repeat(64);l("cases-pin").listeners.input();}
   held.resolve(event==="receipt-text"?JSON.stringify(reply):response());
   await pending;assert.equal(result.hidden,true,event);
   if(["files","digest"].includes(event))assert.equal(calls.length,oldCalls,event);
 }
 assert.equal(ctx.inputs.value,sample);
 console.log("Closed exact three-pin Lab request and count, zero auto-read or mismatched POST, held read/digest/HTTP cleared.");
})().catch(e=>{console.error(e);process.exitCode=1});
