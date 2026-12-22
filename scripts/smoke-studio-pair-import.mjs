import { strict as assert } from "node:assert";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const js = readFileSync(process.argv[2] ?? new URL("../studio/assets/studio.js",import.meta.url),"utf8");
const html = readFileSync(process.argv[3] ?? new URL("../studio/assets/index.html",import.meta.url),"utf8");
const part = (from,to) => {
  const start = js.indexOf(from), end = js.indexOf(to,start);
  assert(start >= 0 && end > start);
  return js.slice(start,end);
};
for (const suffix of ["","-source","-inputs","-open","-message"]) {
  assert.equal(html.split('id="studio-workspace-pair'+suffix+'"').length,2);
}
assert.match(html,/id="studio-workspace-pair-open" type="button" disabled/);

function target() {
  const listeners = new Map();
  const result = {
    _value:"", files:[], open:true, selectedIndex:0, textContent:"",
    addEventListener(type,fn) {
      const list = listeners.get(type) ?? [];
      list.push(fn);
      listeners.set(type,list);
    },
    dispatchEvent(event) { return Promise.all((listeners.get(event.type) ?? []).map(fn => fn(event))); },
    set value(v) { this._value = v; if (v === "") this.files = []; },
    get value() { return this._value; },
    removeAttribute() {},
  };
  return result;
}
const controls = new Map();
const el = id => {
  if (!controls.has(id)) controls.set(id,target());
  return controls.get(id);
};
const summary = target(), disclosure = target();
disclosure.querySelector = selector => { assert.equal(selector,":scope > summary"); return summary; };
el("studio-workspace-pair").parentElement = disclosure;
const source = el("studio-workspace-pair-source"), sample = el("studio-workspace-pair-inputs");
const open = el("studio-workspace-pair-open"), message = el("studio-workspace-pair-message");
const formula = target(), inputs = target(), window = target();
let confirms = 0, allow = true, reset = 0, reads = 0;
window.confirm = () => { confirms++; return allow; };
formula.value = "original"; inputs.value = "{}";
const location = {hash:"#editor"};
const ctx = vm.createContext({Blob,Event,TextDecoder,TextEncoder,window,location,el,formula,inputs,
  workspaceImport:0,revision:0,FORMULA_LIMIT:256*1024,INPUT_LIMIT:512*1024,
  form:{querySelector:target},setKirovMode(v) { assert.equal(v,false); reset++; },
  refreshExampleHelp(){}, fetch(){assert.fail("paired import sent a request");}
});
const dispatch = (control,type) => control.dispatchEvent(new Event(type));
for (const editor of [formula,inputs]) editor.addEventListener("input",() => {ctx.revision++;});
vm.runInContext(
  part("function stageCustomStringSample","function stageDocumentSample")+
  part("function replaceWorkspaceEditors","workspaceFile.addEventListener")+
  part("// The paired picker admits",'download.addEventListener("click"')+
  part("async function exactReplayUTF8","function hubReviewKey"),ctx);
assert.equal(vm.runInContext('stageCustomStringSample(\'{"n":9223372036854775807,"s":""}\',"s","x")',ctx),
  '{"n":9223372036854775807,"s":"x"}');

const bytes = text => new TextEncoder().encode(text);
const file = (name,data,hold) => ({name,size:data.length,arrayBuffer:async () => {
  reads++;
  if (hold) await hold;
  return data.buffer;
}});
const formulaText = "loom 1; formula example;\n";
const sampleText = ' \n{ "s":"строка\\r\\n", "n":9223372036854775807, "arr":[-9223372036854775808,{}]} \n';
async function select(a,b) {
  const previous = reads;
  source.files=[a]; await dispatch(source,"change");
  sample.files=[b]; await dispatch(sample,"change");
  assert.equal(reads,previous,"file selection must not read");
  assert.equal(open.disabled,false);
}
const goodSource = file("source.loom",bytes(formulaText)), goodSample = file("input.json",bytes(sampleText));
await select(goodSource,goodSample);
await dispatch(open,"click");
assert.equal(reads,2); assert.equal(reset,1); assert.equal(confirms,1);
assert.equal(formula.value,formulaText); assert.equal(inputs.value,sampleText);
assert.equal(el("builtin-example").selectedIndex,-1); assert.equal(open.disabled,true);
assert.equal(message.textContent,'Открыты файлы: формула «source.loom», входы «input.json». Запуска не было.');
await dispatch(inputs,"input");
assert.equal(message.textContent,"");
assert.equal(formula.value,formulaText); assert.equal(inputs.value,sampleText);

