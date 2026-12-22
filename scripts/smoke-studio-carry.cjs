"use strict";
const assert=require("node:assert/strict"), fs=require("node:fs"), vm=require("node:vm");
const crypto=require("node:crypto").webcrypto;
const source=fs.readFileSync(process.argv[2],"utf8");
const html=fs.readFileSync(process.argv[3],"utf8");
const pick=(name)=>source.slice(source.indexOf("const carryPanel ="),source.indexOf("const NEXT_STATE_PLAN"));
const eligibility=source.match(/const ordinaryCarry = ([\s\S]*?);/);
assert(eligibility, "real submit eligibility must be present");
const standard={requested:"preview",streaming:false,wantsCompletion:false,wantsPlainText:true,
  customOverlay:false,gpxOverlay:false,overlay:false,stagedJPEG:false,stagedSamePhoto:false,privateOverlay:false,wavOverlay:false,pngPairOverlay:false,
  genericCarrySpecialScope:()=>false};
const eligible=(options)=>vm.runInNewContext(eligibility[1],{...standard,...options});
assert.equal(eligible({}),true,"the standard Preview always requests the optional text output");
for(const options of [{requested:"inspect"},{wantsCompletion:true},{customOverlay:true},{stagedJPEG:true},{stagedSamePhoto:true},
  {privateOverlay:true},{genericCarrySpecialScope:()=>true}])
  assert.equal(eligible(options),false);
const elements=new Map();
function el(name){
  if(!elements.has(name)){
    elements.set(name,{handlers:{},children:[],value:"",hidden:false,open:false,disabled:false,textContent:"",
      addEventListener(k,f){this.handlers[k]=f},replaceChildren(...e){this.children=e;this.value=e[0]?.value??""},
      get options(){return this.children},get selectedOptions(){return this.children.filter(i=>i.value===this.value)},
      dispatchEvent(e){this.handlers[e.type]?.(e)}});
  }
  return elements.get(name);
}
const callbacks={}; let sent=[], held=null, replacement="", pending=false;
const url={hash:"#editor",href:"http://127.0.0.1:7071/#editor"};
const context=vm.createContext({
 el,crypto,URL,Blob,TextEncoder,AbortController,Event,MutationObserver:class{observe(){}},
 document:{createElement:()=>({value:"",disabled:false,textContent:""})},
 window:{addEventListener(k,f){(callbacks[k]??=[]).push(f)},setTimeout,clearTimeout},
 location:url,revision:0,formula:el("formula"),inputs:el("inputs"),status:el("status"),importer:el("importer"),
 kirovMode:false,localDocumentStaged:false,controller:null,INPUT_LIMIT:524288,REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:2000,
 exactVisualPin:s=>typeof s==="string"&&/^[0-9a-f]{64}$/.test(s),
 galleryFields:(v,keys)=>v&&Object.keys(v).sort().join(",")===keys,
 hubReviewDigest:async raw=>Buffer.from(await crypto.subtle.digest("SHA-256",raw)).toString("hex"),
 fetch:async (path,opts)=>{sent.push([path,JSON.parse(opts.body)]);
  const reply={ok:true,redirected:false,url:"http://127.0.0.1:7071/api/authoring",json:async()=>({hash:"a".repeat(64),inputs:replacement})};
  return pending?new Promise(resolve=>{held=()=>resolve(reply)}):reply;
 },
});
vm.runInContext(pick(),context);
const sample='{"prior":[{"n":-9223372036854775808}],"unrelated":9223372036854775807}';
const result='{"next":[{"n":9223372036854775807}],"other":{"redacted":"not displayed"}}';
replacement='{"prior":[{"n":9223372036854775807}],"unrelated":9223372036854775807}';
function arm(){
  context.formula.value="loom sample";context.inputs.value=sample;
  context.data={hash:"a".repeat(64),outputs:result,graph:{outputs:{next:"records",other:"object",n:"int64"},inputs:{prior:"records",unrelated:"int64"}}};
  vm.runInContext('armGenericCarry(data,{revision,epoch:carryRouteEpoch,source:formula.value,sample:inputs.value,route:location.hash})',context);
  assert.equal(el("studio-carry-apply").disabled,true);
  assert.deepEqual(el("studio-carry-output").children.map(e=>e.value),["","next"]);
  assert.deepEqual(el("studio-carry-input").children.map(e=>e.value),["","prior"]);
  el("studio-carry").open=true;
  el("studio-carry-output").value="next";
  el("studio-carry-output").handlers.change();
  assert.equal(el("studio-carry-apply").disabled,true);
  el("studio-carry-input").value="prior";
  el("studio-carry-input").handlers.change();
  assert.equal(el("studio-carry-kind").textContent,"Тип: records");
}
const click=()=>el("studio-carry-apply").handlers.click();
async function main(){
 for(const id of ["studio-carry","studio-carry-apply","studio-carry-output","studio-carry-input"]) assert(html.includes('id="'+id+'"'));
 assert(source.includes('const ordinaryCarry = requested === "preview"'));
 assert(source.includes('sample === inputs.value ?'));
 assert(source.includes('function clearResult() {\n  clearGenericCarry();'.replace("\\n","\n")));
 arm(); assert.equal(sent.length,0);
 await click(); assert.equal(sent.length,1);
 const [path,b]=sent[0];assert.equal(path,"/api/authoring");
 assert.equal(b.inputs,sample);assert.equal(b.result,result);
 assert.equal(context.inputs.value,replacement);
 assert.match(context.status.textContent,/Preview не запускался/);
 arm(); pending=true; const inFlight=click();
 while(!held) await new Promise(resolve=>setImmediate(resolve));
 url.hash="#compose"; for(const f of callbacks.hashchange) f();
 url.hash="#editor"; for(const f of callbacks.hashchange) f();
 held();await inFlight;
 assert.equal(context.inputs.value,sample);
 assert.equal(el("studio-carry").hidden,true);
 assert.equal(sent.length,2);
 console.log("Generic carry: explicit exact strings and typed choices, held reply cannot survive away-and-return");
}
main().catch(e=>{console.error(e);process.exitCode=1});
