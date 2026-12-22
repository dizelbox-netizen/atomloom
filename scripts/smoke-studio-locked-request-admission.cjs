"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs"),vm=require("node:vm"),path=require("node:path");
const d=__dirname, js=fs.readFileSync(process.argv[2]??path.join(d,"../studio/assets/studio.js"),"utf8");
const a=js.indexOf("const lockedAPISamplePanel"), b=js.indexOf("function clearLockedAPI()",a);
assert(a>=0&&b>a);
const utfA=js.indexOf("async function exactReplayUTF8"),utfB=js.indexOf("function hubReviewKey",utfA);
const map=new Map(), el=id=>{
 if(!map.has(id))map.set(id,{handlers:{},files:[],textContent:"",hidden:true, disabled:true, attrs:new Map(),
 addEventListener(k,f){this.handlers[k]=f},setAttribute(k,v){this.attrs.set(k,v)},removeAttribute(k){this.attrs.delete(k)},
 reset(){el("studio-locked-api-sample").files=[];}});
 return map.get(id);
};
const location={href:"http://127.0.0.1:7071/#compose"};
const manifestBytes='{"formula":"CANARY-source"}\r\n', lockBytes='{"hash":"CANARY-lock"}\n';
const sampleBytes='{\r\n "quantity":9223372036854775807, "text":"Привет 🧪 CANARY-sample"\r\n}\n';
const stats={reads:0, calls:[]};
const deferred=()=>{let resolve;const promise=new Promise(r=>{resolve=r});return {promise,resolve};};
const fromBytes=(bytes,gate)=>{
 const b=typeof bytes==="string"?new TextEncoder().encode(bytes):bytes;
 return {size:b.byteLength, arrayBuffer:async()=>{stats.reads++;await gate?.promise;return b.buffer}};
};
const hash="2".repeat(64), pin="1".repeat(64), accepted={status:"admitted",method:"POST",path:"/review",plan_sha256:hash};
let replyFactory=()=>({ok:true,redirected:false,url:"http://127.0.0.1:7071/api/authoring",json:async()=>accepted});
const env=vm.createContext({el,location,galleryFields:(o,k)=>Object.keys(o).sort().join(",")===k,AbortController,TextDecoder,TextEncoder,Blob,URL,setTimeout,clearTimeout,
 PREVIEW_WAIT_MS:12000,REQUEST_LIMIT:1024*1024,
 fetch:async(url,options)=>{stats.calls.push({url,options});return replyFactory();},
});
vm.runInContext(js.slice(utfA,utfB)+js.slice(a,b)+";globalThis.arm=t=>{lockedAPISampleTicket=t;};globalThis.invalidate=()=>clearLockedAPISample(true);",env);
const field=el("studio-locked-api-sample"), form=el("studio-locked-api-sample-form"), button=el("studio-locked-api-sample-check"), status=el("studio-locked-api-sample-status");
const select=file=>{field.files=file?[file]:[];field.handlers.change();};
const submit=()=>form.handlers.submit({preventDefault(){}});
const tick=async()=>{for(let i=0;i<12;i++)await Promise.resolve();};
let active=true;
const ticket={manifestFile:fromBytes(manifestBytes),lockFile:fromBytes(lockBytes),pin,path:"/review",plan:hash,current:()=>active};
(async()=>{
 select(fromBytes(sampleBytes));assert(button.disabled);await submit();assert.equal(stats.reads,0);
 env.arm(ticket);select(fromBytes(sampleBytes));assert(!button.disabled);assert.equal(stats.reads,0);assert.equal(stats.calls.length,0);
 const flight=submit();await submit();await flight;
 assert.equal(stats.calls.length,1);assert.equal(stats.reads,3);assert.equal(status.textContent,"Вход принят. Метод не запускался.");
 const call=stats.calls[0];assert.equal(call.url,"/api/authoring");
 assert.deepEqual(JSON.parse(call.options.body),{action:"check_locked_app_request",manifest:manifestBytes,lock:lockBytes,
  lock_sha256:pin,method:"POST",path:"/review",expect_plan:hash,sample_json:sampleBytes});
 assert.equal(call.options.credentials,"same-origin");assert.equal(call.options.redirect,"error");
 // Browser never echoes server refusal details or extra/invalid success fields.
 for(const make of [
  ()=>({ok:false,json:async()=>{throw Error("CANARY error body should not be read")}}),
  ()=>({ok:true,redirected:true,url:"http://127.0.0.1:7071/api/authoring"}),
  ()=>({ok:true,redirected:false,url:"http://127.0.0.1:7071/review"}),
  ...[{...accepted,sample_json:"CANARY"},{...accepted,plan_sha256:pin},{...accepted,path:"/other"},{...accepted,method:"GET"},null]
    .map(data=>()=>({ok:true,redirected:false,url:"http://127.0.0.1:7071/api/authoring",json:async()=>data})),
 ]){
  replyFactory=make;await submit();assert.equal(status.textContent,"Вход не принят или проверка не завершилась. Метод не запускался.");
 }
 select(fromBytes(new Uint8Array([0xc0,0x80])));const c=stats.calls.length;await submit();assert.equal(stats.calls.length,c);assert.match(status.textContent,/UTF-8/);
 select({size:256*1024+1,arrayBuffer:()=>{throw Error("oversized read")}});await submit();assert.equal(stats.calls.length,c);
 const bytes="\r".repeat(220000);env.arm({...ticket,manifestFile:fromBytes(bytes),lockFile:fromBytes(bytes)});select(fromBytes(bytes));await submit();assert.equal(stats.calls.length,c);assert.match(status.textContent,/1 МиБ/);
 // A later sample selection aborts the pending File read and starts nothing itself.
 env.arm(ticket);const pendingRead=deferred();select(fromBytes(sampleBytes,pendingRead));const first=submit();await tick();
 select(fromBytes('{"new":true}'));assert.equal(status.textContent,"");assert.equal(form.attrs.has("aria-busy"),false);
 pendingRead.resolve();await first;assert.equal(stats.calls.length,c);
 // A newer inspection interrupts both response transfer and a later receipt decode.
 for(const stage of ["fetch","decode"]){
  const hold=deferred();const valid=()=>({ok:true,redirected:false,url:"http://127.0.0.1:7071/api/authoring",json:async()=>accepted});
  replyFactory=stage==="fetch"?async()=>{await hold.promise;return valid();}:()=>({...valid(),json:async()=>{await hold.promise;return accepted;}});
  select(fromBytes(sampleBytes));const prev=submit();await tick();const req=stats.calls.at(-1);
  env.invalidate();assert(req.options.signal.aborted);assert.equal(status.textContent,"");assert.equal(field.files.length,0);assert(button.disabled);
  env.arm({...ticket,plan:"3".repeat(64)});
  hold.resolve();await prev;assert.equal(status.textContent,"");assert.equal(form.attrs.has("aria-busy"),false);
 }
 active=false;select(fromBytes(sampleBytes));const previous=stats.calls.length;await submit();assert.equal(stats.calls.length,previous);
 assert(js.includes('function clearLockedAPI() {\n  clearLockedAPISample(true);'));
 assert(js.includes('if (method === "POST" && data.response_media_type === "application/json")'));
 assert(!js.slice(a,b).includes("console."));
 console.log("Studio locked request admission: exact explicit local POST, caps, redacted output, sample/inspection generation races, no path call.");
})().catch(e=>{console.error(e);process.exitCode=1;});
