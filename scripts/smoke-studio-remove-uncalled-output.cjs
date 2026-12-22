const s=require("node:fs").readFileSync(process.argv[2],"utf8"),vm=require("node:vm"),assert=require("node:assert/strict");
function part(a,b){const x=s.indexOf(a),y=s.indexOf(b,x);assert(x>=0&&y>x);return s.slice(x,y);}
class N {constructor(){this.children=[];this.handlers={};this.open=true;this.isConnected=true;this.value="";}append(...xs){this.children.push(...xs);}setAttribute(){}addEventListener(k,f){this.handlers[k]=f;}focus(){}}
const key="local.candidate@1.0.0", statement="output # comment\r\n discard=$inputs.n;", row={role:"output",name:"discard",syntax:statement};
const prefix="loom bundle 1;\r\n# café 😀 keeps\r\n";
const declaration='def local.candidate@1.0.0 { loom 1; formula pick; input n:int64; '+statement+' output word="$inputs.n"; }';
const tail="\r\nentry { loom 1; formula root; output ready=true; }";
const source=prefix+declaration+tail, expected=source.replace(statement,"");
const at=source.indexOf(statement), start=Buffer.byteLength(source.slice(0,at)), end=start+Buffer.byteLength(statement);
const pinned={start:Buffer.byteLength(prefix),end:Buffer.byteLength(prefix+declaration)};
const data={section:key,sections:["",key],hash:"a".repeat(64),graph:{outputs:{discard:"int64",word:"string"}},
 definition_draft:{entry_plan_sha256:"b".repeat(64),source_sha256:"c".repeat(64)},unused_definition_span:pinned,
 uncalled_output_spans:{discard:[start,end]}};
const pane={value:key},tools=new N(),formula={value:source},inputs={value:'{"n":9223372036854775807}'},undoVisual=new N(),status={},calls=[];
let release;
const c=vm.createContext({data,row,source,formula,inputs,document:{createElement:()=>new N()},kirovMode:false,
  URL,Blob,AbortController,TextEncoder,TextDecoder,window:{setTimeout,clearTimeout},FORMULA_LIMIT:262144,
  REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:4000,isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),
  revision:1,visualTicket:2,visualTransformEpoch:3,visualData:data,location:{hash:"#compose",href:"http://127.0.0.1:4567/#compose"},
  el:k=>k==="compose-tools"?tools:k==="visual-loom-section"?pane:new N(),visualButton:(label,click)=>Object.assign(new N(),{label,click}),
  fetch:(path,opts)=>{calls.push({path,opts});return new Promise(resolve=>release=resolve);},
  readGalleryReply:async r=>r.data,undoVisual,status,lastVisualEdit:null,
  cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},clearReceiptInspection(){},clearVisualBlocks(){}});
vm.runInContext(part("function galleryFields(","function galleryText(")+part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("function isPortMap(","async function authoring(")+part("function discardVisualUndo()","let kirovMode =")+
  part("function visualUncalledInputRename(","function renderVisualBlocks("),c);
assert(s.includes("const removeOutput = visualUncalledInputRename(data,row,describedSource,true);"));
const make=(d=data)=>c.visualUncalledInputRename(d,row,source,true);
const ok=(fields={})=>({ok:true,redirected:false,url:"http://127.0.0.1:4567/api/authoring",data:{
  start,end,entry_plan_sha256:"b".repeat(64),hash:"d".repeat(64),...fields}});
(async()=>{
  assert.equal(make({...data,unused_definition_span:null}),null);
  assert.equal(make({...data,graph:{outputs:{discard:"int64"}}}),null);
  assert.equal(make({...data,uncalled_output_spans:{discard:[start+1,end]}}),null);
  const panel=make(), [,prepare,apply,note]=panel.children;
  assert(apply.disabled&&calls.length===0);
  let p=prepare.click();release(ok({start:start+1}));await p;assert(apply.disabled);
  p=prepare.click();pane.value="";release(ok());await p;assert(apply.disabled);pane.value=key;
  p=prepare.click();release(ok());await p;assert(!apply.disabled&&formula.value===source);
  assert.match(note.textContent,/ещё не удалён/);
  c.visualTransformEpoch++;apply.click();assert.equal(formula.value,source);c.visualTransformEpoch--;
  apply.click();assert.equal(formula.value,expected);assert.equal(inputs.value,'{"n":9223372036854775807}');
  assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"visual_remove_uncalled_output",formula:source,section:key,output:"discard",
    expected_bundle:"c".repeat(64),expected_entry_plan:"b".repeat(64),expected_definition_plan:"a".repeat(64)});
  assert(calls.every(x=>x.path==="/api/authoring"&&!Object.hasOwn(JSON.parse(x.opts.body),"inputs")));
  undoVisual.handlers.click();assert.equal(formula.value,source);
  console.log("PASS exact UTF8 output declaration removal, last-output refused, separate Prepare/Apply, stale/bad receipt refused, unchanged sample and Undo");
})().catch(e=>{console.error(e);process.exitCode=1;});