const portable = '{ "value":9223372036854775807, "section":{} }';
await select(file("<em>flow</em>.loom.json",bytes(portable)),goodSample);
await dispatch(open,"click");
assert.equal(formula.value,portable); assert.equal(inputs.value,sampleText);
assert.equal(reset,2);
assert.equal(message.textContent,'Открыты файлы: формула «<em>flow</em>.loom.json», входы «input.json». Запуска не было.');
assert.equal(message.innerHTML,undefined);
location.hash="#catalog"; await dispatch(window,"hashchange");
assert.equal(message.textContent,"");
location.hash="#editor"; await dispatch(window,"hashchange");

for (const bad of ['[]','{"x":{},"\\u0078":1}','{"arr":[{"x":1,"x":2}]}',
  '{"n":9223372036854775808}','{"n":-9223372036854775809}','{"n":1e2}','{} trailing',
  '\uFEFF{}','', '{"x":' + "[".repeat(50) + "0" + "]".repeat(50) + "}"]) {
  await select(goodSource,file("input.json",bytes(bad)));
  await dispatch(open,"click");
  assert.match(message.textContent,/^Не удалось открыть файл входов\./);
  assert.equal(formula.value,portable); assert.equal(inputs.value,sampleText);
}
for (const badSource of [file("source.loom",new Uint8Array([0xff])),file("flow.json",bytes('{"x":1,"x":2}'))]) {
  await select(badSource,goodSample);
  await dispatch(open,"click");
  assert.match(message.textContent,/^Не удалось открыть файл формулы\./);
}
const beforeOversize = reads;
await select(goodSource,{name:"over.json",size:512*1024+1,arrayBuffer(){assert.fail("over-cap read");}});
await dispatch(open,"click");
assert.match(message.textContent,/^Не удалось открыть файл входов\./);
assert.equal(reads,beforeOversize,"both sizes must pass before either file is read");
assert.equal(reset,2); assert.equal(confirms,2);

allow=false;
await select(goodSource,goodSample);
await dispatch(open,"click");
assert.equal(confirms,3); assert.equal(message.textContent,""); assert.equal(formula.value,portable); assert.equal(inputs.value,sampleText);
allow=true;

for (const invalidate of [
  () => dispatch(formula,"input"),
  () => dispatch(sample,"change"),
  async () => { location.hash="#catalog"; await dispatch(window,"hashchange"); location.hash="#editor"; await dispatch(window,"hashchange"); },
  async () => { await dispatch(summary,"click"); disclosure.open=false; await dispatch(disclosure,"toggle"); disclosure.open=true; },
  () => {ctx.workspaceImport++;},
]) {
  let release;
  const held = new Promise(resolve => {release=resolve;});
  await select(file("source.loom",bytes(formulaText),held),goodSample);
  const pending = dispatch(open,"click");
  await invalidate();
  release();
  await pending;
  assert.equal(reset,2); assert.equal(confirms,3);
  assert.equal(formula.value,portable); assert.equal(inputs.value,sampleText);
  assert.equal(message.textContent,"");
}
await select(goodSource,goodSample);
await dispatch(open,"click");
assert.equal(reset,3); assert.equal(formula.value,formulaText); assert.equal(inputs.value,sampleText);
await dispatch(formula,"input");
assert.equal(message.textContent,"");
console.log("paired import: local-only atomic success, exact lexical JSON, negative cases, stale read and recovery passed");
