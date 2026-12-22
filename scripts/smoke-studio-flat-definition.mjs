import assert from "node:assert/strict";
import {createHash,webcrypto} from "node:crypto";
import {readFileSync} from "node:fs";
import vm from "node:vm";
const js = readFileSync(process.argv[2]??new URL("../studio/assets/studio.js",import.meta.url),"utf8");
const from=js.indexOf("let clearVisualDefinitionImport"),to=js.indexOf('window.addEventListener("hashchange", event => {',from);
assert(from>=0 && to>from);
function node(tag) {
  return {tag,value:"",files:[],children:[],hidden:false,open:true,isConnected:true,listeners:{},
    append(...children){this.children.push(...children);},
    addEventListener(type,fn){this.listeners[type]=fn;},
    setAttribute(){}};
}
const selector=node("select"), tools=node("details"), state=node("p");
const target="loom bundle 1;\nentry { loom 1; formula current; output n=1; }\n";
const child="loom 1;\nformula helper;\noutput n=9223372036854775807;\n";
const pin="a".repeat(64), childPin="b".repeat(64), calls=[], undos=[];
const data={section:"",sections:["","local.previous@1.0.0"],hash:pin};
const formula={value:target}, sample={value:'{"untouched":-9223372036854775808}'};
const home="http://127.0.0.1:9001", hash=t=>createHash("sha256").update(t).digest("hex");
let reads=0, hold, started, corrupt=false;
const context=vm.createContext({Blob,TextEncoder,URL,AbortController,window:{setTimeout,clearTimeout},crypto:webcrypto,
  document:{createElement:node},location:{href:home+"/#compose",hash:"#compose"},
  el:id=>id==="compose-tools"?tools:selector,formula,inputs:sample,status:state,
  visualTicket:1,visualData:data,visualTransformEpoch:1,revision:1,kirovMode:false,
  isReceiptPin:p=>typeof p==="string"&&/^[0-9a-f]{64}$/.test(p),
  isPortMap:p=>p&&typeof p==="object"&&!Array.isArray(p),
  galleryFields:(p,k)=>p&&Object.keys(p).sort().join(",")===k,
  FORMULA_LIMIT:256*1024,REQUEST_LIMIT:1024*1024,PREVIEW_WAIT_MS:1500,
  visualButton:(label,fn)=>({...node("button"),click:fn,textContent:label}),
  exactReplayUTF8:async f=>{reads++;return f.text;},
  readGalleryReply:async r=>r.data,
  fetch:async (path,init)=>{
    const req=JSON.parse(init.body); calls.push([path,req]); started?.();
    if(hold) await hold;
    const data=path==="/api/preview"?{hash:childPin,graph:{inputs:{},outputs:{n:"int64"},steps:[]}}:{
      bundle_sha256:req.expected_bundle,source_sha256:req.expected_source,entry_plan_sha256:req.expected_entry,
      definition_plan_sha256:req.expected_definition,operation:req.operation,
      formula:req.bundle+"\ndef "+req.operation+" {\n"+req.definition+"\n}\n"+(corrupt?"extra":""),
    };
    return {ok:true,url:home+path,data};
  },
  cancelAuthoring(){},cancelCurrent(){context.revision++;},resetSampleBuilder(){},clearReceiptInspection(){},
  rememberVisualEdit:before=>undos.push([before,formula.value]),
});
vm.runInContext(js.slice(from,to).replaceAll("() => void review()", "() => review()").replaceAll("() => void prepare()", "() => prepare()"),context);
const panel=context.visualDefinitionImport(data,target);
assert(panel);
const byID=id=>panel.children.find(n=>n.id==="visual-definition-import-"+id);
const file=byID("file"),key=byID("key"),check=byID("check"),prep=byID("prepare"),apply=byID("apply");
file.files=[{text:child}];file.listeners.change();
assert.equal(reads,0);assert.equal(calls.length,0);assert.equal(prep.disabled,true);
await check.click();
assert.equal(reads,1);assert.deepEqual(calls[0],["/api/preview",{formula:child,inputs:"",execute:false,contract:true}]);
assert.match(byID("review").textContent,/int64/);
key.value="local.previous@1.0.0";key.listeners.input();await prep.click();
assert.equal(calls.length,1);
key.value="local.new@2.0.0";key.listeners.input();
corrupt=true;await prep.click();apply.click();
assert.equal(formula.value,target);
corrupt=false;
let release;
hold=new Promise(r=>{release=r;});
const waiting=new Promise(r=>{started=r;});
const pending=prep.click();
await waiting;
context.visualTransformEpoch++;
release();await pending;apply.click();
assert.equal(formula.value,target);
context.visualTransformEpoch--;hold=null;started=null;
await prep.click();
assert.deepEqual(calls.at(-1),["/api/authoring",{action:"prepare_definition_import",bundle:target,definition:child,
  expected_bundle:hash(target),expected_entry:pin,expected_source:hash(child),expected_definition:childPin,operation:key.value}]);
assert.equal(formula.value,target);
apply.click();
assert.equal(formula.value,target+"\ndef "+key.value+" {\n"+child+"\n}\n");
assert.equal(sample.value,'{"untouched":-9223372036854775808}');
assert.deepEqual(undos,[[target,formula.value]]);
assert.equal(calls.length,4);
console.log("flat definition import: explicit compile review and preparation, exact append, no samples/run, stale reply and local Undo record");
