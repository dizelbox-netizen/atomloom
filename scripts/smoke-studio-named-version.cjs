const fs=require("node:fs"),vm=require("node:vm"),assert=require("node:assert/strict");
const asset=fs.readFileSync(process.argv[2],"utf8");
function part(a,b){const x=asset.indexOf(a),y=asset.indexOf(b,x);assert(x>=0&&y>x);return asset.slice(x,y);}
assert(asset.includes("const versionSwitch = visualLocalCallSwitch(data,row,describedSource,details,graphStep);"));
class Node {
  constructor(tag){this.tag=tag;this.events={};this.children=[];this.value="";this.open=true;this.isConnected=true;}
  addEventListener(k,f){this.events[k]=f;}
  append(...v){this.children.push(...v);}
  setAttribute(){}
}
const old="local.limit@1.0.0", next="local.limit@2.0.0";
const syntax='let chosen = # local.limit@1.0.0\r\n\tlocal.limit@1.0.0(n=$inputs.n) after sibling;';
const source='loom bundle 1;\r\nentry { loom 1; formula root; let sibling=local.limit@1.0.0(n=$inputs.n);\r\n'+
  syntax+'\r\noutput ret=$steps.chosen; }';
const expected=source.replace("\tlocal.limit@1.0.0(","\tlocal.limit@2.0.0(");
const wrong=source.replace("sibling=local.limit@1.0.0","sibling=local.limit@2.0.0");
const caller="local.caller@1.0.0";
const data={section:caller,sections:["",old,next,caller],switch_local_entry_plan_sha256:"d".repeat(64),hash:"a".repeat(64),switch_local_bundle_sha256:"b".repeat(64)};
const row={role:"step",name:"chosen",operation:old,local_versions:[next],syntax};
const graph={effect:"pure",implementation:"formula",operation:old};
const formula={value:source}, inputs={value:'{"n":9223372036854775807}'}, status={};
const undoVisual=new Node("undo"), tools=new Node("details"), navigator={value:caller}, owner=new Node("details");
const home="http://127.0.0.1:43111";
let calls=[], queued, release;
const ctx={document:{createElement:n=>new Node(n)},el:n=>n==="compose-tools"?tools:navigator,
  kirovMode:false,visualData:data,formula,inputs,status,lastVisualEdit:null,undoVisual,
  revision:1,visualTicket:1,visualTransformEpoch:1,location:{href:home+"/#compose",hash:"#compose"},
  URL,Blob,AbortController,window:{setTimeout,clearTimeout},FORMULA_LIMIT:262144,REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:1000,
  isReceiptPin:v=>typeof v==="string"&&/^[a-f0-9]{64}$/.test(v),
  addOption:(tag,value,label)=>tag.append({value,label}),
  visualButton:(label,fn)=>Object.assign(new Node("button"),{label,click:fn}),
  cancelAuthoring(){},cancelCurrent(){ctx.revision++;},resetSampleBuilder(){},clearReceiptInspection(){},
  readGalleryReply:async reply=>reply.payload,
  fetch(path,opts){calls.push({path,opts,body:JSON.parse(opts.body)});return queued || new Promise(r=>{release=r;});},
  data,row,source,owner,graph,
};
const response=(text,ok=true)=>({ok,redirected:false,url:home+"/api/authoring",payload:{formula:text,hash:"c".repeat(64)}});
vm.createContext(ctx);
vm.runInContext(part("function galleryFields(","function galleryText(")+
  part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("function discardVisualUndo()","let kirovMode =")+
  part("function visualLocalCallSwitch(","function renderVisualBlocks("),ctx);
const make=(meta="graph")=>vm.runInContext("visualLocalCallSwitch(data,row,source,owner,"+meta+")",ctx);
const wait=()=>new Promise(r=>setImmediate(r));
(async()=>{
  assert.equal(make('{...graph,effect:"read"}'),null);
  assert.equal(make('{...graph,control:"if"}'),null);
  assert.equal(make('{...graph,implementation:"native"}'),null);
  const pin=data.switch_local_entry_plan_sha256; delete data.switch_local_entry_plan_sha256;
  assert.equal(make(),null); data.switch_local_entry_plan_sha256=pin;
  const ui=make();
  assert(ui);const [label,,button,notice]=ui.children, choice=label.children[1];
  assert(button.disabled && calls.length===0);
  choice.value=next;choice.events.change();
  assert(!button.disabled && calls.length===0 && formula.value===source);
  queued=Promise.resolve(response(expected,false));
  button.click();await wait();
  assert.match(notice.textContent,/Не удалось/);assert.equal(formula.value,source);
  queued=Promise.resolve(response(wrong));
  button.click();await wait();assert.equal(formula.value,source);

  queued=null;
  button.click();const held=release;
  ctx.location.hash="#editor";ctx.visualTransformEpoch++;
  ctx.location.hash="#compose";held(response(expected));await wait();
  assert.equal(formula.value,source);

  const switchingSection=make(), [switchLabel,,switchButton]=switchingSection.children;
  const pendingChoice=switchLabel.children[1];pendingChoice.value=next;pendingChoice.events.change();
  switchButton.click();const moved=release;
  navigator.value="";moved(response(expected));await wait();
  assert.equal(formula.value,source);
  navigator.value=caller;
  const fresh=make(), [freshLabel,,freshButton]=fresh.children;
  const select=freshLabel.children[1];select.value=next;select.events.change();
  freshButton.click();const hidden=release;
  owner.open=false;owner.events.toggle();owner.open=true;hidden(response(expected));await wait();
  assert(calls.at(-1).opts.signal.aborted);assert.equal(formula.value,source);

  queued=Promise.resolve(response(expected));
  freshButton.click();await wait();
  assert.equal(formula.value,expected);assert.equal(inputs.value,'{"n":9223372036854775807}');
  assert(!undoVisual.disabled);
  undoVisual.events.click();
  assert.equal(formula.value,source);assert.equal(inputs.value,'{"n":9223372036854775807}');
  assert(calls.every(x=>x.path==="/api/authoring"));
  assert.deepEqual(calls[0].body,{action:"visual_switch_local_call",formula:source,
    expected_bundle:data.switch_local_bundle_sha256,expected_entry_plan:pin,expected_plan:data.hash,section:caller,step:row.name,expected_operation:old,operation:next});
  assert(calls.every(x=>!Object.hasOwn(x.body,"inputs") && !Object.hasOwn(x.body,"execute")));
  console.log("PASS exact source-only version switch, incompatible/effect and stale denial, explicit Apply and native UI Undo");
})().catch(e=>{console.error(e);process.exitCode=1;});
