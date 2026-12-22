"use strict";
const fs=require("node:fs"),assert=require("node:assert/strict"),vm=require("node:vm");
const source=fs.readFileSync(process.argv[2],"utf8"),html=fs.readFileSync(process.argv[3],"utf8");
const block=source.slice(source.indexOf('const selectedTable ='),source.indexOf('const carryPanel ='));
assert(block.includes('function selectedRecordGrid(')&&!block.includes('innerHTML')&&!block.includes('fetch('));
assert(source.includes('tableCapture = ordinaryCarry && wantsPlainText && sample === inputs.value'));
assert(source.includes('armSelectedTable(data,tableCapture)'));
assert(source.includes('function clearResult() {\n  clearGenericCarry();\n  clearSelectedTable();'));
for(const id of ["studio-selected-table","studio-selected-table-output","studio-selected-table-show","studio-selected-table-status","studio-selected-table-region"])assert(html.includes('id="'+id+'"'));
const els=new Map(),nav=[];
function node(tag){
 return {tag, handlers:{},value:"", hidden:false,open:false, disabled:false,textContent:"",children:[],
  addEventListener(name,fn){this.handlers[name]=fn},append(...xs){this.children.push(...xs)},
  replaceChildren(...xs){this.children=xs;this.value=xs[0]?.value??""}};
}
function el(id){if(!els.has(id))els.set(id,node(id));return els.get(id);}
const context=vm.createContext({el,Blob,TextEncoder,document:{createElement:node},window:{addEventListener(k,f){if(k==="hashchange")nav.push(f);}},
 importer:el("importer"),revision:0,formula:{value:"source"},inputs:{value:"{}"},location:{hash:"#editor"},
 controller:null,exactVisualPin:s=>/^[a-f0-9]{64}$/.test(s),REQUEST_LIMIT:1048576,genericCarrySpecialScope:()=>false});
vm.runInContext(block,context);
const panel=el("studio-selected-table"), select=el("studio-selected-table-output"), show=el("studio-selected-table-show");
const region=el("studio-selected-table-region"), status=el("studio-selected-table-status");
function arm(raw){
 context.data={hash:"a".repeat(64),outputs:raw,graph:{outputs:{chosen:"records",other:"records",n:"int64"}}};
 vm.runInContext('armSelectedTable(data,{revision,epoch:selectedTableEpoch,source:formula.value,sample:inputs.value,route:location.hash})',context);
 panel.open=true;
}
arm('{"other":[5],"chosen":[{"a":null,"b":-9223372036854775808,"c":"<b>hi</b>","d":[]},{"a":"null","b":9223372036854775807,"c":"","o":{"unseen":"private"}},{"b":0}],"n":10}');
assert.equal(region.children.length,0);assert.equal(show.disabled,true);
assert.deepEqual(select.children.map(e=>e.value),["","chosen","other"]);
select.value="chosen";select.handlers.change();assert.equal(show.disabled,false);assert.equal(region.children.length,0);
show.handlers.click();
const table=region.children[0];assert.equal(table.children[0].textContent,"chosen");
assert.deepEqual(table.children[1].children[0].children.map(e=>e.textContent),["a","b","c","d","o"]);
assert.deepEqual(table.children[2].children.map(r=>r.children.map(e=>e.textContent)),[
 ["null","-9223372036854775808",'"<b>hi</b>"',"Массив","Нет поля"],
 ['"null"',"9223372036854775807",'""',"Нет поля","Объект"],
 ["Нет поля","0","Нет поля","Нет поля","Нет поля"],
]);
for (const raw of ['{"chosen":[{"n":9223372036854775808}]}','{"chosen":[{},null]}','{"chosen":[{"x":1,"x":2}]}',
 JSON.stringify({chosen:Array.from({length:21},()=>({x:0}))}),
 JSON.stringify({chosen:[Object.fromEntries(Array.from({length:13},(_,i)=>["x"+i,i]))]}),
 JSON.stringify({chosen:[{x:"a".repeat(257)}]})]){
 arm(raw);select.value="chosen";select.handlers.change();show.handlers.click();
 assert.equal(region.hidden,true);assert.match(status.textContent,/не показана/);
}
arm('{"chosen":[]}'); select.value="chosen";select.handlers.change();show.handlers.click();
assert.equal(status.textContent,"Нет строк.");
nav.forEach(f=>f());context.location.hash="#editor";nav.forEach(f=>f());
assert.equal(panel.hidden,true);assert.equal(show.disabled,true);assert.equal(region.children.length,0);
arm('{"chosen":[{"n":1}]}');select.value="chosen";select.handlers.change();context.inputs.value='{"changed":true}';show.handlers.click();
assert.equal(region.hidden,true);
console.log("Selected table: explicit only, sparse and signed exact DOM, bounded refusal, stale issue blocked");
