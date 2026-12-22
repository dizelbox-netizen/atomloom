"use strict";
const fs=require("node:fs"),assert=require("node:assert/strict"),vm=require("node:vm");
const s=fs.readFileSync(process.argv[2],"utf8");
const slice=(a,b)=>s.slice(s.indexOf(a),s.indexOf(b,s.indexOf(a)+1));
const pure=slice("function stageInventorySample(","function stageCustomStringSample(");
const before=' { "sheet_name":"Bench", "worksheet_columns":[{"from":9223372036854775807,"label":"  } [ " }], "first_data_row":-9223372036854775808, "last_data_row":3, "ledger_csv":"old", "archive_base64":"book" } \n';
const contract={source:"flow",pin:"d217c163c0a57e9ec2248ca98d40ff6c140d5a0a098262a489f860ab3f1218ba",gallery:"xlsx-csv-reconcile",ports:["archive_base64","ledger_csv"],kinds:{archive_base64:"string",ledger_csv:"string"}};
const handler=slice('sampleTextApply.addEventListener("click"', 'sampleTextUndo.addEventListener("click"');
const zip=Uint8Array.from([80,75,3,4,65]), csv=new TextEncoder().encode("\ufeffsku,text\r\n01,  test  \r\n");
const response=[];
const flags={};
let click;
const raw=x=>x.buffer.slice(x.byteOffset,x.byteOffset+x.byteLength);
let env=vm.createContext({Blob,TextDecoder,TextEncoder,AbortController,Event,btoa,window:{setTimeout,clearTimeout},
  sampleTextApply:{addEventListener:(_,handler)=>click=handler},sampleTextPicker:{files:[]},
  sampleTextPort:{value:"archive_base64"},sampleTextStatus:{},sampleTextContract:contract,
  BUILTIN_EXAMPLES:new Map([[contract.gallery,{formula:"flow"}]]),formula:{value:"flow"},inputs:{value:before,dispatchEvent(){}},
  INPUT_LIMIT:512*1024,REQUEST_LIMIT:1024*1024,kirovMode:false,location:{hash:"#xlsx-csv-reconcile"},revision:1,orientedJPEGRouteEpoch:1,
  sampleTileFiles:[],sampleTextRequest:null,sampleTextHistory:null,localDocumentStaged:"",
  syncSampleText(){},sampleLedgerCSV:(_,p)=>p==="ledger_csv",worksheetZIPExample:()=>true,
  sampleDocumentFormat:()=>undefined,sampleGeoJSONName:()=>"",sampleININame:()=>"",
  fetch:async(...a)=>{response.push(a);throw Error("unexpected authoring");},
});
vm.runInContext(slice("const THREE_CSV_GALLERY","const SAMPLE_DOCUMENTS")+pure+slice("function sampleFileBase64(","// Bounded stock six-field profile")+
  slice("async function exactReplayUTF8(","function hubReviewKey")+handler,env);
const stage=env.stageInventorySample;
assert.equal(stage(before,"new","archive_base64"),before.replace('"book"','"new"'));
assert.equal(stage(before,"unmodified\r\n  x","ledger_csv"),before.replace('"old"',JSON.stringify("unmodified\r\n  x")));
assert.equal(stage(before.replace('"sheet_name"','"ledger_csv"'),"new","archive_base64"),null);
assert.equal(stage(before.replace(',"label"',',"from"'),"new","archive_base64"),null);
assert.equal(stage(before,"new","sheet_name"),null);
const apply=(data,port,forced)=>{
 env.sampleTextPort.value=port;
 env.sampleTextPicker.files=[{size:forced??data.byteLength,arrayBuffer:async()=>raw(data)}];
 return click();
};
(async()=>{
 await apply(zip,"archive_base64");
 assert.equal(env.inputs.value,before.replace('"book"','"UEsDBEE="'));
 await apply(csv,"ledger_csv");
 const csvText=new TextDecoder("utf-8",{ignoreBOM:true}).decode(csv);
 assert.equal(env.inputs.value,before.replace('"book"','"UEsDBEE="').replace('"old"',JSON.stringify(csvText)));
 const saved=env.inputs.value;
 for(const [bad,port,forced] of [[Uint8Array.from([0,0,0,0]),"archive_base64"],[Uint8Array.from([192,128]),"ledger_csv"],
     [zip,"archive_base64",192*1024+1],[csv,"ledger_csv",256*1024+1]]){
   await apply(bad,port,forced);assert.equal(env.inputs.value,saved);
 }
 let unblock;env.sampleTextPort.value="ledger_csv";
 env.sampleTextPicker.files=[{size:csv.byteLength,arrayBuffer:()=>new Promise(r=>unblock=r)}];
 const stale=click();env.location.hash="#editor";env.orientedJPEGRouteEpoch++;env.location.hash="#xlsx-csv-reconcile";env.orientedJPEGRouteEpoch++;
 unblock(raw(csv));await stale;assert.equal(env.inputs.value,saved);
 assert.deepEqual(response,[]);
 assert(handler.includes("if (inventory || threeCSV) {")&&handler.includes('sample_load_text')&&handler.includes('stageDocumentSample'));
 console.log("Inventory local apply: exact XLSX/UTF8, signed lexemes, two distinct ports, malformed/limits/stale refused, zero authoring requests.");
})().catch(e=>{console.error(e);process.exitCode=1;});
