'use strict';
const assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const [asset,html]=process.argv.slice(2);
const js=fs.readFileSync(asset,'utf8'),page=fs.readFileSync(html,'utf8');
const formRange=js.slice(js.indexOf('const checkpointForm ='),js.indexOf('function clearSchedulePreview'));
const mock=()=>({
  value:'',textContent:'',open:false,hidden:true,disabled:false,events:{},
  addEventListener(k,f){this.events[k]=f;}
});
const fields=new Map(),window=mock(),formula=mock(),inputs=mock(),location={hash:'#compose'};
const downloads=[],calls=[];
let provider;
const get=id=>{if(!fields.has(id))fields.set(id,mock());return fields.get(id);};
const context={window,formula,inputs,location,Blob,AbortController,setTimeout,clearTimeout,kirovMode:false,localDocumentStaged:false,
  REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:1000,el:get,isReceiptPin:v=>typeof v==='string'&&/^[a-f0-9]{64}$/.test(v),
  galleryFields:(v,k)=>v && !Array.isArray(v)&&Object.keys(v).sort().join(',')===k,
  downloadBinaryPreview:(raw,type,name)=>downloads.push({bytes:Buffer.from(raw,'utf8'),type,name}),
  fetch:(url,opts)=>{assert.equal(url,'/api/authoring');assert.equal(opts.method,'POST');
    const r=JSON.parse(opts.body);calls.push(r);return provider(r);}};
vm.createContext(context);
vm.runInContext('let checkpointPreflightRequest=null;\n'+js.match(/^const checkpointEl = .*$/m)[0]+'\n'+formRange,context);
const ui=(key='')=>get('checkpoint-preflight'+(key?'-'+key:''));
const submit=()=>ui('form').events.submit({preventDefault(){}});
const dl=(which)=>ui('handoff-'+which).events.click();
const clear=()=>vm.runInContext('clearCheckpointPreflight()',context);
const pin='c'.repeat(64),limits={steps:1000,bytes:65536,retries:2,timeout_ms:2000,workers:1};
const src='# note\r\nloom 1; formula tiny; input n:int64; output picked=$inputs.n;\n';
const raw='{ "n": 9223372036854775807, "marker": "local-only э 😀" }\n \t';
const success=body=>Promise.resolve({ok:true,json:()=>Promise.resolve({plan_sha256:body.expected_plan,limits:body.limits,total_steps:1})});
function reset(f=src,s=raw){
  clear();ui().open=true;location.hash='#compose';context.kirovMode=false;context.localDocumentStaged=false;
  formula.value=f;inputs.value=s;ui('pin').value=pin;provider=success;
  for(const [key,v] of Object.entries(limits))ui(key).value=String(v);
}
function hidden(){
  assert(ui('handoff').hidden&&ui('handoff-source').disabled&&ui('handoff-inputs').disabled);
  assert.equal(ui('handoff-plan').textContent,'');assert.equal(ui('handoff-limits').textContent,'');
}
(async()=>{
  const staticCommands=page.match(/id="checkpoint-preflight-handoff-commands"[^>]*>([\s\S]+?)<\/textarea>/)[1];
  assert.equal(staticCommands.split('\n').length,5);
  assert.match(staticCommands,/checkpoint-task-review FLOW_FILE .*--input INPUT_FILE.*--nonce-file NONCE_FILE/);
  assert.match(staticCommands,/checkpoint-task-start .*--expect-task TASK_SHA256/);
  assert.match(staticCommands,/checkpoint-task-status .*--expect-task TASK_SHA256/);
  assert.match(staticCommands,/checkpoint-task-advance .*--revision CURRENT_REVISION/);
  assert.match(staticCommands,/checkpoint-task-result .*--revision FINAL_REVISION/);
  reset();
  hidden();dl('source');dl('inputs');assert.equal(downloads.length,0);assert.equal(calls.length,0);
  await submit();
  assert.equal(calls.length,1);assert.deepEqual(calls[0],{action:'check_pure_checkpoint_start',formula:src,inputs:raw,expected_plan:pin,limits});
  assert.equal(downloads.length,0);assert(!ui('handoff').hidden);
  assert(ui('handoff-plan').textContent.endsWith(pin));
  assert.match(ui('handoff-limits').textContent,/1000.*65536.*2.*2000.*1/);
  assert.doesNotMatch(ui('handoff-plan').textContent+ui('handoff-limits').textContent,/local-only|9223372036854775807/);
  dl('source');dl('inputs');
  assert.deepEqual(downloads.map(f=>[f.name,f.bytes]),[
    ['atomloom-checked-flow.loom',Buffer.from(src)],['atomloom-checked-input.json',Buffer.from(raw)]]);
  assert.equal(calls.length,1);
  reset(' \n{"schema":1,"inputs":{},"steps":[],"outputs":{}}');
  await submit();dl('source');
  assert.equal(downloads.at(-1).name,'atomloom-checked-flow.json');
  assert.deepEqual(downloads.at(-1).bytes,Buffer.from(formula.value));
  reset('not a recognized workflow document');
  // The mocked compile response cannot make unknown source into a download.
  await submit();hidden();
  const before=downloads.length;dl('source');dl('inputs');assert.equal(downloads.length,before);
  for(const [f,s] of [[src+'\ud800',raw],[src,raw+'\udfff'],[src,'x'.repeat(262145)],[src+'x'.repeat(1048577),raw]]){
    reset(f,s);const n=calls.length;await submit();hidden();assert.equal(calls.length,n);assert.equal(downloads.length,before);
  }
  for(const invalidate of [
    ()=>{inputs.value+='\n';clear();},()=>{formula.value+='\n';clear();},
    ()=>{ui('pin').value='a'.repeat(64);ui('pin').events.input();},()=>{ui('workers').value='2';ui('workers').events.input();},
    ()=>{ui().open=false;ui().events.toggle();},()=>{location.hash='#editor';window.events.hashchange();}
  ]) {
    reset();await submit();assert(!ui('handoff').hidden);invalidate();hidden();
    dl('source');dl('inputs');assert.equal(downloads.length,before);
  }
  for(const invalidate of [()=>{inputs.value+='\n';clear();},()=>{location.hash='#editor';window.events.hashchange();}]){
    reset();await submit();assert(!ui('handoff').hidden);
    let release;provider=body=>new Promise(ok=>{release=()=>success(body).then(ok);});
    const pending=submit();hidden();dl('source');dl('inputs');
    invalidate();await release();await pending;hidden();assert.equal(downloads.length,before);
  }
  reset();provider=()=>Promise.resolve({ok:false});await submit();hidden();
  reset();provider=()=>Promise.resolve({ok:true,json:async()=>({plan_sha256:'b'.repeat(64),limits,total_steps:1})});
  await submit();hidden();
  assert.equal(downloads.length,before);
  console.log('PASS exact separate Blob sources, static task CLI placeholders, no implicit actions, bounds, unknown format, lone-surrogate and stale refusal.');
})().catch(e=>{console.error(e);process.exitCode=1;});
