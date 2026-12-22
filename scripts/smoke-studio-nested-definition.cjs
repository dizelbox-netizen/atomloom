const fs=require("fs"),vm=require("vm"),assert=require("node:assert/strict"),crypto=require("node:crypto");
const code=fs.readFileSync(process.argv[2],"utf8");
function section(a,b){const x=code.indexOf(a),y=code.indexOf(b,x);assert(x>=0&&y>x);return code.slice(x,y);}
class Node {
  constructor(){ this.children=[]; this.events={}; this.files=[]; this.value=""; this.open=true; this.isConnected=true; }
  setAttribute(){}
  addEventListener(k,f){this.events[k]=f;}
  append(...nodes){this.children.push(...nodes);}
}
const sha=s=>crypto.createHash("sha256").update(s).digest("hex");
const target='loom bundle 1; entry { loom 1; formula root; output value=1; }';
const source='loom bundle 1;\n# Привет\ndef local.a@1.0.0 { loom 1; formula a; output n=1; }\nentry { loom 1; formula new_one; let p=local.a@1.0.0(); output n=$steps.p; }';
const keys=['local.a@1.0.0',''];
const spans=Array.from(source.matchAll(/\{([^{}]+)\}/g),(m,i)=>({key:keys[i],start:Buffer.byteLength(source.slice(0,m.index+1)),end:Buffer.byteLength(source.slice(0,m.index+1)+m[1])}));
const standalone='loom 1; formula flat; output result=1;';
const op='local.imported@1.0.0';
const info={definition_plan_sha256:'e'.repeat(64),source_sha256:sha(source),inputs:{},outputs:{n:'object'},sections:spans};
const data={section:"",sections:[""],hash:'a'.repeat(64)};
const formula={value:target}, status={textContent:""}, posts=[];
const nodes=new Map(),el=id=>{if(!nodes.has(id))nodes.set(id,new Node());return nodes.get(id);};
let queued, undo=[];
const ctx={el,formula,status,visualData:data,kirovMode:false,revision:1,visualTicket:1,visualTransformEpoch:0,
  document:{createElement:()=>new Node()},window:{setTimeout,clearTimeout},crypto:crypto.webcrypto,Blob,URL,AbortController,
  Uint8Array,TextEncoder,TextDecoder,FORMULA_LIMIT:262144,REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:1000,
  location:{hash:"#compose",href:"http://127.0.0.1:44222/#compose"},
  isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),
  isPortMap:x=>x!==null&&typeof x==="object"&&!Array.isArray(x),
  visualButton:(label,run)=>Object.assign(new Node(),{label,run}),
  readGalleryReply:async res=>res.payload,
  fetch:async(path,opt)=>{posts.push({path,body:JSON.parse(opt.body)});return {ok:true,url:new URL(path,ctx.location.href).href,payload:queued};},
  cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},clearReceiptInspection(){},rememberVisualEdit(s){undo.push(s);},
};
vm.createContext(ctx);
vm.runInContext(section('function galleryFields(', 'function galleryText(')+
  section('async function exactReplayUTF8(', 'function hubReviewKey(')+
  section('let clearVisualDefinitionImport', 'window.addEventListener("hashchange"'),ctx);
const turn=()=>new Promise(r=>setTimeout(r,20));
const pick=(panel,s)=>{
  const [,,,input,,key,review,prepare,state,details,apply]=panel.children;
  Object.assign(input,{files:[{size:Buffer.byteLength(s),arrayBuffer:async()=>Uint8Array.from(Buffer.from(s)).buffer}]});
  input.events.change(); key.value=op; key.events.input();
  return {input,key,review,prepare,state,details,apply};
};
const panel=()=>vm.runInContext("visualDefinitionImport(visualData, formula.value)",ctx);
(async()=>{
  const expected = target+spans.map(({key,start,end})=>"\ndef "+(key||op)+" {\n"+Buffer.from(source).subarray(start,end).toString()+"\n}\n").join("");
  for (const malformed of [
    {...info,sections:[spans[1],spans[0]]},
    {...info,sections:[spans[0],{...spans[1],key:spans[0].key}]},
    {...info,sections:[{...spans[0],start:spans[0].start+1},spans[1]]},
    {...info,sections:[{...spans[0],end:Buffer.byteLength(source)},spans[1]]},
  ]) {
    const ui=pick(panel(),source);
    queued=malformed;ui.review.run();await turn();
    assert(ui.prepare.disabled && ui.details.hidden);
  }
  const ui=pick(panel(),source);
  queued=info;ui.review.run();await turn();
  assert(!ui.prepare.disabled && /local.a@1.0.0/.test(ui.details.textContent));
  assert.deepEqual(posts.at(-1).body,{action:"inspect_definition_import_bundle",definition:source});
  assert.equal(formula.value,target);
  const reply={bundle_sha256:sha(target),entry_plan_sha256:data.hash,source_sha256:sha(source),
    definition_plan_sha256:info.definition_plan_sha256,operation:op,formula:expected};
  queued={...reply,formula:expected.replace('output n=1;','output n=2;')};
  ui.prepare.run();await turn();assert(ui.apply.disabled && formula.value===target);
  queued=reply;ui.prepare.run();await turn();
  assert.deepEqual(posts.at(-1).body,{action:"prepare_definition_import_bundle",bundle:target,definition:source,
    expected_bundle:sha(target),expected_entry:data.hash,expected_source:sha(source),expected_definition:info.definition_plan_sha256,operation:op});
  assert(!ui.apply.disabled && formula.value===target);
  ui.key.value="local.a@1.0.0";ui.key.events.input();
  assert(ui.apply.disabled && ui.prepare.disabled);
  ui.key.value=op;ui.key.events.input();
  queued=reply;ui.prepare.run();await turn();
  ui.apply.run();assert.equal(formula.value,expected);assert.deepEqual(undo,[target]);
  formula.value=target;
  const flat=pick(panel(),standalone);
  queued={hash:"f".repeat(64),graph:{inputs:{},outputs:{result:"int64"},steps:[]}};
  flat.review.run();await turn();
  assert.equal(posts.at(-1).path,"/api/preview");assert.equal(posts.at(-1).body.inputs,"");
  queued={...reply,formula:target+"\ndef "+op+" {\n"+standalone+"\n}\n",source_sha256:sha(standalone),definition_plan_sha256:"f".repeat(64)};
  flat.prepare.run();await turn();assert.equal(posts.at(-1).body.action,"prepare_definition_import");
  assert(!flat.apply.disabled && formula.value===target);
  assert(posts.every(p=>!p.body.inputs && p.body.execute!==true));
  console.log("PASS actual source nested and flat review, malformed spans, exact prepare and explicit apply");
})().catch(e=>{console.error(e);process.exitCode=1;});
