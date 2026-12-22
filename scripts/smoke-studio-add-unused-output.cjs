const js=require("node:fs").readFileSync(process.argv[2],"utf8"),vm=require("node:vm"),assert=require("node:assert/strict");
const part=(a,b)=>{const x=js.indexOf(a),y=js.indexOf(b,x);assert(x>=0&&y>x);return js.slice(x,y);};
class N {
  constructor(){this.children=[];this.events={};this.open=true;this.isConnected=true;this.value="";}
  append(...a){this.children.push(...a);}
  addEventListener(n,f){this.events[n]=f;}
  focus(){}
  setAttribute(){}
}
const section="local.work@1.0.0", prefix="loom bundle 1;\r\n# café 😀\r\ndef local.work@1.0.0 {\r\n\t";
const source=prefix+"output old=$inputs.x;\r\n}", expected=prefix+"output result = $inputs.y;\r\n\toutput old=$inputs.x;\r\n}";
const data={section,sections:["",section],hash:"a".repeat(64),unused_output_append_offset:Buffer.byteLength(prefix),
  insert_bundle_sha256:"b".repeat(64),definition_draft:{source_sha256:"b".repeat(64),entry_plan_sha256:"c".repeat(64)},
  graph:{outputs:{old:"int64"}},insert_carriers:[{ref:"inputs.x",kind:"int64"},{ref:"inputs.y",kind:"int64"}]};
const formula={value:source},inputs={value:'{"x":9223372036854775807,"y":-9223372036854775808}'},tools=new N(),nav=new N(),undoVisual=new N(),status={};
nav.value=section;
const calls=[];let release;
const context=vm.createContext({document:{createElement:()=>new N()},el:k=>k==="compose-tools"?tools:k==="visual-loom-section"?nav:new N(),
  window:{setTimeout,clearTimeout},URL,Blob,TextEncoder,TextDecoder,AbortController,kirovMode:false,
  location:{hash:"#compose",href:"http://127.0.0.1:7777/#compose"},visualData:data,revision:1,visualTicket:1,visualTransformEpoch:1,
  formula,inputs,undoVisual,status,lastVisualEdit:null,FORMULA_LIMIT:262144,REQUEST_LIMIT:1048576,PREVIEW_WAIT_MS:4000,
  isReceiptPin:x=>typeof x==="string"&&/^[0-9a-f]{64}$/.test(x),addOption:(node,value,label)=>node.append({value,label}),
  visualButton:(label,click)=>Object.assign(new N(),{label,click}),
  fetch:(path,opts)=>{calls.push({path,opts});return new Promise(r=>release=r);},
  readGalleryReply:async r=>r.data,cancelAuthoring(){},cancelCurrent(){},resetSampleBuilder(){},clearReceiptInspection(){},clearVisualBlocks(){}
});
vm.runInContext(js.match(/^const STARTER_KINDS = .*;$/m)[0]+part("function galleryFields(","function galleryText(")+
  part("function definitionImportKey(","function reviewedDefinitionSections(")+part("function bindingReference(","function fillPorts(")+
  part("function isPortMap(","async function authoring(")+part("function discardVisualUndo()","let kirovMode =")+
  part("function visualUnusedOutputAppend(","function renderVisualBlocks("),context);
assert(js.includes("const addOutput = visualUnusedOutputAppend(data,describedSource);"));
const r=(formula=expected)=>({ok:true,redirected:false,url:"http://127.0.0.1:7777/api/authoring",data:{formula,hash:"d".repeat(64)}});
(async()=>{
  assert.equal(context.visualUnusedOutputAppend({...data,unused_output_append_offset:prefix.length},source),null);
  assert.equal(context.visualUnusedOutputAppend({...data,insert_carriers:[data.insert_carriers[0],data.insert_carriers[0]]},source),null);
  const panel=context.visualUnusedOutputAppend(data,source);
  const [,,outLabel,refLabel,button]=panel.children, out=outLabel.children[1], ref=refLabel.children[1];
  assert.deepEqual(ref.children.map(n=>n.label),["Выберите источник и его тип","$inputs.x · int64","$inputs.y · int64"]);
  out.value="old";out.events.input();ref.value="inputs.y";ref.events.change();assert(button.disabled);
  out.value="result";out.events.input();assert(!button.disabled&&calls.length===0);
  let p=button.click();release(r(expected+"# unexpected"));await p;assert.equal(formula.value,source);
  p=button.click();nav.value="";release(r());await p;assert.equal(formula.value,source);nav.value=section;
  p=button.click();release(r());await p;assert.equal(formula.value,expected);
  assert.equal(inputs.value,'{"x":9223372036854775807,"y":-9223372036854775808}');
  assert.deepEqual(JSON.parse(calls[0].opts.body),{action:"visual_add_unused_output",formula:source,section,
    expected_bundle:"b".repeat(64),expected_entry_plan:"c".repeat(64),expected_definition_plan:"a".repeat(64),
    output:"result",reference:"inputs.y",kind:"int64"});
  assert(calls.every(c=>c.path==="/api/authoring"&&!Object.hasOwn(JSON.parse(c.opts.body),"inputs")));
  undoVisual.events.click();assert.equal(formula.value,source);
  console.log("PASS exact UTF8/CRLF typed output addition, explicit binding, stale/wrong response refused, unchanged sample and exact Undo");
})().catch(e=>{console.error(e);process.exitCode=1;});
