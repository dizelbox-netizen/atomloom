const s=require("node:fs").readFileSync(process.argv[2],"utf8"),vm=require("node:vm"),assert=require("node:assert/strict");
function part(a,b){const x=s.indexOf(a),y=s.indexOf(b,x);assert(x>=0&&y>x);return s.slice(x,y);}
class N {constructor(){this.children=[];this.handlers={};this.open=true;this.isConnected=true;this.value="";}append(...xs){this.children.push(...xs);}setAttribute(){}addEventListener(k,f){this.handlers[k]=f;}focus(){}}
const key="local.review@1.0.0",op="logic.greater@1.0.0", row={role:"step",name:"check",operation:op};
const old="-9223372036854775808", next="9223372036854775807";
const prefix='loom bundle 1;\r\n# café 😀 leaves '+old+'\r\ndef local.review@1.0.0 { loom 1; formula review; input n:int64; let check=logic.greater@1.0.0(a=$inputs.n,b=';
const tail='); # original remains '+old+'\r\noutput value=$steps.check; }\r\nentry { loom 1; formula root; output ready=true; }';
const source=prefix+old+tail, expected=prefix+next+tail;
const start=Buffer.byteLength(prefix),end=start+old.length;
const data={section:key,sections:["",key],hash:"a".repeat(64),atoms:[{key:op,inputs:{a:"int64",b:"int64"}}],
 definition_draft:{entry_plan_sha256:"b".repeat(64),source_sha256:"c".repeat(64)},
 named_scalar_ports:{check:{b:{kind:"int64",span:[start,end]}}}};
const pane={value:key},tools=new N(),formula={value:source},inputs={value:'{"n":9223372036854775807}'},undoVisual=new N(),status={},calls=[];
let release;
const c=vm.createContext({data,row,source,formula,inputs,document:{createElement:()=>new N()},kirovMode:false,
  STARTER_ID:/^[A-Za-z][A-Za-z0-9_-]{0,63}$/,URL,Blob,AbortController,TextEncoder,TextDecoder,window:{setTimeout,clearTimeout},FORMULA_LIMIT:262144,
  REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:4000,isReceiptPin:x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x),
  revision:1,visualTicket:2,visualTransformEpoch:3,visualData:data,location:{hash:"#compose",href:"http://127.0.0.1:4567/#compose"},
  el:k=>k==="compose-tools"?tools:k==="visual-loom-section"?pane:new N(),visualButton:(label,click)=>Object.assign(new N(),{label,click}),
  fetch:(path,opts)=>{calls.push({path,opts});return new Promise(resolve=>release=resolve);},
  readGalleryReply:async r=>r.data,undoVisual,status,lastVisualEdit:null,
  cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},clearReceiptInspection(){},clearVisualBlocks(){}});
vm.runInContext(part("function galleryFields(","function galleryText(")+part("function definitionImportKey(","function reviewedDefinitionSections(")+
  part("function isPortMap(","async function authoring(")+part("function discardVisualUndo()","let kirovMode =")+
  part("function addOption(","const AUTHOR_LITERAL_LIMIT")+part("function isSampleInt64(","function fillTypedSampleValues(")+
  part("function visualNamedScalarPort(","function renderVisualBlocks("),c);
assert(s.includes("const scalar = visualNamedScalarPort(data,row,describedSource);"));
const make=(d=data)=>c.visualNamedScalarPort(d,row,source);
const ok=(fields={})=>({ok:true,redirected:false,url:"http://127.0.0.1:4567/api/authoring",data:{
  span:[start,end],entry_plan_sha256:"e".repeat(64),hash:"d".repeat(64),...fields}});
(async()=>{
  assert.equal(make({...data,named_scalar_ports:null}),null);
  assert.equal(make({...data,named_scalar_ports:{check:{b:{kind:"string",span:[start,end]}}}}),null);
  const panel=make(), [,portLabel,valueLabel,prepare,apply,note]=panel.children;
  const select=portLabel.children[1], field=valueLabel.children[1];
  select.value="b";select.handlers.change();assert.equal(field.value,old);assert(prepare.disabled);
  for(const invalid of ["9223372036854775808","-0","1e0","$inputs.n","[]","true"," 1","1\n"]){
    field.value=invalid;field.handlers.input();assert(prepare.disabled);
  }
  field.value=next;field.handlers.input();assert(!prepare.disabled&&apply.disabled&&calls.length===0);
  let p=prepare.click();release(ok({span:[start-1,end]}));await p;assert(apply.disabled);
  p=prepare.click();pane.value="";release(ok());await p;assert(apply.disabled);pane.value=key;
  p=prepare.click();release(ok());await p;assert(!apply.disabled&&formula.value===source);
  tools.open=false;tools.handlers.toggle({newState:"closed"});tools.open=true;
  apply.click();assert.equal(formula.value,source);
  p=prepare.click();release(ok());await p;assert(!apply.disabled);
  assert.match(note.textContent,/ещё не изменён/);
  c.visualTransformEpoch++;apply.click();assert.equal(formula.value,source);c.visualTransformEpoch--;
  apply.click();assert.equal(formula.value,expected);assert.equal(inputs.value,'{"n":9223372036854775807}');
  assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"visual_edit_named_scalar",formula:source,section:key,step:"check",port:"b",
    literal:next,expected_bundle:"c".repeat(64),expected_entry_plan:"b".repeat(64),expected_definition_plan:"a".repeat(64)});
  assert(calls.every(x=>x.path==="/api/authoring"&&!Object.hasOwn(JSON.parse(x.opts.body),"inputs")&&!Object.hasOwn(JSON.parse(x.opts.body),"execute")));
  undoVisual.handlers.click();assert.equal(formula.value,source);
  console.log("PASS exact scalar UTF8 span, signed int64 lexical checks, pin-only Prepare/Apply/Undo and stale guards, no execution/sample");
})().catch(e=>{console.error(e);process.exitCode=1;});
