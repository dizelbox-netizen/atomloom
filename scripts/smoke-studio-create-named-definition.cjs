const js=require("node:fs").readFileSync(process.argv[2],"utf8"),vm=require("node:vm"),assert=require("node:assert/strict");
const {createHash,webcrypto}=require("node:crypto");
const part=(a,b)=>{const x=js.indexOf(a),y=js.indexOf(b,x);assert(x>=0&&y>x);return js.slice(x,y);};
class Node {
  constructor(){this.children=[];this.events={};this.open=true;this.isConnected=true;this.value="";}
  append(...a){this.children.push(...a);}
  addEventListener(n,f){this.events[n]=f;}
  focus(){}
  setAttribute(){}
}
const source='loom bundle 1;\r\nentry { loom 1; formula main; output replay="unchanged"; }\r\n# é', operation="local.test@2.1.0";
const draft="  loom 1;\n  formula identity_definition;\n  input sample:int64;\n  output exact=$inputs.sample;";
const expected=source+"\ndef "+operation+" {\n"+draft+"\n}\n";
const data={section:"",sections:["","local.existing@1.0.0"],hash:"a".repeat(64),create_definition_bundle_sha256:"b".repeat(64)};
const formula={value:source},inputs={value:'{"n":9223372036854775807}'},tools=new Node(),nav=new Node(),undoVisual=new Node(),status={};
const calls=[];let release;
const context=vm.createContext({document:{createElement:()=>new Node()},el:k=>k==="compose-tools"?tools:k==="visual-loom-section"?nav:new Node(),
  window:{setTimeout,clearTimeout},URL,Blob,TextEncoder,AbortController,crypto:webcrypto,role:"",kirovMode:false,
  location:{hash:"#compose",href:"http://127.0.0.1:7777/#compose"},visualData:data,revision:1,visualTicket:1,visualTransformEpoch:1,
  formula,inputs,undoVisual,status,lastVisualEdit:null,FORMULA_LIMIT:262144,REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:4000,
  isReceiptPin:x=>typeof x==="string"&&/^[0-9a-f]{64}$/.test(x),addOption(){},
  visualButton:(label,click)=>Object.assign(new Node(),{label,click}),
  fetch:(path,opts)=>{calls.push({path,opts});return new Promise(r=>release=r);},
  readGalleryReply:async r=>r.data,cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},clearReceiptInspection(){},clearVisualBlocks(){}
});
vm.runInContext(js.match(/^const STARTER_KINDS = .*;$/m)[0]+part("function galleryFields(","function galleryText(")+
  part("function definitionImportKey(","function reviewedDefinitionSections(")+part("function discardVisualUndo()","let kirovMode =")+
  part("function visualCreateDefinitionPanel(","function renderVisualBlocks("),context);
assert(js.includes("const createDefinition = visualCreateDefinitionPanel(data,describedSource);"));
const reply=(fields={})=>({ok:true,redirected:false,url:"http://127.0.0.1:7777/api/authoring",data:{
 operation,formula:expected,bundle_sha256:"b".repeat(64),entry_plan_sha256:"a".repeat(64),
 definition_plan_sha256:"c".repeat(64),source_sha256:createHash("sha256").update(draft).digest("hex"),...fields}});
const wait=async n=>{for(let i=0;i<250&&calls.length<n;i++)await new Promise(r=>setTimeout(r,5));assert.equal(calls.length,n);};
(async()=>{
  const panel=context.visualCreateDefinitionPanel(data,source);
  const [,,fields,prepare,text,apply]=panel.children;
  const [key,input,kind,output]=fields.children.map(w=>w.children[1]);
  assert(prepare.disabled&&apply.disabled);
  for(const [field,v] of [[key,operation],[input,"sample"],[kind,"int64"],[output,"exact"]]){field.value=v;field.events.input();}
  assert(!prepare.disabled&&apply.disabled&&calls.length===0);
  apply.click();assert.equal(formula.value,source);
  let p=prepare.click();await wait(1);
  assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"visual_create_definition",bundle:source,expected_bundle:"b".repeat(64),
   expected_entry:"a".repeat(64),operation,input:"sample",kind:"int64",output:"exact"});
  release(reply({formula:expected+"# extra"}));await p;assert(formula.value===source&&apply.disabled);
  p=prepare.click();await wait(2);
  context.visualTransformEpoch++;
  release(reply());await p;assert(formula.value===source&&apply.disabled);
  context.visualTransformEpoch--;
  p=prepare.click();await wait(3);release(reply());await p;
  assert(!apply.disabled&&!text.hidden&&formula.value===source);
  apply.click();assert.equal(formula.value,expected);assert.equal(inputs.value,'{"n":9223372036854775807}');
  undoVisual.events.click();assert.equal(formula.value,source);
  assert(calls.every(x=>x.path==="/api/authoring"&&!Object.hasOwn(JSON.parse(x.opts.body),"inputs")));
  console.log("PASS explicit identity Prepare/Apply, exact destination pins and appendix, stale/unexpected bytes refused, no execution and exact Undo");
})().catch(e=>{console.error(e);process.exitCode=1;});
