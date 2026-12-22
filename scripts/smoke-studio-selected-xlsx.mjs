import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import vm from "node:vm";

const js = readFileSync(process.argv[2] ?? new URL("../studio/assets/studio.js",import.meta.url),"utf8");
const html = readFileSync(process.argv[3] ?? new URL("../studio/assets/index.html",import.meta.url),"utf8");
function cut(start,end) {
  const a=js.indexOf(start), b=js.indexOf(end,a);
  assert(a >= 0 && b>a);
  return js.slice(a,b);
}
const nodes=new Map(), writes=[];
function el(id) {
  if (!nodes.has(id)) nodes.set(id,{
    value:"",hidden:true,open:false,disabled:true,textContent:"",children:[],handlers:{},
    replaceChildren(...v){ this.children=v; },
    addEventListener(type, fn){ this.handlers[type]=fn; }
  });
  return nodes.get(id);
}
const panel=el("studio-selected-xlsx"), select=el("studio-selected-xlsx-output");
const button=el("studio-selected-xlsx-download"), status=el("studio-selected-xlsx-status");
for (const id of ["studio-selected-xlsx","studio-selected-xlsx-output","studio-selected-xlsx-download","studio-selected-xlsx-status"]) {
  assert.equal(html.split('id="'+id+'"').length,2);
}
const hash="a".repeat(64);
el("hash").textContent=hash;
const context=vm.createContext({
  el,Blob,Uint8Array,btoa,atob,revision:4,selectedTableEpoch:9,formula:{value:"source"},
  inputs:{value:"inputs"},location:{hash:"#editor"},genericCarrySpecialScope:()=>false,
  BUILTIN_EXAMPLES:new Map(),REQUEST_LIMIT:1024*1024,result:{hidden:false},controller:null,
  isPortMap:x=>x && typeof x==="object" && !Array.isArray(x),exactVisualPin:x=>x===hash,
  addOption:(target,value,label)=>target.children.push({value,label}),
  downloadBinaryPreview:(bytes,mime,name)=>writes.push({bytes:Array.from(bytes),mime,name}),
  fetch:()=>assert.fail("no request expected"),
});
vm.runInContext(cut("const selectedXLSX =", "// Scan native JSON")+
                cut("function recordTableScanner(", "function selectedRecordGrid("),context);
const ticket={revision:4,epoch:9,source:"source",sample:"inputs",route:"#editor"};
const magic="PK\x03\x04";
const doc=magic+"known bytes";
const graph={outputs:{sheet:"string",other:"string",lo:"int64",hi:"int64"},
  output_refs:{sheet:"steps.w",other:"inputs.literal",lo:"inputs.lo",hi:"inputs.hi"},
  steps:[{id:"w",implementation:"native",effect:"pure",operation:"worksheet.encode_xlsx_typed@1.0.0"}]};
const raw=String.raw`{"sheet":"${btoa(doc)}","other":"${btoa(doc)}","lo":-9223372036854775808,"hi":9223372036854775807}`;
const data={hash,outputs:raw,graph};
const arm=(reply=data,t=ticket)=>context.armSelectedXLSX(reply,t);
const click=()=>button.handlers.click();
const choose=(v)=>{select.value=v; select.handlers.change();};
const clear=()=>context.clearSelectedXLSX();
arm();
assert.equal(panel.hidden,false); assert.equal(button.disabled,true);
assert.equal(select.children.map(option=>option.value).join(","),",sheet");
panel.open=true;
click();
choose("other"); click();
assert.deepEqual(writes,[]);
choose("sheet"); assert.equal(button.disabled,false); click();
assert.deepEqual(writes,[{bytes:Array.from(doc,v=>v.charCodeAt(0)),mime:"application/octet-stream",name:"atomloom-output.xlsx"}]);
assert.match(status.textContent,/Новый запуск не выполнялся/);
assert.equal(context.inputs.value,"inputs");
assert.equal(data.outputs,raw);
for (const change of [
  () => {context.selectedTableEpoch++;},
  () => {context.inputs.value="changed";},
  () => {context.formula.value="changed";},
  () => {context.location.hash="#catalog";},
  () => {context.result.hidden=true;},
  () => {context.controller={};},
  () => {el("hash").textContent="b".repeat(64);},
]) {
  change(); click(); assert.equal(writes.length,1);
  Object.assign(context,{selectedTableEpoch:9,result:{hidden:false},controller:null});
  context.inputs.value="inputs"; context.formula.value="source"; context.location.hash="#editor"; el("hash").textContent=hash;
}
clear();
for (const reply of [
  {...data,bundle:true},
  {...data,graph:{...graph,output_refs:{...graph.output_refs,sheet:"inputs.literal"}}},
  {...data,graph:{...graph,output_refs:{...graph.output_refs,sheet:"steps.w.part"}}},
  {...data,graph:{...graph,steps:[{...graph.steps[0],implementation:"formula"}]}},
  {...data,graph:{...graph,steps:[{...graph.steps[0],effect:"read"}]}},
  {...data,graph:{...graph,steps:[graph.steps[0],graph.steps[0]]}},
  {...data,graph:{...graph,steps:[{...graph.steps[0],operation:"worksheet.encode_xlsx@1.0.0"}]}},
]) {
  arm(reply); assert.equal(panel.hidden,true);
}
for (const outputs of [
  raw.replace(btoa(doc),btoa("wrong magic")),
  raw.replace(btoa(doc),"UEsDBB=="),
  raw.replace(btoa(doc),btoa(magic+"x".repeat(512*1024))),
  raw.replace('"hi":','"sheet":"duplicate","hi":'),
  raw.replace('"hi":','"\\u0073heet":"alias","hi":'),
  raw.replace('"hi":','"unknown":'),
  raw.replace(btoa(doc),""),
]) {
  clear(); arm({...data,outputs}); panel.open=true; choose("sheet"); click();
  assert.equal(writes.length,1);
  assert.match(status.textContent,/Не удалось скачать/);
}
clear(); arm(data,{...ticket,epoch:8}); assert.equal(panel.hidden,true);
clear(); assert.equal(button.disabled,true);
assert(js.includes("armSelectedXLSX(data,tableCapture);"));
assert(cut("function clearResult()", "function settlePreviewRequest").includes("clearSelectedXLSX();"));
assert(cut("function invalidateSelectedTable()", 'window.addEventListener("hashchange",invalidateSelectedTable)').includes("clearSelectedXLSX();"));
console.log("selected typed XLSX: explicit one download, exact bytes, no conversion of sibling int64, stale/bad output refusal");
