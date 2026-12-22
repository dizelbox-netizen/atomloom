"use strict";
const fs=require("node:fs"),assert=require("node:assert/strict"),vm=require("node:vm");
const s=fs.readFileSync(process.argv[2],"utf8");
const slice=(a,b)=>s.slice(s.indexOf(a),s.indexOf(b,s.indexOf(a)+1));
const pure=slice("function stageInventorySample(","function stageCustomStringSample(");
const before=' { "columns": ["sku","price"], "schema": {"sku":"string","price":"int64"}, "key":"sku", "base_csv":"base", "left_csv":"left", "right_csv":"right" } \n';
const contract={source:"flow",pin:"4a69388c1f26e658151a37fb9e1a2f340f6df8b64c84c98122ccf9a9b126c99a",gallery:"three-csv-merge",ports:["base_csv","left_csv","right_csv"],kinds:{base_csv:"string",left_csv:"string",right_csv:"string"}};
const handler=slice('sampleTextApply.addEventListener("click"', 'sampleTextUndo.addEventListener("click"');
const zip=Uint8Array.from([80,75,3,4,65]), csv=new TextEncoder().encode("\ufeffsku,text\r\n01,  test  \r\n");
const response=[];
const timers=new Map();let timerSeq=0;
let click;
const raw=x=>x.buffer.slice(x.byteOffset,x.byteOffset+x.byteLength);
let env=vm.createContext({Blob,TextDecoder,TextEncoder,AbortController,Event,btoa,window:{setTimeout(f,ms){assert.equal(ms,9000);timers.set(++timerSeq,f);return timerSeq;},clearTimeout(id){timers.delete(id);}},
  sampleTextApply:{addEventListener:(_,handler)=>click=handler},sampleTextPicker:{files:[]},
  sampleTextPort:{value:"archive_base64"},sampleTextStatus:{},sampleTextContract:contract,
  BUILTIN_EXAMPLES:new Map([[contract.gallery,{formula:"flow"}]]),formula:{value:"flow"},inputs:{value:before,dispatchEvent(){}},
  INPUT_LIMIT:512*1024,REQUEST_LIMIT:1024*1024,kirovMode:false,location:{hash:"#xlsx-csv-reconcile"},revision:1,orientedJPEGRouteEpoch:1,
  sampleTileFiles:[],sampleTextRequest:null,sampleTextHistory:null,localDocumentStaged:"",
  syncSampleText(){},sampleLedgerCSV:(_,p)=>p==="ledger_csv",worksheetZIPExample:()=>false,
  sampleDocumentFormat:()=>undefined,sampleGeoJSONName:()=>"",sampleININame:()=>"",
  fetch:async(...a)=>{response.push(a);throw Error("unexpected authoring");},
});
vm.runInContext(slice("const THREE_CSV_GALLERY","const SAMPLE_DOCUMENTS")+pure+slice("function sampleFileBase64(","// Bounded stock six-field profile")+
  slice("async function exactReplayUTF8(","function hubReviewKey")+handler,env);
const stage=env.stageInventorySample;
assert.equal(stage(before,"new","base_csv",true),before.replace('"base"','"new"'));
assert.equal(stage(before.replace('"key"','"right_csv"'),"new","base_csv",true),null);
assert.equal(stage(before.replace('"price":"int64"','"price":"int64","price":"string"'),"new","base_csv",true),null);
assert.equal(stage(before,"new","schema",true),null);
const apply=(data,port,forced)=>{
 env.sampleTextPort.value=port;
 env.sampleTextPicker.files=[{size:forced??data.byteLength,arrayBuffer:async()=>raw(data)}];
 return click();
};
(async()=>{
 let expected=before;
 for(const [port,fragment,data] of [["base_csv","base",new TextEncoder().encode("sku,value\r\n001,1\r\n")],
 ["left_csv","left",new TextEncoder().encode("sku,value\n001,9223372036854775807\n")],
 ["right_csv","right",csv]]){
   await apply(data,port);
   expected=expected.replace(JSON.stringify(fragment),JSON.stringify(new TextDecoder("utf-8",{ignoreBOM:true}).decode(data)));
   assert.equal(env.inputs.value,expected);
 }
 const saved=env.inputs.value;
 await apply(Uint8Array.from([192,128]),"left_csv");assert.equal(env.inputs.value,saved);
 await apply(csv,"base_csv",256*1024+1);assert.equal(env.inputs.value,saved);
 env.sampleTextContract={...contract,pin:"wrong"};
 let readCount=0;env.sampleTextPort.value="base_csv";
 env.sampleTextPicker.files=[{size:csv.byteLength,arrayBuffer:async()=>{readCount++;return raw(csv);}}];
 await click();assert.equal(readCount,0);
 env.sampleTextContract=contract;
 let unblock;env.sampleTextPort.value="left_csv";
 env.sampleTextPicker.files=[{size:csv.byteLength,arrayBuffer:()=>new Promise(r=>unblock=r)}];
 const stale=click();env.location.hash="#editor";env.orientedJPEGRouteEpoch++;env.location.hash="#three-csv-merge";env.orientedJPEGRouteEpoch++;
 unblock(raw(csv));await stale;assert.equal(env.inputs.value,saved);
 let delayed;env.sampleTextPort.value="base_csv";
 env.sampleTextPicker.files=[{size:csv.byteLength,arrayBuffer:()=>new Promise(r=>delayed=r)}];
 const expired=click();
 const timeout=[...timers.values()].at(-1);assert.equal(typeof timeout,"function");timeout();
 assert.equal(env.sampleTextRequest,null);
 assert.match(env.sampleTextStatus.textContent,/слишком много времени/);
 assert.equal(env.inputs.value,saved);assert.deepEqual(response,[]);
 const newerBytes=new TextEncoder().encode("fresh newer sample\n");
 await apply(newerBytes,"right_csv");
 const newer=env.inputs.value;assert.notEqual(newer,saved);assert.equal(JSON.parse(newer).right_csv,"fresh newer sample\n");
 delayed(raw(csv));await expired;
 assert.equal(env.inputs.value,newer);assert.equal(env.sampleTextRequest,null);
 assert.deepEqual(response,[]);
 console.log("Three CSV files staged separately without authoring: exact BOM/CRLF and signed tokens, fixed ports, malformed/oversize/stale guard.");
})().catch(e=>{console.error(e);process.exitCode=1;});
