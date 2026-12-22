const s=require("node:fs").readFileSync(process.argv[2],"utf8"),vm=require("node:vm"),assert=require("node:assert/strict");
function part(a,b){const x=s.indexOf(a),y=s.indexOf(b,x);assert(x>=0&&y>x);return s.slice(x,y);}
class N {
  constructor(){this.children=[];this.handlers={};this.open=true;this.isConnected=true;}
  append(...xs){this.children.push(...xs);}
  setAttribute(){}
  addEventListener(k,f){this.handlers[k]=f;}
  focus(){}
}
const key="local.unused@1.0.0", head="loom bundle 1;\r\n# café 😀 stays\r\n";
const def="input spare:int64;";
const tail="\r\nentry { loom 1; formula main; output marker=\"unchanged\"; }";
const source=head+def+tail, expected=head+tail;
const span={start:Buffer.byteLength(head),end:Buffer.byteLength(head+def)};
const data={section:key,sections:["",key],hash:"a".repeat(64),
 definition_draft:{entry_plan_sha256:"b".repeat(64),source_sha256:"c".repeat(64)},unused_input_spans:{spare:[span.start,span.end]},graph:{inputs:{spare:"int64"}}};
const pane={value:key},tools=new N(), formula={value:source}, inputs={value:'{"n":9223372036854775807}'};
const undoVisual=new N(),status={},calls=[];
let release;
const context=vm.createContext({data,source,formula,inputs,document:{createElement:()=>new N()},kirovMode:false,
  URL,Blob,AbortController,TextEncoder,TextDecoder,window:{setTimeout,clearTimeout},FORMULA_LIMIT:262144,
  REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:4000,isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),
  revision:1,visualTicket:2,visualTransformEpoch:3,visualData:data,location:{hash:"#compose",href:"http://127.0.0.1:4567/#compose"},
  el:k=>k==="compose-tools"?tools:k==="visual-loom-section"?pane:new N(),
  visualButton:(name,click)=>Object.assign(new N(),{name,click}),
  fetch:(path,opts)=>{calls.push({path,opts});return new Promise(resolve=>release=resolve);},
  readGalleryReply:async response=>response.data,undoVisual,status,lastVisualEdit:null,
  cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},clearReceiptInspection(){},clearVisualBlocks(){}
});
vm.runInContext(s.match(/^const STARTER_ID = .*;$/m)[0]+part("function isPortMap(","async function authoring(")+part("function galleryFields(","function galleryText(")+part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("function discardVisualUndo()","let kirovMode =")+part("function visualUnusedDefinitionRemoval(","function renderVisualBlocks("),context);
assert(s.includes("const removeInput = visualUnusedDefinitionRemoval(data,describedSource,row.name);"));
const make=(d=data)=>context.visualUnusedDefinitionRemoval(d,source,"spare");
const ok=(fields={})=>({ok:true,redirected:false,url:"http://127.0.0.1:4567/api/authoring",data:{...span,entry_plan_sha256:"b".repeat(64),hash:"d".repeat(64),...fields}});
(async()=>{
  assert.equal(make({...data,unused_input_spans:null}),null);
  assert.equal(make({...data,unused_input_spans:{spare:[span.start-5,span.end]}}),null);
  const first=make(),button=first.children[2];assert.equal(calls.length,0);
  let pending=button.click();assert.equal(calls.length,1);
  release(ok({start:span.start+1}));await pending;
  assert.equal(formula.value,source);
  pending=button.click();pane.value="";release(ok());await pending;
  assert.equal(formula.value,source);pane.value=key;
  pending=button.click();first.open=false;first.handlers.toggle({newState:"closed",currentTarget:first});first.open=true;
  release(ok());await pending;assert.equal(formula.value,source);
  pending=button.click();release(ok());await pending;
  assert.equal(formula.value,expected);assert.equal(inputs.value,'{"n":9223372036854775807}');
  assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"visual_remove_unused_input",formula:source,section:key,input:"spare",
    expected_bundle:"c".repeat(64),expected_entry_plan:"b".repeat(64),expected_definition_plan:"a".repeat(64)});
  assert(calls.every(c=>c.path==="/api/authoring"&&!Object.hasOwn(JSON.parse(c.opts.body),"inputs")));
  assert(!undoVisual.disabled);
  undoVisual.handlers.click();assert.equal(formula.value,source);
  console.log("PASS exact UTF8/CRLF unused input-only splice with three pins, stale/closed/wrong span refused, unchanged sample and exact Undo");
})().catch(e=>{console.error(e);process.exitCode=1;});
