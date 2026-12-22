const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const src=fs.readFileSync(process.argv[2],"utf8");
const part=src.slice(src.indexOf("let clearDefinitionDraft"),src.indexOf("function renderVisualBlocks"));
assert(part.startsWith("let clearDefinitionDraft"));
assert(src.includes("const detached = visualDefinitionDraft(data,describedSource);"));
const resetStart=src.indexOf("function clearVisualBlocks() {");
const resetEnd=src.indexOf("\n}",resetStart);
assert(resetStart>=0 && resetEnd>resetStart);
assert.match(src.slice(resetStart,resetEnd),/^  clearDefinitionDraft\(\);$/m);
class Node {
  constructor(){ this.children=[]; this.events={}; this.value="";this.open=true;this.isConnected=true; }
  addEventListener(key,fn){ this.events[key]=fn; }
  setAttribute(){}
  append(...n){ this.children.push(...n); }
  click(){ downloads++; }
}
let downloads=0,posts=[],next, getFetch;
const nativeURL="http://127.0.0.1:1234/api/authoring", source="original", key="local.chosen@1.0.0";
const original={value:source};
const data={section:key,sections:["",key],hash:"a".repeat(64),definition_draft:{source_sha256:"b".repeat(64),entry_plan_sha256:"c".repeat(64)}};
const nodes=new Map(),listeners={};
const el=id=>{if(!nodes.has(id))nodes.set(id,new Node());return nodes.get(id);};
el("visual-loom-section").value=key;
const ctx={document:{createElement:()=>new Node()},window:{addEventListener:(k,v)=>listeners[k]=v},
  URL,Blob,AbortController,setTimeout,el,location:{href:"http://127.0.0.1:1234/#compose",hash:"#compose"},
  kirovMode:false,revision:1,visualTicket:1,visualTransformEpoch:0,visualData:data,formula:original,FORMULA_LIMIT:262144,
  clearVisualSectionFlow:()=>{},
  isReceiptPin:v=>typeof v==="string"&&/^[a-f0-9]{64}$/.test(v),
  visualButton:(label,run)=>Object.assign(new Node(),{label,run}),
  fetch:(url,opts)=>{posts.push({url,opts});return next||new Promise(r=>{getFetch=r;});},
};
const wire={formula:"loom 1; formula branch; output n=1;",operation:key,source_sha256:data.definition_draft.source_sha256,
  entry_plan_sha256:data.definition_draft.entry_plan_sha256,definition_plan_sha256:data.hash};
const response=(payload)=>({ok:true,redirected:false,url:nativeURL,text:async()=>JSON.stringify(payload)});
const attach=()=>vm.runInNewContext("visualDefinitionDraft(visualData,formula.value)",ctx);
vm.createContext(ctx);
const exactFields = src.slice(src.indexOf("function galleryFields("),src.indexOf("function galleryText("));
assert(exactFields.startsWith("function galleryFields("));
vm.runInContext(exactFields+part,ctx);
const turn=()=>new Promise(r=>setImmediate(r));
(async()=>{
  assert.equal(vm.runInContext("visualDefinitionDraft({section:''},formula.value)",ctx),null);
  const group=attach(), [button,,status,text,download]=group.children;
  assert.equal(posts.length,0);
  button.run(); assert.equal(posts.length,1);
  assert.deepEqual(JSON.parse(posts[0].opts.body),{action:"derive_definition_draft",formula:source,
    expected_source:wire.source_sha256,expected_entry:wire.entry_plan_sha256,operation:key,expected_definition:data.hash});
  getFetch(response(wire)); await turn();
  assert.equal(text.value,wire.formula);
  assert.equal(text.hidden,false); assert.equal(download.hidden,false);
  assert.equal(downloads,0); assert.equal(original.value,source);
  download.run(); assert.equal(downloads,1);
  button.run(); const held=getFetch;
  listeners.hashchange({newURL:"http://127.0.0.1:1234/#editor"});
  held(response(wire)); await turn();
  assert(text.hidden && !text.value && download.hidden);
  assert(posts[1].opts.signal.aborted);
  download.run(); assert.equal(downloads,1);

  const current=attach();
  next=Promise.resolve(response({...wire,definition_plan_sha256:"0".repeat(64)}));
  current.children[0].run(); await turn();
  assert(current.children[3].hidden && /Не удалось/.test(current.children[2].textContent));
  next=Promise.resolve(response(wire));
  current.children[0].run(); await turn();
  assert(!current.children[3].hidden);
  el("compose-tools").open=false;
  el("compose-tools").events.toggle();
  assert(current.children[3].hidden && !current.children[3].value);
  assert.equal(downloads,1);
  console.log("PASS detached draft: exact source-only body, explicit download, stale/closed/wrong pin refusal");
})().catch(err=>{console.error(err);process.exitCode=1;});
