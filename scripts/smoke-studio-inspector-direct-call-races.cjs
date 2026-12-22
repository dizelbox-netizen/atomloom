"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs");
const vm=require("node:vm");
const s=fs.readFileSync(process.argv[2],"utf8");
const pick=(from,to)=>{const a=s.indexOf(from),b=s.indexOf(to,a+from.length);assert(a>=0&&b>a);return s.slice(a,b);};
const initial=pick('  const previewModeTicket = requested === "inspect" ? {','\n  const ');
const binder=pick('function currentInspectedPin','function showInspectedPin')+
 pick('function bindInspectedDirectCalls','function appendInspectedDirectCall');
const actions=pick("async function visualRequest(","\nfunction visualArgumentRewire"); // Function declaration followed by harmless declarations; narrowed below.
const full=actions.slice(0,actions.indexOf("\n}\n")+3);
const back=pick('visualCallBack.addEventListener("click"', 'let clearDefinitionDraft');
const realReceipt=pick('        const sameInspectorResponse =','        if (sameInspectorResponse) {');
const delay=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve};};
const editor=async()=>{
 let shown, listeners=[];
 let env;
 const pending=delay(), wire={hash:"123",graph:{steps:[]}};
 const path="http://127.0.0.1:7071/api/preview";
 const request={signal:{aborted:false}};
 env=vm.createContext({requested:"inspect",formula:{value:"same source"},inputs:{value:"private sample"},
  location:{hash:"#editor",href:path},previewModeEpoch:0,inspectedPinRouteEpoch:1,revision:9,kirovMode:false,URL,
  inspectedDirectCalls:()=>new Map([["left","definition"]]),controller:request,pending,
  showFormulaInspector:(_a,_b,_c,v)=>{shown=v;}});
 vm.runInContext(binder+
   ";globalThis.run=async(current)=>{"+initial+";const requestRevision=revision; const {response,data}=await pending.promise;"+realReceipt+"};",env);
 const run=env.run(request);
 return {run,pending,wire,env,path,shown:()=>shown};
};
const setupBack=()=>{
 const handlers={}, routes=[], rendered=[], hold=delay();
 const frame={source:"same source",profile:false,section:"",hash:"f".repeat(64),step:"right",role:"call",target:"local.example@1.0.0"};
 const env=vm.createContext({URL,location:{hash:"#compose"},formula:{value:"same source"},kirovMode:false,
  visualTicket:0,visualTransformEpoch:0,visualData:{section:frame.target},visualCallTrail:[frame],
  visualCallBack:{addEventListener:(k,f)=>handlers[k]=f},
  window:{addEventListener:(_k,f)=>routes.push(f)},
  el:()=>({textContent:""}),renderVisualBlocks:data=>rendered.push(data),focusVisualCall:()=>{},
  clearVisualCallTrail:()=>{env.visualCallTrail=[];},
  clearDefinitionDraft:()=>{},clearNamedDefinitionContract:()=>{},clearVisualSectionFlow:()=>{},
  fetch:async()=>({ok:true,json:()=>hold.promise}),describeError:()=>"",
 });
 vm.runInContext(full+back,env);
 return {env,hold,frame,rendered,handlers,routes};
};
(async()=>{
 for(const change of [false,true]){
  const q=await editor();
  if(change){q.env.location.hash="#elsewhere";q.env.inspectedPinRouteEpoch++;q.env.location.hash="#editor";q.env.inspectedPinRouteEpoch++;}
  q.pending.resolve({response:{redirected:false,url:q.path},data:q.wire});await q.run;
  assert.equal(!!q.shown(),!change,"late same-source Inspector should not arm after away/return");
 }
 for(const change of [false,true]){
  const q=setupBack();
  q.handlers.click();await Promise.resolve();
  if(change){
   q.env.location.hash="#editor";
   for(const f of q.routes)f({newURL:"http://127.0.0.1:7071/#editor"});
   q.env.location.hash="#compose";
   for(const f of q.routes)f({newURL:"http://127.0.0.1:7071/#compose"});
  }
  q.hold.resolve({section:"",hash:q.frame.hash});
  await new Promise(r=>setImmediate(r));assert.equal(q.rendered.length,change?0:1,"stale delayed Back must never render");
 }
 console.log("Actual delayed Inspector receipt and Back visual_describe handlers reject same-source away/return; undisturbed controls render.");
})().catch(e=>{console.error(e);process.exitCode=1;});
