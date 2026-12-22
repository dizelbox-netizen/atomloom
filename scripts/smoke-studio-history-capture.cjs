const assert=require("node:assert/strict"), vm=require("node:vm"), fs=require("node:fs");
const {createHash,webcrypto}=require("node:crypto");
const [asset,html,formulaPath,sourceWorkspace,capture]=process.argv.slice(2);
const body=fs.readFileSync(asset,"utf8"), markup=fs.readFileSync(html,"utf8");
const source=fs.readFileSync(formulaPath,"utf8"), workspace=JSON.parse(fs.readFileSync(sourceWorkspace,"utf8"));
const raw=fs.readFileSync(capture,"utf8");
assert.equal(source,workspace.formula);
assert.match(markup, /id="studio-history-capture" hidden lang="ru"/);
assert.match(body, /function cancelCurrent[^\n]*\n  resetHistoryCapture\(\)/);
assert.match(body, /showPreviewModeNotice\(data,previewModeTicket,requestRevision\);\s*void armHistoryCapture/);
const map=new Map(), events=new Map(), w={};
function target(id) {
  return {id,hidden:true,open:false,textContent:"",disabled:true,files:[],
    set value(v){this._value=v; if(v==="") this.files=[];},get value(){return this._value;},
    addEventListener(n,f){events.set(id+":"+n,f);}};
}
function el(id) {if (!map.has(id)) map.set(id,target(id));return map.get(id);}
const formula={value:source}, inputs={value:workspace.inputs,dispatchEvent(){
  context.revision++;
  context.resetHistoryCapture();
}};
const context={el,formula,inputs,importer:el("importer"),window:el("window"),
  revision:1,location:{hash:"#editor"},controller:null,kirovMode:false,localDocumentStaged:null,
  previewModeEpoch:1,crypto:webcrypto,TextDecoder,TextEncoder,Blob,Event,
  INPUT_LIMIT:512*1024,REQUEST_LIMIT:1024*1024,
  fetch(){throw Error("unexpected request");},
  hubReviewDigest:async bytes=>createHash("sha256").update(bytes).digest("hex")};
const slice=(a,b)=>body.slice(body.indexOf(a),body.indexOf(b));
vm.runInNewContext(slice("function galleryFields(","function galleryText(")+
  slice("const NEXT_STATE_PLAN","const LISTING_THUMBNAIL_PLAN"),context);
const stateBefore=workspace.inputs.slice(...Object.values(context.exactObjectMemberSpan(workspace.inputs,"state")));
const prep=context.stageExactHistoryCapture(workspace.inputs,raw,source);
const updated=JSON.parse(prep.updated);
assert.deepEqual(updated.state,JSON.parse(workspace.inputs).state);
assert.equal(updated.captured_at,200);
assert.equal(updated.cards.length,2);
assert.equal(prep.updated.slice(...Object.values(context.exactObjectMemberSpan(prep.updated,"state"))),stateBefore);
assert.deepEqual(updated.cards,JSON.parse(raw).cards);
const buildClock=(file,v)=>file.replace(/"captured_at"\s*:\s*\d+/, '"captured_at": '+v);
const previous=workspace.inputs.replace(/"state"\s*:\s*\{\s*"captured_at"\s*:\s*100/,
  '"state":{ "captured_at" : 9223372036854775806');
assert.notEqual(previous,workspace.inputs);
const exact=context.stageExactHistoryCapture(previous,buildClock(raw,"9223372036854775807"),source).updated;
assert.match(exact,/"captured_at"\s*:\s*9223372036854775807/);
assert.equal(exact.slice(...Object.values(context.exactObjectMemberSpan(exact,"state"))),
  previous.slice(...Object.values(context.exactObjectMemberSpan(previous,"state"))));
for (const invalid of [raw.replace('"cards":','"cards":[],"cards":'),raw.replace('"id":','"id":"x","\\u0069d":'),
  raw.replace('"cards":','"extra":true,"cards":'),raw.replace('"html":','"extra":true,"html":'),
  raw.replace('"html":','"htmlx":'),raw.replace('"captured_at":','"unknown":'),
  buildClock(raw,"100"),buildClock(raw,"9223372036854775808"),buildClock(raw,"1e9"),buildClock(raw,"100.0"),
  raw+" ".repeat(256*1024), JSON.stringify({...JSON.parse(raw),cards:[]}),
  JSON.stringify({...JSON.parse(raw),cards:Array(9).fill(JSON.parse(raw).cards[0])})]) {
  assert.throws(()=>context.stageExactHistoryCapture(workspace.inputs,invalid,source));
}
const digestData={hash:"adef7594fb90a630010c39d91d1f31115d5b879394b260a4b69ca3d84633408e",
  graph:{inputs:{cards:"records",captured_at:"int64",state:"object"}}};
const current=()=>({source:formula.value,inputs:inputs.value,route:context.location.hash,epoch:context.previewModeEpoch});
const arm=(d=digestData,t=current())=>context.armHistoryCapture(d,t,context.revision);
const panel=el("studio-history-capture"), file=el("studio-history-capture-file");
const status=el("studio-history-capture-status"), prepare=el("studio-history-capture-prepare"), apply=el("studio-history-capture-apply");
const fire=(x,e)=>events.get(x+":"+e)();
const from=bytes=>({size:bytes.length,arrayBuffer:async()=>bytes});
async function choose(bytes) {
  await arm();
  assert.equal(panel.hidden,false);
  panel.open=true;
  file.files=[from(bytes)];
  fire(file.id,"change");
}
(async()=>{
  await arm({...digestData,hash:"0".repeat(64)}); assert(panel.hidden);
  await arm(digestData,{...current(),epoch:0}); assert(panel.hidden);
  formula.value=source+"\n"; await arm(); assert(panel.hidden); formula.value=source;
  await choose(Buffer.from(raw));
  assert.equal(await fire(prepare.id,"click"),undefined);assert(!apply.disabled);
  assert.equal(inputs.value,workspace.inputs); assert(!status.textContent.includes(JSON.parse(raw).cards[0].id));
  fire(apply.id,"click"); assert.equal(inputs.value,prep.updated); assert.match(status.textContent,/История не изменена/);
  fire(panel.id,"toggle"); assert.match(status.textContent,/Preview/);
  inputs.value=workspace.inputs;
  await choose(Buffer.from([255,254]));
  await fire(prepare.id,"click"); assert(apply.disabled); assert.match(status.textContent,/не принят/);
  assert.equal(inputs.value,workspace.inputs);
  let resolve;
  await choose(Buffer.from(raw));
  file.files=[{size:Buffer.byteLength(raw),arrayBuffer:()=>new Promise(ok=>{resolve=ok;})}];
  fire(file.id,"change"); const pending=fire(prepare.id,"click");
  fire("window","hashchange"); context.location.hash="#catalog"; fire("window","hashchange"); context.location.hash="#editor";
  resolve(Buffer.from(raw));await pending;assert(panel.hidden && apply.disabled && status.textContent==="");
  await choose(Buffer.from(raw));
  file.files=[{size:Buffer.byteLength(raw),arrayBuffer:()=>new Promise(ok=>{resolve=ok;})}];
  fire(file.id,"change"); const held=fire(prepare.id,"click");inputs.dispatchEvent();resolve(Buffer.from(raw));await held;
  assert(panel.hidden && apply.disabled && status.textContent==="");assert.equal(inputs.value,workspace.inputs);
  console.log("Saved price history: exact state, strict capture file, separate Apply, no request, stale route/edit refused.");
})().catch(error=>{console.error(error);process.exitCode=1;});
