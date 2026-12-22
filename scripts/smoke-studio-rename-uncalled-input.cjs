const s=require("node:fs").readFileSync(process.argv[2],"utf8"),vm=require("node:vm"),assert=require("node:assert/strict");
function part(a,b){const x=s.indexOf(a),y=s.indexOf(b,x);assert(x>=0&&y>x);return s.slice(x,y);}
class N {constructor(){this.children=[];this.handlers={};this.open=true;this.isConnected=true;this.value="";}append(...xs){this.children.push(...xs);}setAttribute(){}addEventListener(k,f){this.handlers[k]=f;}focus(){}}
const key="local.candidate@1.0.0", row={role:"input",name:"n"}, prefix="loom bundle 1;\r\n# café 😀 keeps $inputs.n\r\n";
const declaration='def local.candidate@1.0.0 { loom 1; formula pick; input n:int64; output kept=$inputs.n; output word="$inputs.n"; }';
const tail="\r\nentry { loom 1; formula root; output ready=true; }";
const source=prefix+declaration+tail;
const replacement=declaration.replace("input n:","input reading:").replace("kept=$inputs.n","kept=$inputs.reading");
const expected=prefix+replacement+tail;
const sp=(fragment,pos)=>{const index=source.indexOf(fragment)+pos;const start=Buffer.byteLength(source.slice(0,index));return [start,start+1];};
const scans=[sp("input n:",6),sp("kept=$inputs.n",13)];
const pinned={start:Buffer.byteLength(prefix),end:Buffer.byteLength(prefix+declaration)};
const data={section:key,sections:["",key],hash:"a".repeat(64),graph:{inputs:{n:"int64",old:"string"}},
 definition_draft:{entry_plan_sha256:"b".repeat(64),source_sha256:"c".repeat(64)},unused_definition_span:pinned};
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
assert(s.includes("const renameInput = visualUncalledInputRename(data,row,describedSource);"));
const make=(d=data)=>c.visualUncalledInputRename(d,row,source);
const ok=(spans=scans)=>({ok:true,redirected:false,url:"http://127.0.0.1:4567/api/authoring",data:{
  spans,entry_plan_sha256:"b".repeat(64),hash:"d".repeat(64)}});
(async()=>{
  assert.equal(make({...data,unused_definition_span:null}),null);
  const panel=make(), [,label,prepare,apply,note]=panel.children, name=label.children[1];
  name.value="old";name.handlers.input();assert(prepare.disabled);assert.equal(calls.length,0);
  name.value="reading";name.handlers.input();assert(!prepare.disabled&&apply.disabled);
  let p=prepare.click();release(ok([sp("keeps $inputs.n",14)]));await p;assert(apply.disabled);
  p=prepare.click();release(ok(scans.slice().reverse()));await p;assert(apply.disabled);
  p=prepare.click();pane.value="";release(ok());await p;assert(apply.disabled);pane.value=key;
  p=prepare.click();release(ok());await p;assert(!apply.disabled&&formula.value===source);
  assert.match(note.textContent,/изменятся: 1/);
  c.visualTransformEpoch++;apply.click();assert.equal(formula.value,source);c.visualTransformEpoch--;
  apply.click();assert.equal(formula.value,expected);assert.equal(inputs.value,'{"n":9223372036854775807}');
  assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"visual_rename_uncalled_input",formula:source,section:key,input:"n",new:"reading",
    expected_bundle:"c".repeat(64),expected_entry_plan:"b".repeat(64),expected_definition_plan:"a".repeat(64)});
  assert(calls.every(x=>x.path==="/api/authoring"&&!Object.hasOwn(JSON.parse(x.opts.body),"inputs")));
  undoVisual.handlers.click();assert.equal(formula.value,source);
  console.log("PASS exact pinned multi-site UTF8 rename, prepare/apply, bad/stale response refused, literal/comment/sample unchanged and exact Undo");
})().catch(e=>{console.error(e);process.exitCode=1;});
