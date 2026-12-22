const fs=require("node:fs"), vm=require("node:vm"), assert=require("node:assert/strict");
const src=fs.readFileSync(process.argv[2],"utf8");
const field=()=>({value:"",textContent:"",listeners:{},addEventListener(k,fn){this.listeners[k]=fn;}});
const fields={}, window=field(), formula=field(), inputs=field(), location={hash:"#compose"};
let calls=0, provider;
const context={window,formula,inputs,location,Blob,AbortController,setTimeout,clearTimeout,kirovMode:false,localDocumentStaged:"",
 el:id=>fields[id]??=field(),isReceiptPin:s=>/^[a-f0-9]{64}$/.test(s),REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:200,
 galleryFields:(v,k)=>v && !Array.isArray(v)&&Object.keys(v).sort().join(",")===k,
 fetch:async(path,opts)=>{assert.equal(path,"/api/authoring");assert.equal(opts.method,"POST");calls++;return provider(JSON.parse(opts.body),opts);}};
vm.createContext(context);
vm.runInContext(src.slice(src.indexOf("let checkpointPreflightRequest = null;"),
 src.indexOf("const checkpointEl")).split("\n")[0]+"\n"+
 src.match(/^const checkpointEl = .*$/m)[0]+"\n"+
 src.slice(src.indexOf("const checkpointForm ="),src.indexOf("function clearSchedulePreview")),context);
const get=(name)=>fields["checkpoint-preflight"+(name?"-"+name:"")];
get().open=true;formula.value="exact source";inputs.value='{"n":9223372036854775807,"text":"not-reflected"}';
get("pin").value="a".repeat(64);
for(const [n,x] of Object.entries({steps:1000,bytes:65536,retries:2,timeout_ms:2000,workers:1})) get(n).value=String(x);
const submit=()=>get("form").listeners.submit({preventDefault(){}});
const response=(body)=>({ok:true,json:async()=>({plan_sha256:body.expected_plan,total_steps:1,limits:body.limits})});
(async()=>{
 provider=(body)=>{assert.equal(body.action,"check_pure_checkpoint_start");assert.equal(body.inputs,inputs.value);assert.equal(body.formula,formula.value);return response(body);};
 await submit();assert.equal(calls,1);assert.match(get("status").textContent,/пройдена.*верхнего уровня: 1/);
 assert.doesNotMatch(get("status").textContent,/not-reflected|922337203|exact source/);
 vm.runInContext("clearCheckpointPreflight()",context);assert.equal(get("status").textContent,"");
 for(const invalidate of [()=>{get("workers").value="2";get("workers").listeners.input();},
  ()=>{formula.value+="x";vm.runInContext("clearCheckpointPreflight()",context);},
  ()=>{get().open=false;get().listeners.toggle();},
  ()=>{location.hash="#editor";window.listeners.hashchange();}]){
  location.hash="#compose";get().open=true;let done;
  provider=(body)=>new Promise(resolve=>done=()=>resolve(response(body)));
  const p=submit();await new Promise(setImmediate);invalidate();done();await p;
  assert.equal(get("status").textContent,"");
 }
 context.localDocumentStaged="document"; location.hash="#compose";get().open=true;
 await submit();assert.equal(calls,5);
 assert.match(get("status").textContent,/учебный JSON/);
 console.log("PASS exact signed int64 request string, one authoring call, only counts, no staged documents, edit/close/route late responses ignored");
})().catch(e=>{console.error(e);process.exitCode=1;});
